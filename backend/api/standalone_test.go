package api_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/api"
	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

func standaloneServer(t *testing.T) (*httptest.Server, *repository.SessionRepository, *storage.StorageManager) {
	return standaloneServerWithUploadLimit(t, 1024*1024)
}

func standaloneServerWithUploadLimit(t *testing.T, uploadLimit int64) (*httptest.Server, *repository.SessionRepository, *storage.StorageManager) {
	t.Helper()
	root := t.TempDir()
	sm, err := storage.NewStorageManager(filepath.Join(root, "sessions"), filepath.Join(root, "uploads"), filepath.Join(root, "processed"))
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSessionRepository()
	cfg := &config.Config{WorkspaceTTL: time.Hour, MaxUploadSizeBytes: uploadLimit}
	server := httptest.NewServer(api.NewStandaloneRouter(cfg, repo, sm).BuildHandler())
	t.Cleanup(server.Close)
	return server, repo, sm
}

func TestStandaloneRetiresAccountsAndCollaboration(t *testing.T) {
	server, _, _ := standaloneServer(t)
	for _, path := range []string{"/api/auth/login", "/api/auth/otp/send", "/api/v1/auth/register", "/api/profile", "/api/projects", "/api/map-invitations/example", "/api/maps/example/shares", "/api/user/files"} {
		response, err := server.Client().Post(server.URL+path, "application/json", bytes.NewBufferString(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusGone {
			t.Errorf("%s status=%d, want 410", path, response.StatusCode)
		}
	}
}

func TestStandaloneAnonymousGISLayerCreation(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid := repo.CreateSession().ID
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/maps/"+sid+"/layers", bytes.NewBufferString(`{"layer_name":"Survey","layer_type":"vector","geometry_type":"Point","crs":"EPSG:4326"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Session-ID", sid)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result struct {
		Data struct {
			Name string `json:"layer_name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusCreated || result.Data.Name != "Survey" {
		t.Fatalf("anonymous create status=%d result=%+v", response.StatusCode, result)
	}
}

func TestStandaloneClearRemovesUploadedFilesAndWorkspace(t *testing.T) {
	server, repo, sm := standaloneServer(t)
	sid := repo.CreateSession().ID
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "plan.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(part, image.NewRGBA(image.Rect(0, 0, 300, 200))); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/upload", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("X-Session-ID", sid)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		t.Fatalf("upload status=%d", response.StatusCode)
	}
	if _, err := os.Stat(sm.GetSessionDir(sid)); err != nil {
		t.Fatalf("source not retained before clear: %v", err)
	}
	request, _ = http.NewRequest(http.MethodDelete, server.URL+"/api/workspace", nil)
	request.Header.Set("X-Session-ID", sid)
	response, err = server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("clear status=%d", response.StatusCode)
	}
	if _, err := repo.GetSession(sid); err == nil {
		t.Fatal("cleared workspace remains in memory")
	}
	if _, err := os.Stat(sm.GetSessionDir(sid)); !os.IsNotExist(err) {
		t.Fatalf("cleared source remains on disk: %v", err)
	}
}

func TestStandaloneRejectsUnsafeWorkspaceReferences(t *testing.T) {
	server, _, _ := standaloneServer(t)
	for _, sid := range []string{"map_../../outside", "sess_..\\outside", "arbitrary"} {
		request, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/workspace", nil)
		request.Header.Set("X-Session-ID", sid)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Errorf("unsafe reference %q returned %d", sid, response.StatusCode)
		}
	}
}

func TestStandaloneRejectsUntrustedOriginBeforeMutation(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid := repo.CreateSession().ID
	request, _ := http.NewRequest(http.MethodDelete, server.URL+"/api/workspace", nil)
	request.Header.Set("X-Session-ID", sid)
	request.Header.Set("Origin", "https://untrusted.example")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("untrusted origin status=%d", response.StatusCode)
	}
	if _, err := repo.GetSession(sid); err != nil {
		t.Fatal("untrusted origin cleared workspace")
	}
}

func TestStandaloneLocalTileExportDoesNotRequireAccount(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid := repo.CreateSession().ID
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/export/custom-local-tiles", bytes.NewBufferString(`{}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Session-ID", sid)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusBadRequest || result.Error.Code == "UNAUTHORIZED" {
		t.Fatalf("empty export should reach dataset validation, got %d %q", response.StatusCode, result.Error.Code)
	}
}

func TestStandaloneLiveMapDisplayAPI(t *testing.T) {
	server, repo, _ := standaloneServer(t)
	sid := repo.CreateSession().ID

	// 1. Select Mappls + Ujjain CCTV on the workspace
	putReq, _ := http.NewRequest(
		http.MethodPut,
		server.URL+"/api/workspaces/"+sid+"/base-layer",
		bytes.NewBufferString(`{"base_layer_id":"mappls_ujjain_cctv","opacity":0.8,"visibility":true}`),
	)
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := server.Client().Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("select workspace base layer status=%d, want 200", putResp.StatusCode)
	}

	// 2. Fetch workspace live-map JSON and verify it reflects Mappls + Ujjain CCTV
	liveResp, err := server.Client().Get(server.URL + "/api/workspaces/" + sid + "/base-layer/live-map")
	if err != nil {
		t.Fatal(err)
	}
	defer liveResp.Body.Close()
	if liveResp.StatusCode != http.StatusOK {
		t.Fatalf("GET live-map status=%d, want 200", liveResp.StatusCode)
	}
	var livePayload struct {
		Data struct {
			LiveMap struct {
				WorkspaceID string  `json:"workspace_id"`
				BaseLayerID string  `json:"base_layer_id"`
				Opacity     float64 `json:"opacity"`
				Visible     bool    `json:"visible"`
				Display     struct {
					Mode    string `json:"mode"`
					Overlay *struct {
						SourceType string   `json:"source_type"`
						Tiles      []string `json:"tiles"`
					} `json:"overlay"`
				} `json:"display"`
				Endpoints struct {
					JSONURL string `json:"json_url"`
					ViewURL string `json:"view_url"`
				} `json:"endpoints"`
			} `json:"live_map"`
		} `json:"data"`
	}
	if err := json.NewDecoder(liveResp.Body).Decode(&livePayload); err != nil {
		t.Fatal(err)
	}
	lm := livePayload.Data.LiveMap
	if lm.WorkspaceID != sid || lm.BaseLayerID != "mappls_ujjain_cctv" {
		t.Fatalf("unexpected live_map workspace/base_layer: %+v", lm)
	}
	if lm.Opacity != 0.8 || !lm.Visible || lm.Display.Mode != "mappls_composite" {
		t.Fatalf("unexpected live_map display state: %+v", lm)
	}
	if lm.Display.Overlay == nil || lm.Display.Overlay.SourceType != "wms" {
		t.Fatalf("expected wms overlay in live_map: %+v", lm.Display.Overlay)
	}

	// 3. Fetch HTML live-map view
	viewResp, err := server.Client().Get(server.URL + "/api/workspaces/" + sid + "/base-layer/live-map/view")
	if err != nil {
		t.Fatal(err)
	}
	defer viewResp.Body.Close()
	if viewResp.StatusCode != http.StatusOK {
		t.Fatalf("GET live-map/view status=%d, want 200", viewResp.StatusCode)
	}
	if ct := viewResp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("expected text/html content-type, got %q", ct)
	}
	htmlBytes, err := io.ReadAll(viewResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(htmlBytes), "Mappls + Ujjain CCTV") || !strings.Contains(string(htmlBytes), "window.mappls.Map") {
		t.Fatalf("expected live Mappls HTML to contain selected base layer name and mappls.Map init")
	}

	// 4. Direct base-layer live-map endpoint
	directResp, err := server.Client().Get(server.URL + "/api/base-layers/uscl_kumbh_mela/live-map")
	if err != nil {
		t.Fatal(err)
	}
	directResp.Body.Close()
	if directResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/base-layers/uscl_kumbh_mela/live-map status=%d, want 200", directResp.StatusCode)
	}
}
