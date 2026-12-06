package baselayers

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/services/jobs"
)

func encodeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: 40, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestBaseLayerRasterGeorefAndExportWorkflow(t *testing.T) {
	mgr, err := jobs.NewManager()
	if err != nil {
		t.Fatalf("jobs.NewManager: %v", err)
	}
	h := NewHandler(mgr)

	// 1. Reject invalid file signature
	{
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "fake.png")
		_, _ = fw.Write([]byte("not a png"))
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/base-layer/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		h.Upload(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for fake PNG, got %d", rec.Code)
		}
	}

	// 2. Upload valid PNG
	var fileID string
	{
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "map.png")
		_, _ = fw.Write(encodeTestPNG(t, 128, 128))
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/base-layer/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		h.Upload(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload failed (%d): %s", rec.Code, rec.Body.String())
		}

		var resp struct {
			Success bool `json:"success"`
			File    struct {
				ID   string `json:"id"`
				Info struct {
					Format          string `json:"format"`
					IsGeoreferenced bool   `json:"is_georeferenced"`
				} `json:"info"`
			} `json:"file"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode upload resp: %v", err)
		}
		if !resp.Success || resp.File.Info.Format != "PNG" || resp.File.Info.IsGeoreferenced {
			t.Fatalf("unexpected upload response: %+v", resp)
		}
		fileID = resp.File.ID
	}

	// 3. Apply GCP georeferencing via GDAL
	var bounds []float64
	{
		payload := `{
			"file_id": "` + fileID + `",
			"method": "affine",
			"target_crs": "EPSG:3857",
			"gcps": [
				{"pixel_x": 0, "pixel_y": 0, "lon": 75.70, "lat": 23.20},
				{"pixel_x": 128, "pixel_y": 0, "lon": 75.80, "lat": 23.20},
				{"pixel_x": 0, "pixel_y": 128, "lon": 75.70, "lat": 23.10},
				{"pixel_x": 128, "pixel_y": 128, "lon": 75.80, "lat": 23.10}
			]
		}`
		req := httptest.NewRequest(http.MethodPost, "/api/base-layer/georeference", strings.NewReader(payload))
		rec := httptest.NewRecorder()
		h.Georeference(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("georeference failed (%d): %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Result struct {
				Bounds []float64 `json:"bounds"`
			} `json:"result"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		bounds = resp.Result.Bounds
		if len(bounds) != 4 {
			t.Fatalf("expected 4 bounds, got %v", bounds)
		}
	}

	// 4. Start raster export to .xtramapcache
	var jobID string
	{
		bJSON, _ := json.Marshal(bounds)
		payload := `{
			"input_type": "raster",
			"file_id": "` + fileID + `",
			"name": "Test Raster Export",
			"id": "test_raster_export",
			"bounds": ` + string(bJSON) + `,
			"min_zoom": 10,
			"max_zoom": 11
		}`
		req := httptest.NewRequest(http.MethodPost, "/api/base-layer/export", strings.NewReader(payload))
		rec := httptest.NewRecorder()
		h.StartExport(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("export start failed (%d): %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			JobID string `json:"job_id"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		jobID = resp.JobID
	}

	// 5. Poll job until completed
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/api/base-layer/job/"+jobID+"/progress", nil)
		rec := httptest.NewRecorder()
		h.JobRoutes(rec, req)

		var resp struct {
			Job jobs.JobRecord `json:"job"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp.Job.Status == jobs.StatusCompleted {
			break
		}
		if resp.Job.Status == jobs.StatusFailed {
			t.Fatalf("export job failed: %s", resp.Job.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}

	// 6. Download .xtramapcache and verify structure
	req := httptest.NewRequest(http.MethodGet, "/api/base-layer/export/"+jobID+"/download", nil)
	rec := httptest.NewRecorder()
	h.ExportRoutes(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("download failed (%d): %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), ".zip") {
		t.Fatalf("expected .zip Content-Disposition, got %q", rec.Header().Get("Content-Disposition"))
	}

	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("invalid .xtramapcache zip: %v", err)
	}
	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
	}
	for _, required := range []string{"metadata.json", "tilemapresource.xml", "leaflet.html", "index.html"} {
		if !found[required] {
			t.Fatalf("missing required entry %q in .xtramapcache", required)
		}
	}

	// 7. Verify preview endpoint serves metadata.json
	pReq := httptest.NewRequest(http.MethodGet, "/api/base-layer/export/"+jobID+"/preview/metadata.json", nil)
	pRec := httptest.NewRecorder()
	h.ExportRoutes(pRec, pReq)
	if pRec.Code != http.StatusOK {
		t.Fatalf("preview metadata failed: %d", pRec.Code)
	}
	metaBytes, _ := io.ReadAll(pRec.Body)
	if !strings.Contains(string(metaBytes), "test_raster_export") {
		t.Fatalf("unexpected preview metadata: %s", string(metaBytes))
	}
}
