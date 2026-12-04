package tileauth

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// AuthType represents the detected or configured authentication mechanism.
type AuthType string

const (
	AuthTypeNone                    AuthType = "none"
	AuthTypeAPIKey                  AuthType = "api_key"
	AuthTypeBearer                  AuthType = "bearer"
	AuthTypeOAuth2AccessToken       AuthType = "oauth2_access_token"
	AuthTypeOAuth2ClientCredentials AuthType = "oauth2_client_credentials"
	AuthTypeBasic                   AuthType = "basic"
	AuthTypeCustomHeaders           AuthType = "custom_headers"
	AuthTypeUnknown                 AuthType = "unknown"
)

// AnalysisResult describes the parsed tile URL, scheme, format, and auth requirements.
type AnalysisResult struct {
	URL               string
	NormalizedURL     string
	Provider          string
	TileScheme        string
	ImageFormat       string
	Placeholders      []string
	AuthRequired      bool
	AuthType          AuthType
	RequiredVariables []string
	CredentialTarget  string
	ParamName         string
	ProbeStatus       int
	ProbeError        string
	Notes             []string
}

// CredentialsConfig models the JSON credentials file provided by the user.
type CredentialsConfig struct {
	Provider        string            `json:"provider"`
	Authentication  AuthBlock         `json:"authentication"`
	Headers         map[string]string `json:"headers"`
	QueryParameters map[string]string `json:"query_parameters"`
}

// AuthBlock holds authentication-specific fields in the credentials JSON.
type AuthBlock struct {
	Type         string `json:"type"`
	APIKey       string `json:"api_key"`
	Token        string `json:"token"`
	AccessToken  string `json:"access_token"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	TokenURL     string `json:"token_url"`
	GrantType    string `json:"grant_type"`
	Scope        string `json:"scope"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	HeaderName   string `json:"header_name"`
	QueryParam   string `json:"query_param"`
}

// AppliedAuth holds active credentials in memory and applies them to outgoing HTTP requests.
type AppliedAuth struct {
	Type        AuthType
	Headers     map[string]string
	QueryParams map[string]string
	BasicUser   string
	BasicPass   string

	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
	oauthConfig *AuthBlock
	tokenClient *http.Client
	secrets     []string
}

// AccessTestResult reports the outcome of testing tile access with or without credentials.
type AccessTestResult struct {
	Reachable       bool
	AuthApplied     bool
	ValidImage      bool
	StatusCode      int
	ContentType     string
	ImageFormat     string
	Width           int
	Height          int
	FailureCategory string
	ErrorMessage    string
}

// Redact replaces any known secret values in s with [REDACTED].
func (a *AppliedAuth) Redact(s string) string {
	if a == nil || s == "" {
		return s
	}
	a.mu.Lock()
	secrets := append([]string(nil), a.secrets...)
	token := a.accessToken
	a.mu.Unlock()

	out := s
	for _, sec := range secrets {
		if sec != "" {
			out = strings.ReplaceAll(out, sec, "[REDACTED]")
		}
	}
	if token != "" {
		out = strings.ReplaceAll(out, token, "[REDACTED]")
	}
	return out
}

func (a *AppliedAuth) trackSecret(sec string) {
	if strings.TrimSpace(sec) == "" {
		return
	}
	a.secrets = append(a.secrets, sec)
}
