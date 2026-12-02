package api

import (
	"archive/zip"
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
	"time"

	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/storage"
)

func TestStandaloneCustomLocalTilesExportAndPublicShare(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := &config.Config{
		WorkspaceTTL:       time.Hour,
		MaxUploadSizeBytes: 50 << 20,
		AppPublicURL:       "http://localhost:8000",
	}
	sm, err := storage.NewStorageManager(filepath.Join(tmpDir, "sessions"), filepath.Join(tmpDir, "uploads"), filepath.Join(tmpDir, "processed"))
	if err != nil {
		t.Fatalf("storage init: %v", err)
	}
	repo := repository.NewSessionRepository()
	rt := NewStandaloneRouter(cfg, repo, sm)
	handler := rt.BuildHandler()

	// 1. Create workspace session and populate real raster + GIS overlay + building + icon point
	sess := repo.CreateSession()
	sid := sess.ID

	imgPath := filepath.Join(tmpDir, "site.png")
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 34, G: 139, B: 34, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	if err := os.WriteFile(imgPath, pngBuf.Bytes(), 0644); err != nil {
		t.Fatalf("write site.png: %v", err)
	}

	ds := &models.Dataset{
		ID:                 "ds_local_tiles_1",
		SessionID:          sid,
		Filename:           "site.png",
		FileSize:           int64(pngBuf.Len()),
		StoragePath:        imgPath,
		GeoreferenceStatus: "completed",
		ExtractedMetadata: map[string]interface{}{
			"crs":    "EPSG:4326",
			"bounds": map[string]interface{}{"min_x": 75.74, "min_y": 23.16, "max_x": 75.76, "max_y": 23.18},
		},
	}
	if err := repo.InsertDataset(sid, ds); err != nil {
		t.Fatalf("InsertDataset: %v", err)
	}
	_, _ = repo.CreateBuilding(sid, &models.Building{ID: "bld_1", SessionID: sid, Name: "Main Hall"})
	_, _ = repo.CreateIconPoint(sid, &models.IconPoint{ID: "ico_1", Name: "Gate A", Longitude: 75.75, Latitude: 23.17})

	ctx := context.Background()
	lyr, err := rt.temporary.gis.CreateLayer(ctx, models.CreateLayerRequest{
		MapID:        sid,
		LayerName:    "Boundary Overlay",
		LayerType:    "vector",
		GeometryType: "Polygon",
		CRS:          "EPSG:4326",
		Bounds:       []float64{75.745, 23.165, 75.755, 23.175},
	})
	if err != nil {
		t.Fatalf("CreateLayer: %v", err)
	}
	_, _ = rt.temporary.gis.CreateFeatureBatch(ctx, "", []models.BatchFeatureItem{
		{
			Request: models.CreateFeatureRequest{
				LayerID:    lyr.LayerID,
				Geometry:   models.GeoJSONGeometry{Type: "Polygon", Coordinates: json.RawMessage(`[[[75.745,23.165],[75.755,23.165],[75.755,23.175],[75.745,23.175],[75.745,23.165]]]`)},
				Properties: map[string]interface{}{"label": "Zone"},
			},
			WKT:  `{"type":"Polygon","coordinates":[[[75.745,23.165],[75.755,23.165],[75.755,23.175],[75.745,23.175],[75.745,23.165]]]}`,
			SRID: 4326,
		},
	})

	// 2. Reject unsupported formats with HTTP 400
	for _, badFmt := range []string{"mbtiles", "geotiff", "png", "jpeg", "mtmap", "project_zip", "viewscape_complete"} {
		badReq := httptest.NewRequest(http.MethodPost, "/api/export", bytes.NewBufferString(`{"format":"`+badFmt+`","project_name":"Bad"}`))
		badReq.Header.Set("X-Session-ID", sid)
		badRec := httptest.NewRecorder()
		handler.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("expected HTTP 400 for unsupported format %q, got %d: %s", badFmt, badRec.Code, badRec.Body.String())
		}
	}

	// Removed /api/export/mtmap endpoint must not succeed
	mtReq := httptest.NewRequest(http.MethodPost, "/api/export/mtmap", bytes.NewBufferString(`{}`))
	mtReq.Header.Set("X-Session-ID", sid)
	mtRec := httptest.NewRecorder()
	handler.ServeHTTP(mtRec, mtReq)
	if mtRec.Code == http.StatusOK {
		t.Fatalf("expected /api/export/mtmap to be removed, got 200")
	}

	// 3. Export Custom_Local_Tiles.zip via POST /api/export
	expReq := httptest.NewRequest(http.MethodPost, "/api/export", bytes.NewBufferString(`{"format":"custom_local_tiles","project_name":"Ujjain Offline Map","options":{"min_zoom":15,"max_zoom":16}}`))
	expReq.Header.Set("X-Session-ID", sid)
	expRec := httptest.NewRecorder()
	handler.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("POST /api/export failed (%d): %s", expRec.Code, expRec.Body.String())
	}
	if disp := expRec.Header().Get("Content-Disposition"); !strings.Contains(disp, "Custom_Local_Tiles.zip") {
		t.Fatalf("expected Content-Disposition with Custom_Local_Tiles.zip, got %q", disp)
	}
	zipBytes := expRec.Body.Bytes()
	outZip := filepath.Join(tmpDir, "Custom_Local_Tiles.zip")
	if err := os.WriteFile(outZip, zipBytes, 0644); err != nil {
		t.Fatalf("write outZip: %v", err)
	}
	valRes, valErr := services.ValidateExport(outZip, "custom_local_tiles", sid)
	if valErr != nil || !valRes.Valid {
		t.Fatalf("ValidateExport failed: %v", valErr)
	}

	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	entries := make(map[string]bool)
	for _, f := range zr.File {
		entries[f.Name] = true
	}
	for _, reqEntry := range []string{"metadata.json", "tilemapresource.xml", "leaflet.html", "index.html"} {
		if !entries[reqEntry] {
			t.Fatalf("missing required root entry %q in Custom_Local_Tiles.zip", reqEntry)
		}
	}

	// 4. Publish shareable link -> inspect -> path traversal blocked -> delete -> 404
	pubReq := httptest.NewRequest(http.MethodPost, "/api/publish", bytes.NewBufferString(`{"name":"Shared Ujjain"}`))
	pubReq.Header.Set("X-Session-ID", sid)
	pubRec := httptest.NewRecorder()
	handler.ServeHTTP(pubRec, pubReq)
	if pubRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/publish failed (%d): %s", pubRec.Code, pubRec.Body.String())
	}
	var pubParsed struct {
		Data struct {
			ID         string `json:"id"`
			SharePath  string `json:"share_path"`
			PackageURL string `json:"package_url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(pubRec.Body.Bytes(), &pubParsed)
	if pubParsed.Data.ID == "" || pubParsed.Data.SharePath == "" {
		t.Fatalf("expected valid share id and path: %s", pubRec.Body.String())
	}

	shReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.SharePath, nil)
	shRec := httptest.NewRecorder()
	handler.ServeHTTP(shRec, shReq)
	if shRec.Code != http.StatusOK || !bytes.Contains(shRec.Body.Bytes(), []byte(services.MTMapFormatID)) {
		t.Fatalf("GET %s failed (%d): %s", pubParsed.Data.SharePath, shRec.Code, shRec.Body.String())
	}

	dlReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.PackageURL, nil)
	dlRec := httptest.NewRecorder()
	handler.ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK || dlRec.Body.Len() == 0 {
		t.Fatalf("GET %s failed (%d)", pubParsed.Data.PackageURL, dlRec.Code)
	}

	travReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.SharePath+"/../secret", nil)
	travRec := httptest.NewRecorder()
	handler.ServeHTTP(travRec, travReq)
	if travRec.Code == http.StatusOK {
		t.Fatalf("expected path traversal rejection, got 200")
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/publish/"+pubParsed.Data.ID, nil)
	delRec := httptest.NewRecorder()
	handler.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/publish/%s failed (%d): %s", pubParsed.Data.ID, delRec.Code, delRec.Body.String())
	}
	afterReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.SharePath, nil)
	afterRec := httptest.NewRecorder()
	handler.ServeHTTP(afterRec, afterReq)
	if afterRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after deleting published map, got %d", afterRec.Code)
	}
}
