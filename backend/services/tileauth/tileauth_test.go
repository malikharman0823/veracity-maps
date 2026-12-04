package tileauth

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 1, G: 2, B: 3, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestAnalyzeTileURL(t *testing.T) {
	pngBytes := makePNG(t, 256, 256)

	t.Run("public URL detection via probe", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))
		defer srv.Close()

		res, err := AnalyzeTileURL(context.Background(), srv.URL+"/%7Bz%7D/%7Bx%7D/%7By%7D.png", srv.Client())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.AuthRequired || res.AuthType != AuthTypeNone {
			t.Fatalf("expected public URL (AuthRequired=false, AuthType=none), got %+v", res)
		}
		if res.TileScheme != "XYZ" || res.ImageFormat != "PNG" {
			t.Fatalf("unexpected scheme/format: %s / %s", res.TileScheme, res.ImageFormat)
		}
	})

	t.Run("API key detection in query template", func(t *testing.T) {
		res, err := AnalyzeTileURL(context.Background(), "https://tiles.example.com/{z}/{x}/{y}.png?key={api_key}", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.AuthRequired || res.AuthType != AuthTypeAPIKey || res.ParamName != "key" {
			t.Fatalf("expected api_key detection, got %+v", res)
		}
	})

	t.Run("Bearer token detection from 401 WWW-Authenticate", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="tiles"`)
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		res, err := AnalyzeTileURL(context.Background(), srv.URL+"/{z}/{x}/{y}.png", srv.Client())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.AuthRequired || res.AuthType != AuthTypeBearer {
			t.Fatalf("expected bearer auth detection, got %+v", res)
		}
	})

	t.Run("403 rate limit is distinguished from missing credentials", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("rate limit exceeded"))
		}))
		defer srv.Close()

		res, err := AnalyzeTileURL(context.Background(), srv.URL+"/{z}/{x}/{y}.png", srv.Client())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.AuthRequired {
			t.Fatalf("expected 403 rate limit not to be treated as missing credentials")
		}
	})
}

func TestCredentialsLoadValidateOAuth2AndRedaction(t *testing.T) {
	dir := t.TempDir()

	t.Run("missing and invalid JSON", func(t *testing.T) {
		if _, err := LoadCredentialsFile(filepath.Join(dir, "missing.json")); err == nil {
			t.Fatal("expected error for missing file")
		}
		badFile := filepath.Join(dir, "bad.json")
		_ = os.WriteFile(badFile, []byte("{bad json"), 0o600)
		if _, err := LoadCredentialsFile(badFile); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
	})

	t.Run("missing required API key", func(t *testing.T) {
		cfg := &CredentialsConfig{
			Provider:       "custom",
			Authentication: AuthBlock{Type: "api_key"},
		}
		if err := ValidateCredentials(cfg, nil); err == nil {
			t.Fatal("expected error for missing api_key")
		}
	})

	t.Run("OAuth2 client credentials and secret redaction", func(t *testing.T) {
		tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "super-secret-oauth-token",
				"expires_in":   3600,
			})
		}))
		defer tokenSrv.Close()

		credsPath := filepath.Join(dir, "oauth.json")
		_ = os.WriteFile(credsPath, []byte(`{
			"provider": "custom",
			"authentication": {
				"type": "oauth2_client_credentials",
				"client_id": "cid-1",
				"client_secret": "csec-secret",
				"token_url": "`+tokenSrv.URL+`",
				"grant_type": "client_credentials"
			}
		}`), 0o600)

		cfg, err := LoadCredentialsFile(credsPath)
		if err != nil {
			t.Fatalf("LoadCredentialsFile: %v", err)
		}
		applied, err := ResolveAuth(context.Background(), cfg, nil, tokenSrv.Client())
		if err != nil {
			t.Fatalf("ResolveAuth: %v", err)
		}

		req := httptest.NewRequest(http.MethodGet, "https://tiles.example.com/1/0/0.png", nil)
		applied.ApplyToRequest(req)
		if got := req.Header.Get("Authorization"); got != "Bearer super-secret-oauth-token" {
			t.Fatalf("unexpected Authorization header: %q", got)
		}

		redacted := applied.Redact("failed with csec-secret and super-secret-oauth-token")
		if strings.Contains(redacted, "csec-secret") || strings.Contains(redacted, "super-secret-oauth-token") {
			t.Fatalf("secret not redacted: %s", redacted)
		}
	})
}

func TestTestTileAccessSuccessAndFailure(t *testing.T) {
	pngBytes := makePNG(t, 256, 256)

	t.Run("API key success", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("key") != "valid-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))
		defer srv.Close()

		applied, err := ResolveAuth(context.Background(), &CredentialsConfig{
			Authentication: AuthBlock{Type: "api_key", APIKey: "valid-key"},
		}, &AnalysisResult{AuthType: AuthTypeAPIKey, CredentialTarget: "query", ParamName: "key"}, nil)
		if err != nil {
			t.Fatalf("ResolveAuth: %v", err)
		}

		res, err := TestTileAccess(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", applied)
		if err != nil {
			t.Fatalf("expected access success, got: %v", err)
		}
		if !res.ValidImage || res.Width != 256 || res.Height != 256 {
			t.Fatalf("unexpected test result: %+v", res)
		}
	})

	t.Run("HTML login page rejected", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>Login</html>"))
		}))
		defer srv.Close()

		if _, err := TestTileAccess(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", nil); err == nil {
			t.Fatal("expected HTML response to fail tile access test")
		}
	})
}
