package tests

import (
	"archive/zip"
	"bytes"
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

	"github.com/malikharman0823/veracity-maps/api"
	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/storage"
)

func writeCustomTilesTestImage(path string, w, h int) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 30, G: 120, B: 200, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func TestCustomLocalTiles_ExportAndStrictValidation(t *testing.T) {
	tmpDir := t.TempDir()
	sm, err := storage.NewStorageManager(
		filepath.Join(tmpDir, "sessions"),
		filepath.Join(tmpDir, "uploads"),
		filepath.Join(tmpDir, "processed"),
	)
	if err != nil {
		t.Fatalf("NewStorageManager: %v", err)
	}
	repo := repository.NewSessionRepository()
	sess := repo.CreateSession()
	dsID := "ds_clt_strict"
	dsDir := sm.GetDatasetDir(sess.ID, dsID)
	_ = os.MkdirAll(dsDir, 0755)

	rasterPath := filepath.Join(dsDir, "floor.png")
	if err := writeCustomTilesTestImage(rasterPath, 64, 64); err != nil {
		t.Fatalf("writeCustomTilesTestImage: %v", err)
	}

	ds := &models.Dataset{
		ID:                 dsID,
		SessionID:          sess.ID,
		Filename:           "floor.png",
		StoragePath:        rasterPath,
		GeoreferenceStatus: "completed",
		ExtractedMetadata: map[string]interface{}{
			"crs":    "EPSG:4326",
			"bounds": map[string]float64{"min_x": 75.74, "min_y": 23.16, "max_x": 75.76, "max_y": 23.18},
		},
	}
	if err := repo.InsertDataset(sess.ID, ds); err != nil {
		t.Fatalf("InsertDataset: %v", err)
	}

	es := services.NewExportService(repo, sm)
	minZ, maxZ := 15, 16
	zipPath, filename, err := es.GenerateCustomLocalTilesExport(sess.ID, dsID, services.SelectiveExportParams{
		Format:      "custom_local_tiles",
		ProjectName: "Strict Local Tiles",
		Options: &services.SelectiveExportOptions{
			ZoomConfig: &services.ZoomConfiguration{
				MinZoom: &minZ,
				MaxZoom: &maxZ,
			},
		},
	})
	if err != nil {
		t.Fatalf("GenerateCustomLocalTilesExport failed: %v", err)
	}
	if filename != "Custom_Local_Tiles.zip" {
		t.Fatalf("expected filename Custom_Local_Tiles.zip, got %q", filename)
	}

	// Validate strictly
	valRes, valErr := services.ValidateExport(zipPath, "custom_local_tiles", dsID)
	if valErr != nil || !valRes.Valid {
		t.Fatalf("ValidateExport failed: %v", valErr)
	}
	insp, inspErr := services.InspectCustomLocalTilesZIP(zipPath)
	if inspErr != nil || insp.TileCount == 0 {
		t.Fatalf("InspectCustomLocalTilesZIP failed: %v (tiles=%v)", inspErr, insp)
	}
	if insp.MinZoom != minZ || insp.MaxZoom != maxZ {
		t.Fatalf("expected zoom range %d..%d, got %d..%d", minZ, maxZ, insp.MinZoom, insp.MaxZoom)
	}

	// Verify ZIP contents strictly match p3_webtiles_xyz structure
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("zip.OpenReader: %v", err)
	}
	defer zr.Close()

	entries := make(map[string]bool)
	for _, f := range zr.File {
		entries[f.Name] = true
		if strings.HasPrefix(f.Name, "Custom_Local_Tiles/") || strings.HasPrefix(f.Name, "Viewscape/") {
			t.Fatalf("unexpected wrapper directory in %q", f.Name)
		}
		if f.Name == "tile_config.json" || f.Name == "openlayers.html" || f.Name == "googlemaps.html" || f.Name == "doc.kml" {
			t.Fatalf("unexpected legacy file %q in archive", f.Name)
		}
	}
	for _, reqFile := range []string{"metadata.json", "tilemapresource.xml", "leaflet.html", "index.html"} {
		if !entries[reqFile] {
			t.Fatalf("missing required root file %q", reqFile)
		}
	}

	// Verify metadata.json fields
	for _, f := range zr.File {
		if f.Name == "metadata.json" {
			rc, _ := f.Open()
			var meta map[string]interface{}
			_ = json.NewDecoder(rc).Decode(&meta)
			_ = rc.Close()
			if meta["format"] != "png" {
				t.Fatalf("expected metadata.json format=png, got %v", meta["format"])
			}
			if meta["crs"] != "EPSG:3857" {
				t.Fatalf("expected metadata.json crs=EPSG:3857, got %v", meta["crs"])
			}
			if meta["profile"] != "mercator" {
				t.Fatalf("expected metadata.json profile=mercator, got %v", meta["profile"])
			}
		}
	}

	// Unsupported formats must be rejected
	for _, badFmt := range []string{"mbtiles", "geotiff", "tiff", "png", "jpeg", "jpg", "mtmap", "project_zip", "viewscape_complete"} {
		if _, err := services.ValidateExport(zipPath, badFmt, dsID); err == nil {
			t.Fatalf("expected ValidateExport to reject format %q", badFmt)
		}
		if _, _, err := es.GenerateExport(sess.ID, dsID, badFmt); err == nil {
			t.Fatalf("expected GenerateExport to reject format %q", badFmt)
		}
	}
}

func TestCustomLocalTiles_HTTPExportEndpoints(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		MaxUploadSizeBytes: 50 << 20,
	}
	sm, err := storage.NewStorageManager(
		filepath.Join(tmpDir, "sessions"),
		filepath.Join(tmpDir, "uploads"),
		filepath.Join(tmpDir, "processed"),
	)
	if err != nil {
		t.Fatalf("NewStorageManager: %v", err)
	}
	repo := repository.NewSessionRepository()
	rt := api.NewStandaloneRouter(cfg, repo, sm)
	handler := rt.BuildHandler()

	sess := repo.CreateSession()
	dsID := "ds_http_clt"
	dsDir := sm.GetDatasetDir(sess.ID, dsID)
	_ = os.MkdirAll(dsDir, 0755)
	rasterPath := filepath.Join(dsDir, "site.png")
	if err := writeCustomTilesTestImage(rasterPath, 32, 32); err != nil {
		t.Fatalf("writeCustomTilesTestImage: %v", err)
	}

	if err := repo.InsertDataset(sess.ID, &models.Dataset{
		ID:                 dsID,
		SessionID:          sess.ID,
		Filename:           "site.png",
		StoragePath:        rasterPath,
		GeoreferenceStatus: "completed",
		ExtractedMetadata: map[string]interface{}{
			"crs":    "EPSG:4326",
			"bounds": map[string]float64{"min_x": 75.74, "min_y": 23.16, "max_x": 75.76, "max_y": 23.18},
		},
	}); err != nil {
		t.Fatalf("InsertDataset: %v", err)
	}

	// Unsupported formats -> HTTP 400
	for _, badFmt := range []string{"mbtiles", "geotiff", "png", "mtmap", "project_zip", "viewscape_complete"} {
		req := httptest.NewRequest(http.MethodPost, "/datasets/"+dsID+"/export", bytes.NewBufferString(`{"format":"`+badFmt+`"}`))
		req.Header.Set("X-Session-ID", sess.ID)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("POST /datasets/%s/export format=%s expected 400, got %d: %s", dsID, badFmt, rec.Code, rec.Body.String())
		}

		getReq := httptest.NewRequest(http.MethodGet, "/datasets/"+dsID+"/export?format="+badFmt, nil)
		getReq.Header.Set("X-Session-ID", sess.ID)
		getRec := httptest.NewRecorder()
		handler.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusBadRequest {
			t.Fatalf("GET /datasets/%s/export?format=%s expected 400, got %d: %s", dsID, badFmt, getRec.Code, getRec.Body.String())
		}
	}

	// Canonical custom_local_tiles JSON response
	zMin, zMax := 15, 16
	body, _ := json.Marshal(map[string]interface{}{
		"format":       "custom_local_tiles",
		"project_name": "HTTP Test",
		"options": map[string]interface{}{
			"zoom_config": map[string]interface{}{
				"min_zoom": zMin,
				"max_zoom": zMax,
			},
		},
	})
	okReq := httptest.NewRequest(http.MethodPost, "/datasets/"+dsID+"/export", bytes.NewReader(body))
	okReq.Header.Set("X-Session-ID", sess.ID)
	okRec := httptest.NewRecorder()
	handler.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("POST /datasets/%s/export failed (%d): %s", dsID, okRec.Code, okRec.Body.String())
	}

	var wrapper struct {
		Success bool `json:"success"`
		Data    struct {
			Status      string `json:"status"`
			Format      string `json:"format"`
			Filename    string `json:"filename"`
			DownloadURL string `json:"download_url"`
			FileSize    int64  `json:"file_size"`
			TileCount   int    `json:"tile_count"`
			MinZoom     int    `json:"min_zoom"`
			MaxZoom     int    `json:"max_zoom"`
		} `json:"data"`
	}
	if err := json.Unmarshal(okRec.Body.Bytes(), &wrapper); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	parsed := wrapper.Data
	if !wrapper.Success || parsed.Status != "completed" || parsed.Format != "custom_local_tiles" || parsed.Filename != "Custom_Local_Tiles.zip" {
		t.Fatalf("unexpected response metadata: %+v (raw: %s)", wrapper, okRec.Body.String())
	}
	if parsed.TileCount == 0 || parsed.FileSize == 0 || parsed.MinZoom != 15 || parsed.MaxZoom != 16 {
		t.Fatalf("unexpected tile/zoom metrics: %+v", parsed)
	}
}
