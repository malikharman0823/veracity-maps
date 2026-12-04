package tileauth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const maxProbeBodyBytes = 4096

// NormalizeTemplate normalizes URL-encoded XYZ/TMS placeholders.
func NormalizeTemplate(raw string) string {
	replacer := strings.NewReplacer(
		"%7Bz%7D", "{z}",
		"%7bz%7d", "{z}",
		"%7Bx%7D", "{x}",
		"%7bx%7d", "{x}",
		"%7By%7D", "{y}",
		"%7by%7d", "{y}",
		"%7B-y%7D", "{-y}",
		"%7b-y%7d", "{-y}",
	)
	return replacer.Replace(strings.TrimSpace(raw))
}

// AnalyzeTileURL inspects a tile URL template and optionally probes the endpoint
// to determine provider, tile scheme, image format, and authentication requirements.
func AnalyzeTileURL(ctx context.Context, rawURL string, client *http.Client) (*AnalysisResult, error) {
	normalized := NormalizeTemplate(rawURL)
	if normalized == "" {
		return nil, fmt.Errorf("tile URL is required")
	}

	probeURL := strings.NewReplacer(
		"{z}", "1",
		"{x}", "0",
		"{y}", "0",
		"{-y}", "0",
	).Replace(normalized)

	parsed, err := url.Parse(probeURL)
	if err != nil {
		return nil, fmt.Errorf("invalid tile URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q: only HTTP and HTTPS are supported", parsed.Scheme)
	}
	if parsed.Hostname() == "" {
		return nil, fmt.Errorf("tile URL must contain a hostname")
	}
	if parsed.User != nil {
		return nil, fmt.Errorf("embedded credentials in URL are not allowed")
	}
	if parsed.Fragment != "" {
		return nil, fmt.Errorf("URL fragments are not supported")
	}

	scheme, placeholders := DetectTileSchemeAndPlaceholders(normalized)
	if scheme == "Unknown" {
		return nil, fmt.Errorf("URL template must contain {z}, {x}, and {y} (or {-y} for TMS) placeholders")
	}

	result := &AnalysisResult{
		URL:           rawURL,
		NormalizedURL: normalized,
		Provider:      DetectProvider(parsed.Hostname()),
		TileScheme:    scheme,
		ImageFormat:   DetectImageFormat(parsed),
		Placeholders:  placeholders,
		AuthType:      AuthTypeUnknown,
	}

	// 1. Check URL query parameters / path placeholders.
	urlAuth, target, paramName, reqVars := detectAuthFromURLStructure(normalized, parsed)
	if urlAuth != AuthTypeUnknown {
		// Check if the query param already has a non-placeholder value or is a placeholder like {api_key}.
		val := parsed.Query().Get(paramName)
		isPlaceholder := strings.HasPrefix(val, "{") && strings.HasSuffix(val, "}")
		if target == "path" || val == "" || isPlaceholder {
			result.AuthRequired = true
			result.AuthType = urlAuth
			result.CredentialTarget = target
			result.ParamName = paramName
			result.RequiredVariables = reqVars
			return result, nil
		}
		// Credential appears embedded in query param; still probe if client is available.
		result.AuthRequired = false
		result.AuthType = urlAuth
		result.CredentialTarget = target
		result.ParamName = paramName
		result.Notes = append(result.Notes, "Credential parameter detected in URL query string")
	}

	// 2. Check known provider profile hints.
	if profile, ok := findProviderProfile(parsed.Hostname()); ok && profile.defaultAuth != AuthTypeNone {
		result.AuthRequired = true
		result.AuthType = profile.defaultAuth
		result.CredentialTarget = "query"
		result.ParamName = profile.paramName
		result.RequiredVariables = profile.requiredVars
	}

	// 3. Controlled HTTP probe to verify whether public access works or auth is required.
	if client != nil {
		probeTileEndpoint(ctx, client, probeURL, result)
	} else if result.AuthType == AuthTypeUnknown {
		result.AuthRequired = false
		result.AuthType = AuthTypeNone
	}

	return result, nil
}

func probeTileEndpoint(ctx context.Context, client *http.Client, probeURL string, result *AnalysisResult) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		result.ProbeError = "could not construct probe request"
		return
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/*")
	req.Header.Set("User-Agent", "VeracityMaps-TileCLI/1.0")

	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			result.ProbeError = urlErr.Err.Error()
		} else {
			result.ProbeError = err.Error()
		}
		return
	}
	defer resp.Body.Close()

	result.ProbeStatus = resp.StatusCode
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, maxProbeBodyBytes))
	bodyLower := strings.ToLower(string(bodyBytes))
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))

	switch resp.StatusCode {
	case http.StatusOK:
		if strings.HasPrefix(contentType, "image/") || hasPNGOrJPEGSignature(bodyBytes) {
			result.AuthRequired = false
			result.AuthType = AuthTypeNone
			result.RequiredVariables = nil
			result.Notes = append(result.Notes, "Public tile access verified during URL probe")
			return
		}
		// Some providers return 200 OK with an HTML login page or JSON error.
		if strings.Contains(contentType, "text/html") || strings.Contains(bodyLower, "unauthorized") || strings.Contains(bodyLower, "api key") {
			result.AuthRequired = true
			if result.AuthType == AuthTypeUnknown || result.AuthType == AuthTypeNone {
				result.AuthType = AuthTypeAPIKey
				result.RequiredVariables = []string{"TILE_API_KEY"}
			}
			result.Notes = append(result.Notes, "Server returned non-image response; authentication may be required")
		}

	case http.StatusUnauthorized:
		result.AuthRequired = true
		wwwAuth := strings.ToLower(resp.Header.Get("WWW-Authenticate"))
		switch {
		case strings.Contains(wwwAuth, "bearer"):
			if strings.Contains(bodyLower, "oauth") || strings.Contains(bodyLower, "client_credentials") {
				result.AuthType = AuthTypeOAuth2ClientCredentials
				result.RequiredVariables = []string{"CLIENT_ID", "CLIENT_SECRET", "TOKEN_URL"}
			} else {
				result.AuthType = AuthTypeBearer
				result.RequiredVariables = []string{"TILE_ACCESS_TOKEN"}
			}
		case strings.Contains(wwwAuth, "basic"):
			result.AuthType = AuthTypeBasic
			result.RequiredVariables = []string{"TILE_USERNAME", "TILE_PASSWORD"}
		default:
			if result.AuthType == AuthTypeUnknown || result.AuthType == AuthTypeNone {
				result.AuthType = AuthTypeAPIKey
				result.RequiredVariables = []string{"TILE_API_KEY"}
			}
		}

	case http.StatusForbidden:
		// Never treat 403 as definitive proof of missing credentials; inspect context.
		switch {
		case strings.Contains(bodyLower, "rate limit") || strings.Contains(bodyLower, "too many requests"):
			result.ProbeError = "HTTP 403: provider rate limit or quota exceeded"
			result.Notes = append(result.Notes, "403 indicates rate limiting rather than missing credentials")
		case strings.Contains(bodyLower, "ip") || strings.Contains(bodyLower, "whitelist") || strings.Contains(bodyLower, "referer"):
			result.AuthRequired = true
			result.AuthType = AuthTypeCustomHeaders
			result.RequiredVariables = []string{"CUSTOM_HEADERS"}
			result.ProbeError = "HTTP 403: IP or header/referer restriction detected"
		case strings.Contains(bodyLower, "expired"):
			result.AuthRequired = true
			result.AuthType = AuthTypeBearer
			result.RequiredVariables = []string{"TILE_ACCESS_TOKEN"}
			result.ProbeError = "HTTP 403: token or key appears expired"
		default:
			result.AuthRequired = true
			if result.AuthType == AuthTypeUnknown || result.AuthType == AuthTypeNone {
				result.AuthType = AuthTypeAPIKey
				result.RequiredVariables = []string{"TILE_API_KEY"}
			}
			result.ProbeError = "HTTP 403: access forbidden (could be missing/invalid credentials, permissions, or provider restriction)"
		}

	case http.StatusTooManyRequests:
		result.ProbeError = "HTTP 429: rate limited by tile server"
		result.Notes = append(result.Notes, "Rate limit encountered during probe")
	default:
		result.ProbeError = fmt.Sprintf("HTTP %d returned during probe", resp.StatusCode)
	}
}
