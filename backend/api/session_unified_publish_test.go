package api_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/api"
	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

func testSessionServer(t *testing.T) (*httptest.Server, *repository.SessionRepository, *storage.StorageManager, string) {
	t.Helper()
	root := t.TempDir()
	sm, err := storage.NewStorageManager(
		filepath.Join(root, "sessions"),
		filepath.Join(root, "uploads"),
		filepath.Join(root, "processed"),
	)
	if err != nil {
		t.Fatal(err)
	}
	pubDir := filepath.Join(root, "published")
	repo := repository.NewSessionRepository()
	cfg := &config.Config{
		WorkspaceTTL:             time.Hour,
		SessionIdleTimeout:       time.Hour,
		SessionMaxLifetime:       24 * time.Hour,
		SessionHeartbeatInterval: 30 * time.Second,
		SessionReattachGrace:     15 * time.Second,
		MaxUploadSizeBytes:       10 * 1024 * 1024,
		PublishedStorageDir:      pubDir,
	}
	server := httptest.NewServer(api.NewStandaloneRouter(cfg, repo, sm).BuildHandler())
	t.Cleanup(server.Close)
	return server, repo, sm, pubDir
}

func TestSessionLifecycleCredentialsAndReattach(t *testing.T) {
	server, _, sm, _ := testSessionServer(t)

	// 1. Create two independent tab sessions
	create := func() (string, string) {
		resp, err := server.Client().Post(server.URL+"/api/sessions", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /api/sessions status=%d", resp.StatusCode)
		}
		var body struct {
			Data struct {
				SessionID     string `json:"session_id"`
				SessionSecret string `json:"session_secret"`
				Status        string `json:"status"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Data.SessionID == "" || body.Data.SessionSecret == "" || body.Data.Status != "active" {
			t.Fatalf("unexpected session create response: %+v", body)
		}
		return body.Data.SessionID, body.Data.SessionSecret
	}

	sid1, sec1 := create()
	sid2, sec2 := create()
	if sid1 == sid2 || sec1 == sec2 {
		t.Fatal("expected unique session IDs and secrets per tab")
	}

	// Verify isolated session directory structure was created
	if _, err := os.Stat(filepath.Join(sm.GetSessionDir(sid1), "uploads", "original")); err != nil {
		t.Fatalf("expected session uploads/original dir: %v", err)
	}

	// 2. Cross-session credential rejection
	reqWrong, _ := http.NewRequest(http.MethodGet, server.URL+"/api/sessions/status", nil)
	reqWrong.Header.Set("X-Session-ID", sid1)
	reqWrong.Header.Set("X-Session-Secret", sec2)
	respWrong, err := server.Client().Do(reqWrong)
	if err != nil {
		t.Fatal(err)
	}
	respWrong.Body.Close()
	if respWrong.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for mismatched session secret, got %d", respWrong.StatusCode)
	}

	// 3. Valid status check
	reqStatus, _ := http.NewRequest(http.MethodGet, server.URL+"/api/sessions/status", nil)
	reqStatus.Header.Set("X-Session-ID", sid1)
	reqStatus.Header.Set("X-Session-Secret", sec1)
	respStatus, err := server.Client().Do(reqStatus)
	if err != nil {
		t.Fatal(err)
	}
	respStatus.Body.Close()
	if respStatus.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/sessions/status got %d", respStatus.StatusCode)
	}

	// 4. Close beacon marks session closing and blocks new mutations
	closeBody, _ := json.Marshal(map[string]interface{}{
		"session_id":     sid1,
		"session_secret": sec1,
	})
	respClose, err := server.Client().Post(server.URL+"/api/sessions/close", "application/json", bytes.NewReader(closeBody))
	if err != nil {
		t.Fatal(err)
	}
	respClose.Body.Close()
	if respClose.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /api/sessions/close expected 202, got %d", respClose.StatusCode)
	}

	mutReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/maps/"+sid1+"/layers", bytes.NewBufferString(`{"layer_name":"Blocked","layer_type":"vector","geometry_type":"Point"}`))
	mutReq.Header.Set("Content-Type", "application/json")
	mutReq.Header.Set("X-Session-ID", sid1)
	mutReq.Header.Set("X-Session-Secret", sec1)
	mutResp, err := server.Client().Do(mutReq)
	if err != nil {
		t.Fatal(err)
	}
	mutResp.Body.Close()
	if mutResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 SESSION_CLOSING while closing, got %d", mutResp.StatusCode)
	}

	// 5. Heartbeat reattaches closing session (simulating browser refresh)
	hbReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/sessions/heartbeat", nil)
	hbReq.Header.Set("X-Session-ID", sid1)
	hbReq.Header.Set("X-Session-Secret", sec1)
	hbResp, err := server.Client().Do(hbReq)
	if err != nil {
		t.Fatal(err)
	}
	hbResp.Body.Close()
	if hbResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/sessions/heartbeat expected 200 reattach, got %d", hbResp.StatusCode)
	}

	// 6. Clear deletes session 1 while leaving session 2 intact
	clrReq, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/sessions/clear", nil)
	clrReq.Header.Set("X-Session-ID", sid1)
	clrReq.Header.Set("X-Session-Secret", sec1)
	clrResp, err := server.Client().Do(clrReq)
	if err != nil {
		t.Fatal(err)
	}
	clrResp.Body.Close()
	if clrResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/sessions/clear expected 200, got %d", clrResp.StatusCode)
	}

	// Session 2 remains active
	reqStatus2, _ := http.NewRequest(http.MethodGet, server.URL+"/api/sessions/status", nil)
	reqStatus2.Header.Set("X-Session-ID", sid2)
	reqStatus2.Header.Set("X-Session-Secret", sec2)
	respStatus2, err := server.Client().Do(reqStatus2)
	if err != nil {
		t.Fatal(err)
	}
	respStatus2.Body.Close()
	if respStatus2.StatusCode != http.StatusOK {
		t.Fatalf("expected session 2 to stay active, got %d", respStatus2.StatusCode)
	}
}

func TestUnifiedShareableMapSurvivesSessionDeletionAndRevokes(t *testing.T) {
	server, repo, sm, _ := testSessionServer(t)

	// 1. Create session
	sessResp, err := server.Client().Post(server.URL+"/api/sessions", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var sessData struct {
		Data struct {
			SessionID     string `json:"session_id"`
			SessionSecret string `json:"session_secret"`
		} `json:"data"`
	}
	_ = json.NewDecoder(sessResp.Body).Decode(&sessData)
	sessResp.Body.Close()
	sid := sessData.Data.SessionID
	sec := sessData.Data.SessionSecret

	// 2. Select Mappls + Ujjain CCTV base layer
	blReq, _ := http.NewRequest(http.MethodPut, server.URL+"/api/workspaces/"+sid+"/base-layer", bytes.NewBufferString(`{"base_layer_id":"mappls_ujjain_cctv"}`))
	blReq.Header.Set("Content-Type", "application/json")
	blReq.Header.Set("X-Session-ID", sid)
	blReq.Header.Set("X-Session-Secret", sec)
	blResp, err := server.Client().Do(blReq)
	if err != nil {
		t.Fatal(err)
	}
	blResp.Body.Close()
	if blResp.StatusCode != http.StatusOK {
		t.Fatalf("select base layer status=%d", blResp.StatusCode)
	}

	// 3. Add a GIS vector layer & point feature inside Ujjain
	lyrReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/maps/"+sid+"/layers", bytes.NewBufferString(`{"layer_name":"CCTV Locations","layer_type":"vector","geometry_type":"Point","crs":"EPSG:4326"}`))
	lyrReq.Header.Set("Content-Type", "application/json")
	lyrReq.Header.Set("X-Session-ID", sid)
	lyrReq.Header.Set("X-Session-Secret", sec)
	lyrResp, err := server.Client().Do(lyrReq)
	if err != nil {
		t.Fatal(err)
	}
	var lyrBody struct {
		Data struct {
			Layer struct {
				LayerID string `json:"layer_id"`
			} `json:"layer"`
			LayerID string `json:"layer_id"`
		} `json:"data"`
	}
	_ = json.NewDecoder(lyrResp.Body).Decode(&lyrBody)
	lyrResp.Body.Close()
	vectorLayerID := lyrBody.Data.Layer.LayerID
	if vectorLayerID == "" {
		vectorLayerID = lyrBody.Data.LayerID
	}

	featReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/layers/"+vectorLayerID+"/features", bytes.NewBufferString(`{"geometry":{"type":"Point","coordinates":[75.7885,23.1765]},"properties":{"name":"Cam 1"}}`))
	featReq.Header.Set("Content-Type", "application/json")
	featReq.Header.Set("X-Session-ID", sid)
	featReq.Header.Set("X-Session-Secret", sec)
	featResp, err := server.Client().Do(featReq)
	if err != nil {
		t.Fatal(err)
	}
	featResp.Body.Close()
	if featResp.StatusCode != http.StatusCreated && featResp.StatusCode != http.StatusOK {
		t.Fatalf("create vector feature status=%d", featResp.StatusCode)
	}

	// 4. Add a raster dataset with a real tile in session storage (0/0/0.png)
	sess, err := repo.GetSession(sid)
	if err != nil {
		t.Fatal(err)
	}
	dsID := "ds_raster_snap"
	tileDir := filepath.Join(sm.GetSessionDir(sid), "processed", "tiles", dsID)
	_ = os.MkdirAll(filepath.Join(tileDir, "0", "0"), 0755)
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 62, G: 207, B: 142, A: 255})
	_ = png.Encode(&pngBuf, img)
	_ = os.WriteFile(filepath.Join(tileDir, "0", "0", "0.png"), pngBuf.Bytes(), 0644)
	_ = sess
	if err := repo.InsertDataset(sid, &models.Dataset{
		ID:       dsID,
		Filename: "ujjain_ortho.tif",
		TilePath: tileDir,
		MapLayer: map[string]interface{}{"bounds": []float64{75.7, 23.1, 75.9, 23.25}},
	}); err != nil {
		t.Fatal(err)
	}

	// 5. Publish unified map snapshot
	pubReq, _ := http.NewRequest(http.MethodPost, server.URL+"/api/sessions/"+sid+"/maps/publish", bytes.NewBufferString(`{"name":"Ujjain Unified Map"}`))
	pubReq.Header.Set("Content-Type", "application/json")
	pubReq.Header.Set("X-Session-ID", sid)
	pubReq.Header.Set("X-Session-Secret", sec)
	pubResp, err := server.Client().Do(pubReq)
	if err != nil {
		t.Fatal(err)
	}
	var pubBody struct {
		Data struct {
			ShareToken string `json:"share_token"`
			MapID      string `json:"map_id"`
			SharePath  string `json:"share_path"`
			Manifest   struct {
				BaseLayer struct {
					ID   string `json:"id"`
					Type string `json:"type"`
				} `json:"base_layer"`
				RasterLayers []struct {
					ID string `json:"id"`
				} `json:"raster_layers"`
				VectorLayers []struct {
					ID string `json:"id"`
				} `json:"vector_layers"`
			} `json:"manifest"`
		} `json:"data"`
	}
	if err := json.NewDecoder(pubResp.Body).Decode(&pubBody); err != nil {
		t.Fatal(err)
	}
	pubResp.Body.Close()
	if pubResp.StatusCode != http.StatusCreated || pubBody.Data.ShareToken == "" {
		t.Fatalf("publish status=%d body=%+v", pubResp.StatusCode, pubBody)
	}
	if pubBody.Data.Manifest.BaseLayer.ID != "mappls_ujjain_cctv" || len(pubBody.Data.Manifest.RasterLayers) != 1 || len(pubBody.Data.Manifest.VectorLayers) != 1 {
		t.Fatalf("expected base+raster+vector in manifest: %+v", pubBody.Data.Manifest)
	}

	token := pubBody.Data.ShareToken

	// 6. Delete the originating session completely
	clrReq, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/sessions/clear", nil)
	clrReq.Header.Set("X-Session-ID", sid)
	clrReq.Header.Set("X-Session-Secret", sec)
	clrResp, err := server.Client().Do(clrReq)
	if err != nil {
		t.Fatal(err)
	}
	clrResp.Body.Close()
	if clrResp.StatusCode != http.StatusOK {
		t.Fatalf("clear session status=%d", clrResp.StatusCode)
	}

	// 7. Verify shared map, style.json, layers, base, raster PNG tile, and vector PBF tile all survive!
	for _, ep := range []string{
		"/api/shared/maps/" + token,
		"/api/shared/maps/" + token + "/style.json",
		"/api/shared/maps/" + token + "/layers",
		"/api/shared/maps/" + token + "/base",
	} {
		r, err := server.Client().Get(server.URL + ep)
		if err != nil {
			t.Fatalf("GET %s failed: %v", ep, err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET %s expected 200 after session deletion, got %d", ep, r.StatusCode)
		}
	}

	rTile, err := server.Client().Get(server.URL + "/api/shared/maps/" + token + "/raster/" + dsID + "/0/0/0")
	if err != nil {
		t.Fatal(err)
	}
	rBytes, _ := io.ReadAll(rTile.Body)
	rTile.Body.Close()
	if rTile.StatusCode != http.StatusOK || len(rBytes) == 0 {
		t.Fatalf("expected valid raster tile after session deletion, got status=%d len=%d", rTile.StatusCode, len(rBytes))
	}

	vTile, err := server.Client().Get(server.URL + "/api/shared/maps/" + token + "/vector/" + vectorLayerID + "/0/0/0.pbf")
	if err != nil {
		t.Fatal(err)
	}
	vBytes, _ := io.ReadAll(vTile.Body)
	vTile.Body.Close()
	if vTile.StatusCode != http.StatusOK || len(vBytes) == 0 {
		t.Fatalf("expected valid vector PBF tile after session deletion, got status=%d len=%d", vTile.StatusCode, len(vBytes))
	}

	// 8. Verify revocation on an active session blocks further public access
	sessResp2, err := server.Client().Post(server.URL+"/api/sessions", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var sessData2 struct {
		Data struct {
			SessionID     string `json:"session_id"`
			SessionSecret string `json:"session_secret"`
		} `json:"data"`
	}
	_ = json.NewDecoder(sessResp2.Body).Decode(&sessData2)
	sessResp2.Body.Close()

	pubReq2, _ := http.NewRequest(http.MethodPost, server.URL+"/api/sessions/"+sessData2.Data.SessionID+"/maps/publish", bytes.NewBufferString(`{"name":"Revocable Map"}`))
	pubReq2.Header.Set("Content-Type", "application/json")
	pubReq2.Header.Set("X-Session-ID", sessData2.Data.SessionID)
	pubReq2.Header.Set("X-Session-Secret", sessData2.Data.SessionSecret)
	pubResp2, err := server.Client().Do(pubReq2)
	if err != nil {
		t.Fatal(err)
	}
	var pubBody2 struct {
		Data struct {
			ShareToken string `json:"share_token"`
			MapID      string `json:"map_id"`
		} `json:"data"`
	}
	_ = json.NewDecoder(pubResp2.Body).Decode(&pubBody2)
	pubResp2.Body.Close()

	revReq, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/sessions/"+sessData2.Data.SessionID+"/maps/"+pubBody2.Data.MapID+"/publish", nil)
	revReq.Header.Set("X-Session-ID", sessData2.Data.SessionID)
	revReq.Header.Set("X-Session-Secret", sessData2.Data.SessionSecret)
	revResp, err := server.Client().Do(revReq)
	if err != nil {
		t.Fatal(err)
	}
	revResp.Body.Close()
	if revResp.StatusCode != http.StatusOK {
		t.Fatalf("revoke expected 200, got %d", revResp.StatusCode)
	}

	afterRev, err := server.Client().Get(server.URL + "/api/shared/maps/" + pubBody2.Data.ShareToken)
	if err != nil {
		t.Fatal(err)
	}
	afterRev.Body.Close()
	if afterRev.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after revocation, got %d", afterRev.StatusCode)
	}
}
