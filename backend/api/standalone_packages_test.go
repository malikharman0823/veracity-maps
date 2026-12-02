package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/storage"
)

func TestStandaloneMTMapExportReopenAndPublicShare(t *testing.T) {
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

	// 1. Create workspace session and populate raster + GIS overlay + building + icon point
	sess := repo.CreateSession()
	sid := sess.ID

	imgPath := filepath.Join(tmpDir, "site.png")
	_ = os.WriteFile(imgPath, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D}, 0644)
	ds := &models.Dataset{
		ID:                 "ds_mtmap_1",
		SessionID:          sid,
		Filename:           "site.png",
		FileSize:           12,
		StoragePath:        imgPath,
		GeoreferenceStatus: "completed",
		ExtractedMetadata: map[string]interface{}{
			"crs":    "EPSG:4326",
			"bounds": map[string]interface{}{"min_x": 75.7, "min_y": 23.1, "max_x": 75.8, "max_y": 23.2},
		},
	}
	if err := repo.InsertDataset(sid, ds); err != nil {
		t.Fatalf("InsertDataset: %v", err)
	}
	_, _ = repo.CreateBuilding(sid, &models.Building{ID: "bld_1", SessionID: sid, Name: "Main Hall"})
	_, _ = repo.CreateIconPoint(sid, &models.IconPoint{ID: "ico_1", Name: "Gate A", Longitude: 75.75, Latitude: 23.15})

	ctx := context.Background()
	lyr, err := rt.temporary.gis.CreateLayer(ctx, models.CreateLayerRequest{
		MapID:        sid,
		LayerName:    "Boundary Overlay",
		LayerType:    "vector",
		GeometryType: "Point",
		CRS:          "EPSG:4326",
		Bounds:       []float64{75.72, 23.12, 75.78, 23.18},
	})
	if err != nil {
		t.Fatalf("CreateLayer: %v", err)
	}
	_, _ = rt.temporary.gis.CreateFeatureBatch(ctx, "", []models.BatchFeatureItem{
		{
			Request: models.CreateFeatureRequest{
				LayerID:    lyr.LayerID,
				Geometry:   models.GeoJSONGeometry{Type: "Point", Coordinates: json.RawMessage(`[75.75,23.15]`)},
				Properties: map[string]interface{}{"label": "Center"},
			},
			WKT:  `{"type":"Point","coordinates":[75.75,23.15]}`,
			SRID: 4326,
		},
	})

	// 2. Export .mtmap package
	expReq := httptest.NewRequest(http.MethodPost, "/api/export", bytes.NewBufferString(`{"name":"Ujjain Offline Map"}`))
	expReq.Header.Set("X-Session-ID", sid)
	expRec := httptest.NewRecorder()
	handler.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK {
		t.Fatalf("POST /api/export failed (%d): %s", expRec.Code, expRec.Body.String())
	}
	if gotFmt := expRec.Header().Get("X-Package-Format"); gotFmt != services.MTMapFormatID {
		t.Fatalf("expected X-Package-Format=%s, got %q", services.MTMapFormatID, gotFmt)
	}
	mtmapBytes := expRec.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(mtmapBytes), int64(len(mtmapBytes)))
	if err != nil {
		t.Fatalf("invalid mtmap zip: %v", err)
	}
	if len(zr.File) < 6 {
		t.Fatalf("expected at least 6 entries in .mtmap, got %d", len(zr.File))
	}

	// 3. Reopen .mtmap in a brand new workspace without original datasets
	sess2 := repo.CreateSession()
	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	fw, _ := mw.CreateFormFile("file", "ujjain.mtmap")
	_, _ = fw.Write(mtmapBytes)
	_ = mw.Close()

	openReq := httptest.NewRequest(http.MethodPost, "/api/maps/open", &bodyBuf)
	openReq.Header.Set("Content-Type", mw.FormDataContentType())
	openReq.Header.Set("X-Session-ID", sess2.ID)
	openRec := httptest.NewRecorder()
	handler.ServeHTTP(openRec, openReq)
	if openRec.Code != http.StatusOK {
		t.Fatalf("POST /api/maps/open failed (%d): %s", openRec.Code, openRec.Body.String())
	}
	var openParsed struct {
		Data services.MTMapOpenResult `json:"data"`
	}
	_ = json.Unmarshal(openRec.Body.Bytes(), &openParsed)
	if openParsed.Data.RestoredRasters != 1 || openParsed.Data.RestoredOverlays != 1 ||
		openParsed.Data.RestoredBuildings != 1 || openParsed.Data.RestoredIcons != 1 {
		t.Fatalf("unexpected reopen counts: %+v", openParsed.Data)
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

	// Public manifest GET without session or auth
	shReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.SharePath, nil)
	shRec := httptest.NewRecorder()
	handler.ServeHTTP(shRec, shReq)
	if shRec.Code != http.StatusOK || !bytes.Contains(shRec.Body.Bytes(), []byte(services.MTMapFormatID)) {
		t.Fatalf("GET %s failed (%d): %s", pubParsed.Data.SharePath, shRec.Code, shRec.Body.String())
	}

	// Public package download
	dlReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.PackageURL, nil)
	dlRec := httptest.NewRecorder()
	handler.ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK || dlRec.Body.Len() == 0 {
		t.Fatalf("GET %s failed (%d)", pubParsed.Data.PackageURL, dlRec.Code)
	}

	// Path traversal attempt on /shared/:id/../etc/passwd must be rejected
	travReq := httptest.NewRequest(http.MethodGet, pubParsed.Data.SharePath+"/../secret", nil)
	travRec := httptest.NewRecorder()
	handler.ServeHTTP(travRec, travReq)
	if travRec.Code == http.StatusOK {
		t.Fatalf("expected path traversal rejection, got 200")
	}

	// Delete published map -> subsequent GET returns 404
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
	_ = io.Discard
}
