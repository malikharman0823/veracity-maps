package cli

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

func makeCLITestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	img.Set(0, 0, color.RGBA{R: 5, G: 10, B: 15, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestCLIImportScenarios(t *testing.T) {
	pngBytes := makeCLITestPNG(t)

	t.Run("Scenario A: Public tile URL non-interactive", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))
		defer srv.Close()

		outDir := t.TempDir()
		var outBuf, errBuf bytes.Buffer
		runner := newTileRunner(strings.NewReader(""), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		runner.openFn = func(s string) error { return nil }

		err := runner.run(context.Background(), []string{
			"import",
			"--url", srv.URL + "/{z}/{x}/{y}.png",
			"--name", "Public Layer",
			"--bounds", "-1,-1,1,1",
			"--min-zoom", "2",
			"--max-zoom", "2",
			"--output", outDir,
			"--yes",
		})
		if err != nil {
			t.Fatalf("Scenario A failed: %v\nOutput:\n%s", err, outBuf.String())
		}

		expectedFile := filepath.Join(outDir, "public_layer.zip")
		if _, err := os.Stat(expectedFile); err != nil {
			t.Fatalf("expected output .zip at %s: %v", expectedFile, err)
		}
	})

	t.Run("Scenario B: API key protected URL", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("key") != "my-secret-api-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))
		defer srv.Close()

		dir := t.TempDir()
		credsPath := filepath.Join(dir, "creds.json")
		_ = os.WriteFile(credsPath, []byte(`{
			"provider": "custom",
			"authentication": {
				"type": "api_key",
				"api_key": "my-secret-api-key"
			}
		}`), 0o600)

		var outBuf, errBuf bytes.Buffer
		runner := newTileRunner(strings.NewReader(""), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		runner.openFn = func(s string) error { return nil }

		err := runner.run(context.Background(), []string{
			"import",
			"--url", srv.URL + "/{z}/{x}/{y}.png?key={api_key}",
			"--credentials", credsPath,
			"--name", "API Key Layer",
			"--bounds", "-1,-1,1,1",
			"--min-zoom", "2",
			"--max-zoom", "2",
			"--output", dir,
			"--yes",
		})
		if err != nil {
			t.Fatalf("Scenario B failed: %v\nOutput:\n%s", err, outBuf.String())
		}
		if strings.Contains(outBuf.String(), "my-secret-api-key") {
			t.Fatal("API key leaked into CLI output")
		}
	})

	t.Run("Scenario C: OAuth2 protected URL", func(t *testing.T) {
		var tokenCalls int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/oauth/token" {
				tokenCalls++
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token": "oauth-secret-tok",
					"expires_in":   3600,
				})
				return
			}
			if r.Header.Get("Authorization") != "Bearer oauth-secret-tok" {
				w.Header().Set("WWW-Authenticate", "Bearer")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))
		defer srv.Close()

		dir := t.TempDir()
		credsPath := filepath.Join(dir, "oauth.json")
		_ = os.WriteFile(credsPath, []byte(`{
			"provider": "custom",
			"authentication": {
				"type": "oauth2_client_credentials",
				"client_id": "cid",
				"client_secret": "csec-123",
				"token_url": "`+srv.URL+`/oauth/token",
				"grant_type": "client_credentials"
			}
		}`), 0o600)

		var outBuf, errBuf bytes.Buffer
		runner := newTileRunner(strings.NewReader(""), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		runner.openFn = func(s string) error { return nil }

		err := runner.run(context.Background(), []string{
			"import",
			"--url", srv.URL + "/{z}/{x}/{y}.png",
			"--credentials", credsPath,
			"--name", "OAuth Layer",
			"--bounds", "-1,-1,1,1",
			"--min-zoom", "2",
			"--max-zoom", "2",
			"--output", dir,
			"--yes",
		})
		if err != nil {
			t.Fatalf("Scenario C failed: %v\nOutput:\n%s", err, outBuf.String())
		}
		if tokenCalls == 0 {
			t.Fatal("expected OAuth2 token endpoint to be called")
		}
		if strings.Contains(outBuf.String(), "oauth-secret-tok") || strings.Contains(outBuf.String(), "csec-123") {
			t.Fatal("OAuth2 secret leaked into CLI output")
		}
	})

	t.Run("Scenario D: Invalid credentials abort before download", func(t *testing.T) {
		var tileDownloadRequests int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/1/0/0.png" {
				tileDownloadRequests++
			}
			w.WriteHeader(http.StatusUnauthorized)
		}))
		defer srv.Close()

		dir := t.TempDir()
		credsPath := filepath.Join(dir, "bad_creds.json")
		_ = os.WriteFile(credsPath, []byte(`{
			"provider": "custom",
			"authentication": {
				"type": "api_key",
				"api_key": "wrong-secret-key"
			}
		}`), 0o600)

		var outBuf, errBuf bytes.Buffer
		runner := newTileRunner(strings.NewReader(""), &outBuf, &errBuf)
		runner.httpClient = srv.Client()

		err := runner.run(context.Background(), []string{
			"import",
			"--url", srv.URL + "/{z}/{x}/{y}.png?key={api_key}",
			"--credentials", credsPath,
			"--name", "Bad Layer",
			"--bounds", "-1,-1,1,1",
			"--min-zoom", "2",
			"--max-zoom", "2",
			"--output", dir,
			"--yes",
		})
		if err == nil {
			t.Fatal("expected error for invalid credentials")
		}
		if tileDownloadRequests > 0 {
			t.Fatalf("expected 0 batch tile downloads after failed auth, got %d", tileDownloadRequests)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "bad_layer.zip")); !os.IsNotExist(statErr) {
			t.Fatal("no .zip should be written on failed auth")
		}
		if strings.Contains(outBuf.String(), "wrong-secret-key") || strings.Contains(err.Error(), "wrong-secret-key") {
			t.Fatal("secret key leaked in output or error")
		}
	})

	t.Run("Interactive import + analyze + test + preview", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		}))
		defer srv.Close()

		// 1. Analyze
		var outBuf, errBuf bytes.Buffer
		runner := newTileRunner(strings.NewReader(""), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		if err := runner.run(context.Background(), []string{"analyze", "--url", srv.URL + "/{z}/{x}/{y}.png"}); err != nil {
			t.Fatalf("analyze failed: %v", err)
		}
		if !strings.Contains(outBuf.String(), "Authentication: Not required") {
			t.Fatalf("unexpected analyze output:\n%s", outBuf.String())
		}

		// 2. Test
		outBuf.Reset()
		if err := runner.run(context.Background(), []string{"test", "--url", srv.URL + "/{z}/{x}/{y}.png"}); err != nil {
			t.Fatalf("test failed: %v", err)
		}
		if !strings.Contains(outBuf.String(), "Access verified.") {
			t.Fatalf("unexpected test output:\n%s", outBuf.String())
		}

		// 3. Interactive import (confirm download, decline preview & save)
		interactiveInput := strings.Join([]string{
			srv.URL + "/{z}/{x}/{y}.png",
			"interactive_layer",
			"2",
			"2",
			"-1",
			"-1",
			"1",
			"1",
			"y", // start download
			"n", // open preview
			"n", // save file
		}, "\n") + "\n"
		outBuf.Reset()
		runner = newTileRunner(strings.NewReader(interactiveInput), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		runner.openFn = func(s string) error { return nil }
		if err := runner.run(context.Background(), []string{"import"}); err != nil {
			t.Fatalf("interactive import failed: %v\nOutput:\n%s", err, outBuf.String())
		}
		if !strings.Contains(outBuf.String(), "Export discarded.") {
			t.Fatalf("expected Export discarded in output:\n%s", outBuf.String())
		}

		// 4. Interactive import (decline download confirmation)
		cancelInput := strings.Join([]string{
			srv.URL + "/{z}/{x}/{y}.png",
			"cancelled_layer",
			"2",
			"2",
			"-1",
			"-1",
			"1",
			"1",
			"n", // decline start download
		}, "\n") + "\n"
		outBuf.Reset()
		runner = newTileRunner(strings.NewReader(cancelInput), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		if err := runner.run(context.Background(), []string{"import"}); err != nil {
			t.Fatalf("interactive cancel failed: %v\nOutput:\n%s", err, outBuf.String())
		}
		if !strings.Contains(outBuf.String(), "Download cancelled.") {
			t.Fatalf("expected Download cancelled in output:\n%s", outBuf.String())
		}
	})

	t.Run("Regional PBF vector tile URL with 404 on 1/0/0", func(t *testing.T) {
		pbfPayload := []byte{0x1a, 0x05, 0x74, 0x65, 0x73, 0x74, 0x31}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/1/0/0.pbf" || r.URL.Path == "/2/1/1.pbf" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/x-protobuf")
			_, _ = w.Write(pbfPayload)
		}))
		defer srv.Close()

		outDir := t.TempDir()
		var outBuf, errBuf bytes.Buffer
		runner := newTileRunner(strings.NewReader(""), &outBuf, &errBuf)
		runner.httpClient = srv.Client()
		runner.openFn = func(s string) error { return nil }

		err := runner.run(context.Background(), []string{
			"import",
			"--url", srv.URL + "/{z}/{x}/{y}.pbf",
			"--name", "Regional PBF Layer",
			"--bounds", "-1,-1,1,1",
			"--min-zoom", "2",
			"--max-zoom", "2",
			"--output", outDir,
			"--yes",
		})
		if err != nil {
			t.Fatalf("Regional PBF import failed: %v\nOutput:\n%s", err, outBuf.String())
		}

		expectedFile := filepath.Join(outDir, "regional_pbf_layer.zip")
		if _, err := os.Stat(expectedFile); err != nil {
			t.Fatalf("expected output .zip at %s: %v", expectedFile, err)
		}
		if !strings.Contains(outBuf.String(), "Tiles downloaded successfully (3 tiles).") {
			t.Fatalf("expected 3 downloaded tiles (1 skipped 404), got:\n%s", outBuf.String())
		}
	})
}
