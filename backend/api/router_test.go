package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthEndpoint(t *testing.T) {
	router := SetupRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body["status"] != "ok" || body["service"] != "veracity-maps" {
		t.Fatalf("unexpected health body: %v", body)
	}

	// Method not allowed on health
	reqPost := httptest.NewRequest(http.MethodPost, "/api/health", nil)
	recPost := httptest.NewRecorder()
	router.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", recPost.Code)
	}
}

func TestTileURLExportEndpointValidationAndSSRF(t *testing.T) {
	router := SetupRouter()

	t.Run("GET returns 405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/export/tile-url", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("expected 405, got %d", rec.Code)
		}
	})

	t.Run("unknown JSON field returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/export/tile-url", bytes.NewBufferString(`{"unknown":1}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("trailing JSON returns 400", func(t *testing.T) {
		payload := `{"source_type":"xyz","name":"A","id":"a","url_template":"https://tiles.example.com/{z}/{x}/{y}.png","bounds":[0,0,1,1],"min_zoom":0,"max_zoom":0}{"extra":1}`
		req := httptest.NewRequest(http.MethodPost, "/api/export/tile-url", bytes.NewBufferString(payload))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("SSRF loopback URL is blocked", func(t *testing.T) {
		payload := `{"source_type":"xyz","name":"Local","id":"local_1","url_template":"http://127.0.0.1:8080/{z}/{x}/{y}.png","bounds":[-0.1,51.5,0.0,51.55],"min_zoom":10,"max_zoom":10}`
		req := httptest.NewRequest(http.MethodPost, "/api/export/tile-url", bytes.NewBufferString(payload))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("expected 502 for blocked loopback SSRF, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}
