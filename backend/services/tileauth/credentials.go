package tileauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const maxCredentialsFileBytes = 1024 * 1024

// LoadCredentialsFile reads and parses a JSON credentials file.
func LoadCredentialsFile(path string) (*CredentialsConfig, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, fmt.Errorf("credentials file path is required")
	}

	info, err := os.Stat(trimmed)
	if err != nil {
		return nil, fmt.Errorf("could not access credentials file: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("credentials path %q is a directory, expected a JSON file", trimmed)
	}
	if info.Size() > maxCredentialsFileBytes {
		return nil, fmt.Errorf("credentials file exceeds 1 MB limit")
	}

	data, err := os.ReadFile(trimmed)
	if err != nil {
		return nil, fmt.Errorf("could not read credentials file: %w", err)
	}

	var cfg CredentialsConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid credentials JSON: %w", err)
	}

	return &cfg, nil
}

// ValidateCredentials verifies that the credentials JSON satisfies the auth type.
func ValidateCredentials(cfg *CredentialsConfig, analysis *AnalysisResult) error {
	if cfg == nil {
		return fmt.Errorf("credentials configuration is required")
	}

	authType := resolveEffectiveAuthType(cfg, analysis)
	switch authType {
	case AuthTypeAPIKey:
		if strings.TrimSpace(cfg.Authentication.APIKey) == "" &&
			len(cfg.QueryParameters) == 0 &&
			len(cfg.Headers) == 0 {
			return fmt.Errorf("missing required credential: authentication.api_key")
		}
	case AuthTypeBearer, AuthTypeOAuth2AccessToken:
		if strings.TrimSpace(cfg.Authentication.AccessToken) == "" &&
			strings.TrimSpace(cfg.Authentication.Token) == "" {
			return fmt.Errorf("missing required credential: authentication.access_token or authentication.token")
		}
	case AuthTypeOAuth2ClientCredentials:
		if strings.TrimSpace(cfg.Authentication.ClientID) == "" {
			return fmt.Errorf("missing required credential: authentication.client_id")
		}
		if strings.TrimSpace(cfg.Authentication.ClientSecret) == "" {
			return fmt.Errorf("missing required credential: authentication.client_secret")
		}
		if strings.TrimSpace(cfg.Authentication.TokenURL) == "" {
			return fmt.Errorf("missing required credential: authentication.token_url")
		}
		parsed, err := url.Parse(strings.TrimSpace(cfg.Authentication.TokenURL))
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
			return fmt.Errorf("invalid authentication.token_url")
		}
	case AuthTypeBasic:
		if strings.TrimSpace(cfg.Authentication.Username) == "" ||
			strings.TrimSpace(cfg.Authentication.Password) == "" {
			return fmt.Errorf("missing required credentials: authentication.username and authentication.password")
		}
	case AuthTypeCustomHeaders:
		if len(cfg.Headers) == 0 && len(cfg.QueryParameters) == 0 {
			return fmt.Errorf("missing required custom headers or query_parameters")
		}
	case AuthTypeNone:
		return nil
	default:
		if strings.TrimSpace(cfg.Authentication.APIKey) == "" &&
			strings.TrimSpace(cfg.Authentication.AccessToken) == "" &&
			strings.TrimSpace(cfg.Authentication.Token) == "" &&
			len(cfg.Headers) == 0 &&
			len(cfg.QueryParameters) == 0 {
			return fmt.Errorf("no usable credentials found in JSON configuration")
		}
	}

	return nil
}

func resolveEffectiveAuthType(cfg *CredentialsConfig, analysis *AnalysisResult) AuthType {
	t := AuthType(strings.ToLower(strings.TrimSpace(cfg.Authentication.Type)))
	if t != "" {
		return t
	}
	if cfg.Authentication.ClientID != "" || cfg.Authentication.ClientSecret != "" {
		return AuthTypeOAuth2ClientCredentials
	}
	if cfg.Authentication.AccessToken != "" || cfg.Authentication.Token != "" {
		return AuthTypeBearer
	}
	if cfg.Authentication.APIKey != "" {
		return AuthTypeAPIKey
	}
	if cfg.Authentication.Username != "" {
		return AuthTypeBasic
	}
	if len(cfg.Headers) > 0 {
		return AuthTypeCustomHeaders
	}
	if analysis != nil && analysis.AuthType != AuthTypeUnknown {
		return analysis.AuthType
	}
	return AuthTypeUnknown
}

// ResolveAuth validates credentials, obtains an OAuth2 token if required, and returns an AppliedAuth.
func ResolveAuth(ctx context.Context, cfg *CredentialsConfig, analysis *AnalysisResult, tokenClient *http.Client) (*AppliedAuth, error) {
	if err := ValidateCredentials(cfg, analysis); err != nil {
		return nil, err
	}

	authType := resolveEffectiveAuthType(cfg, analysis)
	applied := &AppliedAuth{
		Type:        authType,
		Headers:     make(map[string]string),
		QueryParams: make(map[string]string),
		tokenClient: tokenClient,
	}

	for k, v := range cfg.Headers {
		applied.Headers[k] = v
		applied.trackSecret(v)
	}
	for k, v := range cfg.QueryParameters {
		applied.QueryParams[k] = v
		applied.trackSecret(v)
	}

	switch authType {
	case AuthTypeAPIKey:
		key := strings.TrimSpace(cfg.Authentication.APIKey)
		if key != "" {
			applied.trackSecret(key)
			if cfg.Authentication.HeaderName != "" {
				applied.Headers[cfg.Authentication.HeaderName] = key
			} else {
				param := strings.TrimSpace(cfg.Authentication.QueryParam)
				if param == "" && analysis != nil && analysis.ParamName != "" && analysis.CredentialTarget == "query" {
					param = analysis.ParamName
				}
				if param == "" {
					param = "key"
				}
				applied.QueryParams[param] = key
			}
		}

	case AuthTypeBearer, AuthTypeOAuth2AccessToken:
		tok := strings.TrimSpace(cfg.Authentication.AccessToken)
		if tok == "" {
			tok = strings.TrimSpace(cfg.Authentication.Token)
		}
		applied.trackSecret(tok)
		if analysis != nil && analysis.CredentialTarget == "query" && analysis.ParamName != "" {
			applied.QueryParams[analysis.ParamName] = tok
		} else {
			applied.accessToken = tok
		}

	case AuthTypeBasic:
		applied.BasicUser = cfg.Authentication.Username
		applied.BasicPass = cfg.Authentication.Password
		applied.trackSecret(cfg.Authentication.Password)

	case AuthTypeOAuth2ClientCredentials:
		blockCopy := cfg.Authentication
		applied.oauthConfig = &blockCopy
		applied.trackSecret(cfg.Authentication.ClientSecret)
		if err := applied.refreshOAuth2Token(ctx); err != nil {
			return nil, err
		}
	}

	return applied, nil
}

// EnsureValidToken refreshes an OAuth2 client-credentials token if it is expired or near expiry.
func (a *AppliedAuth) EnsureValidToken(ctx context.Context) error {
	if a == nil || a.oauthConfig == nil {
		return nil
	}
	a.mu.Lock()
	needsRefresh := a.accessToken == "" || (!a.expiresAt.IsZero() && time.Now().After(a.expiresAt.Add(-30*time.Second)))
	a.mu.Unlock()
	if !needsRefresh {
		return nil
	}
	return a.refreshOAuth2Token(ctx)
}

func (a *AppliedAuth) refreshOAuth2Token(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.oauthConfig == nil {
		return nil
	}
	if a.tokenClient == nil {
		return fmt.Errorf("HTTP client is required for OAuth2 token exchange")
	}

	grantType := strings.TrimSpace(a.oauthConfig.GrantType)
	if grantType == "" {
		grantType = "client_credentials"
	}

	form := url.Values{}
	form.Set("grant_type", grantType)
	form.Set("client_id", a.oauthConfig.ClientID)
	form.Set("client_secret", a.oauthConfig.ClientSecret)
	if strings.TrimSpace(a.oauthConfig.Scope) != "" {
		form.Set("scope", strings.TrimSpace(a.oauthConfig.Scope))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(a.oauthConfig.TokenURL), strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("failed to build OAuth2 token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(a.oauthConfig.ClientID, a.oauthConfig.ClientSecret)

	resp, err := a.tokenClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return fmt.Errorf("OAuth2 token request failed: %w", urlErr.Err)
		}
		return fmt.Errorf("OAuth2 token request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return fmt.Errorf("failed to read OAuth2 token response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("OAuth2 token endpoint returned HTTP %d", resp.StatusCode)
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return fmt.Errorf("invalid OAuth2 token response JSON: %w", err)
	}
	if strings.TrimSpace(tokenResp.AccessToken) == "" {
		return fmt.Errorf("OAuth2 token response did not include access_token")
	}

	a.accessToken = strings.TrimSpace(tokenResp.AccessToken)
	a.trackSecret(a.accessToken)
	if tokenResp.ExpiresIn > 0 {
		a.expiresAt = time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
	} else {
		a.expiresAt = time.Time{}
	}

	return nil
}

// ApplyToURL applies query parameter credentials and path placeholders to a URL string.
func (a *AppliedAuth) ApplyToURL(rawURL string) (string, error) {
	if a == nil {
		return rawURL, nil
	}
	a.mu.Lock()
	queryParams := make(map[string]string, len(a.QueryParams))
	for k, v := range a.QueryParams {
		queryParams[k] = v
	}
	a.mu.Unlock()

	if len(queryParams) == 0 {
		return rawURL, nil
	}

	out := rawURL
	parsed, err := url.Parse(out)
	if err != nil {
		return "", fmt.Errorf("invalid tile URL: %w", err)
	}

	q := parsed.Query()
	for k, v := range queryParams {
		placeholder := "{" + k + "}"
		if strings.Contains(out, placeholder) {
			out = strings.ReplaceAll(out, placeholder, url.PathEscape(v))
			parsed, err = url.Parse(out)
			if err != nil {
				return "", fmt.Errorf("invalid tile URL after parameter substitution: %w", err)
			}
			q = parsed.Query()
			continue
		}
		q.Set(k, v)
	}
	parsed.RawQuery = q.Encode()
	return parsed.String(), nil
}

// ApplyToRequest attaches header, bearer, or basic auth credentials to an HTTP request.
func (a *AppliedAuth) ApplyToRequest(req *http.Request) {
	if a == nil || req == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	for k, v := range a.Headers {
		req.Header.Set(k, v)
	}
	if a.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+a.accessToken)
	}
	if a.BasicUser != "" {
		req.SetBasicAuth(a.BasicUser, a.BasicPass)
	}
}
