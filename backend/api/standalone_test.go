package api_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
