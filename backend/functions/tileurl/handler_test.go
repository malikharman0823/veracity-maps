package tileurl

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
)

func TestHandlerExportValidationResponses(t *testing.T) {
	h := NewHandler()

	t.Run("rejects unknown fields", func(t *testing.T) {
		body := `{"source_type":"xyz","unknown_field":1}`
		req := httptest.NewRequest(http.MethodPost, "/api/export/tile-url", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.Export(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
		var errResp models.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("invalid error JSON: %v", err)
		}
		if errResp.Success || errResp.Error.Code != "INVALID_JSON" {
			t.Fatalf("unexpected error response: %+v", errResp)
		}
	})

	t.Run("rejects trailing JSON", func(t *testing.T) {
		body := `{"source_type":"xyz","name":"a","id":"a","url_template":"https://example.com/{z}/{x}/{y}.png","bounds":[-1,0,1,1]}{}`
		req := httptest.NewRequest(http.MethodPost, "/api/export/tile-url", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.Export(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("rejects invalid export request", func(t *testing.T) {
		body := `{"source_type":"wms","name":"a","id":"a","url_template":"https://example.com/{z}/{x}/{y}.png","bounds":[-1,0,1,1]}`
		req := httptest.NewRequest(http.MethodPost, "/api/export/tile-url", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.Export(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
		var errResp models.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("invalid error JSON: %v", err)
		}
		if errResp.Error.Code != "INVALID_TILE_EXPORT_REQUEST" {
			t.Fatalf("unexpected error code: %s", errResp.Error.Code)
		}
	})
}

func TestBuildExportFilenameAlwaysUsesXtramapcache(t *testing.T) {
	cases := []struct {
		outputName string
		id         string
		want       string
	}{
		{"", "my_layer", "my_layer_base_layer.xtramapcache"},
		{"..", "my_layer", "my_layer_base_layer.xtramapcache"},
		{"custom_export", "my_layer", "custom_export.xtramapcache"},
		{"custom_export.zip", "my_layer", "custom_export.xtramapcache"},
		{"custom_export.ZIP", "my_layer", "custom_export.xtramapcache"},
		{"custom_export.xtramapcache", "my_layer", "custom_export.xtramapcache"},
		{"dir/my layer!.zip", "my_layer", "my_layer_.xtramapcache"},
	}

	for _, tc := range cases {
		got := buildExportFilename(tc.outputName, tc.id)
		if got != tc.want {
			t.Errorf("buildExportFilename(%q, %q) = %q, want %q", tc.outputName, tc.id, got, tc.want)
		}
	}
}
