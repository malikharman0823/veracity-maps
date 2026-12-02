package api

import (
	"context"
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
	"github.com/malikharman0823/veracity-maps/storage"
)

func lifecycleRouter(t *testing.T) (*Router, *repository.SessionRepository, *storage.StorageManager) {
	t.Helper()
	sm, cleanup, err := storage.NewTemporaryStorageManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
	})
	repo := repository.NewSessionRepository()
	return NewStandaloneRouter(&config.Config{MaxUploadSizeBytes: 1 << 20, WorkspaceTTL: time.Hour}, repo, sm), repo, sm
}

func clearTemporaryRequest(rt *Router, sid string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodDelete, "/api/workspace", nil)
	req.Header.Set("X-Session-ID", sid)
	result := httptest.NewRecorder()
	rt.BuildHandler().ServeHTTP(result, req)
	return result
}

func TestWorkspaceClearRemovesGISFeaturesAndCompletedJobsOnlyForTarget(t *testing.T) {
	rt, repo, sm := lifecycleRouter(t)
	a, b := repo.CreateSession().ID, repo.CreateSession().ID
	ctx := context.Background()
	gs := rt.gisH.GetService()
	lyr, err := gs.CreateLayer(ctx, "", models.CreateLayerRequest{MapID: a, LayerName: "A", LayerType: "vector"})
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.registry.CreateWorkspaceDataset(ctx, &models.WorkspaceDataset{ID: "wd_a", WorkspaceID: a, SourceDatasetID: "ds_a"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.registry.CreateWorkspaceLayer(ctx, &models.WorkspaceLayer{ID: "wl_a", WorkspaceID: a, WorkspaceDatasetID: "wd_a", GISLayerID: lyr.LayerID}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.registry.UpsertWorkspaceRaster(ctx, &models.WorkspaceRaster{ID: "raster_a", WorkspaceID: a, WorkspaceLayerID: "wl_a"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.basemaps.UpsertWorkspaceBaseLayer(ctx, &models.WorkspaceBaseLayer{WorkspaceID: a, BaseLayerType: "world_map"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.basemaps.UpsertMapViewPreferences(ctx, &models.MapViewPreferences{WorkspaceID: a, ViewType: "satellite"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.basemaps.UpsertWorkspaceBaseLayer(ctx, &models.WorkspaceBaseLayer{WorkspaceID: b, BaseLayerType: "world_map"}); err != nil {
		t.Fatal(err)
	}
	other, err := gs.CreateLayer(ctx, "", models.CreateLayerRequest{MapID: b, LayerName: "B", LayerType: "vector"})
	if err != nil {
		t.Fatal(err)
	}
	feature, err := gs.GetGISRepo().CreateFeature(ctx, "", models.CreateFeatureRequest{LayerID: lyr.LayerID, Geometry: models.GeoJSONGeometry{Type: "Point", Coordinates: []byte(`[77,28]`)}}, "POINT (77 28)", 4326, nil)
	if err != nil {
		t.Fatal(err)
	}
	ps := rt.procH.GetService()
	job, err := ps.CreateProcessingJob(ctx, "", a, "", "buffer", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.GetProcessingRepo().UpdateJobStatus(ctx, job.JobID, models.JobStatusCompleted, "Completed", 100, "", "", nil); err != nil {
		t.Fatal(err)
	}
	jobDir := filepath.Join(sm.ProcessedDir, "jobs", job.JobID)
	if err := os.MkdirAll(jobDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobDir, "result.png"), []byte("result"), 0600); err != nil {
		t.Fatal(err)
	}
	if response := clearTemporaryRequest(rt, a); response.Code != http.StatusOK {
		t.Fatalf("clear=%d %s", response.Code, response.Body.String())
	}
	if _, err := gs.GetLayer(ctx, lyr.LayerID, ""); err == nil {
		t.Error("cleared GIS layer remains")
	}
	if _, err := gs.GetGISRepo().GetFeature(ctx, feature.FeatureID); err == nil {
		t.Error("cleared vector feature remains")
	}
	if _, err := ps.GetProcessingRepo().GetJob(ctx, job.JobID); err == nil {
		t.Error("completed job remains")
	}
	if _, err := os.Stat(jobDir); !os.IsNotExist(err) {
		t.Errorf("completed output remains: %v", err)
	}
	if _, err := gs.GetLayer(ctx, other.LayerID, ""); err != nil {
		t.Errorf("other workspace layer changed: %v", err)
	}
	if _, err := repo.GetSession(b); err != nil {
		t.Errorf("other workspace changed: %v", err)
	}
	if rows, _ := rt.temporary.registry.ListWorkspaceLayers(ctx, a); len(rows) != 0 {
		t.Error("workspace registry layers remain")
	}
	if rows, _ := rt.temporary.registry.ListWorkspaceDatasets(ctx, a); len(rows) != 0 {
		t.Error("workspace registry datasets remain")
	}
	if rows, _ := rt.temporary.registry.ListWorkspaceRasters(ctx, a); len(rows) != 0 {
		t.Error("workspace registry rasters remain")
	}
	if selection, _ := rt.temporary.basemaps.GetWorkspaceBaseLayer(ctx, a); selection != nil {
		t.Error("basemap selection remains")
	}
	if preferences, _ := rt.temporary.basemaps.GetMapViewPreferences(ctx, a); preferences != nil {
		t.Error("map view preferences remain")
	}
	if selection, _ := rt.temporary.basemaps.GetWorkspaceBaseLayer(ctx, b); selection == nil {
		t.Error("other workspace basemap was cleared")
	}
}

func TestWorkspaceClearWaitsForCancelledRunnerToReturn(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	sid := repo.CreateSession().ID
	ps := rt.procH.GetService()
	job, err := ps.CreateProcessingJob(context.Background(), "", sid, "", "buffer", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	go func() {
		defer close(done)
		_, _ = ps.QueueProcessingJob(context.Background(), job, "", sid, true, func(context.Context, *models.ProcessingJob) (map[string]interface{}, error) {
			close(started)
			<-release
			return nil, nil
		})
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	if _, err := ps.CancelProcessingJob(context.Background(), job.JobID, ""); err != nil {
		t.Fatal(err)
	}
	if result := clearTemporaryRequest(rt, sid); result.Code != http.StatusConflict {
		t.Fatalf("cancelled runner is still using workspace, clear=%d", result.Code)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not finish")
	}
	if result := clearTemporaryRequest(rt, sid); result.Code != http.StatusOK {
		t.Fatalf("finished runner blocks clear=%d %s", result.Code, result.Body.String())
	}
}

func TestWorkspaceClearRefusesRunningProcessing(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	sid := repo.CreateSession().ID
	job, err := rt.procH.GetService().CreateProcessingJob(context.Background(), "", sid, "", "buffer", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	response := clearTemporaryRequest(rt, sid)
	if response.Code != http.StatusConflict {
		t.Fatalf("active job clear=%d %s", response.Code, response.Body.String())
	}
	if _, err := repo.GetSession(sid); err != nil {
		t.Fatal("busy workspace was cleared")
	}
	if _, err := rt.procH.GetService().GetProcessingRepo().GetJob(context.Background(), job.JobID); err != nil {
		t.Fatal("busy job was removed")
	}
}

func TestLegacyWorkspaceEndAliasesUseCompleteCleanup(t *testing.T) {
	for _, route := range []string{"/sessions/%s/end", "/api/workspace/session/end", "/sessions/current/end"} {
		rt, repo, sm := lifecycleRouter(t)
		sid := repo.CreateSession().ID
		path := strings.ReplaceAll(route, "%s", sid)
		if err := os.MkdirAll(sm.GetSessionDir(sid), 0755); err != nil {
			t.Fatal(err)
		}
		lyr, err := rt.gisH.GetService().CreateLayer(context.Background(), "", models.CreateLayerRequest{MapID: sid, LayerName: "End", LayerType: "vector"})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("X-Session-ID", sid)
		result := httptest.NewRecorder()
		rt.BuildHandler().ServeHTTP(result, req)
		if result.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, result.Code, result.Body.String())
		}
		if _, err := os.Stat(sm.GetSessionDir(sid)); !os.IsNotExist(err) {
			t.Errorf("%s retained source directory", path)
		}
		if _, err := rt.gisH.GetService().GetLayer(context.Background(), lyr.LayerID, ""); err == nil {
			t.Errorf("%s retained layer", path)
		}
	}
}

func TestWorkspaceEndAliasesRequirePost(t *testing.T) {
	for _, path := range []string{"/workspace/session/end", "/sessions/current/end"} {
		rt, repo, _ := lifecycleRouter(t)
		sid := repo.CreateSession().ID
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Session-ID", sid)
		result := httptest.NewRecorder()
		rt.BuildHandler().ServeHTTP(result, req)
		if result.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s GET=%d %s", path, result.Code, result.Body.String())
		}
		if _, err := repo.GetSession(sid); err != nil {
			t.Errorf("%s GET removed the workspace: %v", path, err)
		}
	}
}

func TestWorkspaceClearPreservesSourceUsedByAnotherWorkspace(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	a, b := repo.CreateSession().ID, repo.CreateSession().ID
	ctx := context.Background()
	if err := repo.InsertDataset(a, &models.Dataset{ID: "ds_shared"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.basemaps.CreateBaseLayer(ctx, &models.BaseLayer{ID: "base_shared", DatasetID: "ds_shared"}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.basemaps.UpsertWorkspaceBaseLayer(ctx, &models.WorkspaceBaseLayer{WorkspaceID: b, BaseLayerID: "base_shared", BaseLayerType: "custom"}); err != nil {
		t.Fatal(err)
	}
	if result := clearTemporaryRequest(rt, a); result.Code != http.StatusConflict {
		t.Fatalf("shared source clear=%d", result.Code)
	}
	if _, err := repo.GetDataset(a, "ds_shared"); err != nil {
		t.Fatal("source used by another workspace was removed")
	}
	if _, err := rt.temporary.basemaps.GetBaseLayer(ctx, "base_shared"); err != nil {
		t.Fatal("other workspace lost its base layer")
	}
}

func TestWorkspaceExpirationUsesCompleteCleanupAndSkipsBusyWorkspace(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	idle, busy := repo.CreateSession(), repo.CreateSession()
	old := time.Now().Add(-2 * time.Hour)
	idle.LastActiveAt, busy.LastActiveAt = old, old
	_, err := rt.procH.GetService().CreateProcessingJob(context.Background(), "", busy.ID, "", "buffer", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	lyr, err := rt.gisH.GetService().CreateLayer(context.Background(), "", models.CreateLayerRequest{MapID: idle.ID, LayerName: "Expired", LayerType: "vector"})
	if err != nil {
		t.Fatal(err)
	}
	removed, err := rt.CleanupExpiredWorkspaces(time.Hour, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != idle.ID {
		t.Fatalf("expired=%v", removed)
	}
	if _, err := rt.gisH.GetService().GetLayer(context.Background(), lyr.LayerID, ""); err == nil {
		t.Fatal("expired layer remains")
	}
	if _, err := repo.GetSession(busy.ID); err != nil {
		t.Fatal("busy workspace expired")
	}
}

func TestDatasetDeleteLifecycle(t *testing.T) {
	for _, dependency := range []string{"local layer", "foreign layer", "processing"} {
		t.Run(dependency, func(t *testing.T) {
			rt, repo, sm := lifecycleRouter(t)
			a, b := repo.CreateSession().ID, repo.CreateSession().ID
			ctx := context.Background()
			id := repository.GenerateDatasetID()
			dir := sm.GetDatasetDir(a, id)
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "source.png")
			if err := os.WriteFile(path, []byte("source"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := repo.InsertDataset(a, &models.Dataset{ID: id, StoragePath: path}); err != nil {
				t.Fatal(err)
			}
			owner := id
			if dependency == "foreign layer" {
				owner = b
			}
			layer, err := rt.gisH.GetService().CreateLayer(ctx, "", models.CreateLayerRequest{MapID: owner, DatasetID: id, LayerName: "Source", LayerType: "raster"})
			if err != nil {
				t.Fatal(err)
			}
			if dependency == "processing" {
				if _, err := rt.procH.GetService().CreateProcessingJob(ctx, "", b, "", "buffer", nil, []models.ProcessingJobInput{{LayerID: layer.LayerID}}); err != nil {
					t.Fatal(err)
				}
			}
			if dependency == "local layer" {
				if err := rt.temporary.registry.CreateWorkspaceDataset(ctx, &models.WorkspaceDataset{ID: "wd_deleted_dataset", WorkspaceID: id, SourceDatasetID: id}); err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodDelete, "/datasets/"+id, nil)
				req.Header.Set("X-Session-ID", a)
				result := httptest.NewRecorder()
				rt.BuildHandler().ServeHTTP(result, req)
				if result.Code != http.StatusConflict || !strings.Contains(result.Body.String(), "DATASET_IN_USE") {
					t.Fatalf("delete without force=%d %s", result.Code, result.Body.String())
				}
			}
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/datasets/"+id+"?force=true", nil)
			req.Header.Set("X-Session-ID", a)
			result := httptest.NewRecorder()
			rt.BuildHandler().ServeHTTP(result, req)
			if dependency != "local layer" {
				if result.Code != http.StatusConflict {
					t.Errorf("protected delete=%d %s", result.Code, result.Body.String())
				}
				if _, err := os.Stat(path); err != nil {
					t.Errorf("source missing after conflict: %v", err)
				}
				return
			}
			if result.Code != http.StatusOK {
				t.Fatalf("force delete=%d %s", result.Code, result.Body.String())
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("source remains: %v", err)
			}
			if result := clearTemporaryRequest(rt, a); result.Code != http.StatusOK {
				t.Fatalf("clear=%d %s", result.Code, result.Body.String())
			}
			if _, err := rt.gisH.GetService().GetLayer(ctx, layer.LayerID, ""); err == nil {
				t.Error("GIS layer under deleted dataset scope remains")
			}
			if rows, err := rt.temporary.registry.ListWorkspaceDatasets(ctx, id); err != nil || len(rows) != 0 {
				t.Errorf("workspace registry retains %d rows: %v", len(rows), err)
			}
		})
	}
}

func TestWorkspaceClearUsesMaplessJobSubmissionSession(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	a, b := repo.CreateSession().ID, repo.CreateSession().ID
	ctx := context.Background()
	layer, err := rt.gisH.GetService().CreateLayer(ctx, "", models.CreateLayerRequest{MapID: a, LayerName: "Foreign input", LayerType: "vector"})
	if err != nil {
		t.Fatal(err)
	}
	ps := rt.procH.GetService()
	job, err := ps.CreateProcessingJob(ctx, "", "", "", "buffer", nil, []models.ProcessingJobInput{{LayerID: layer.LayerID}})
	if err != nil {
		t.Fatal(err)
	}
	job, err = ps.QueueProcessingJob(ctx, job, "", b, true, func(context.Context, *models.ProcessingJob) (map[string]interface{}, error) { return nil, nil })
	if err != nil || job.Status != models.JobStatusCompleted {
		t.Fatalf("job=%+v err=%v", job, err)
	}
	if result := clearTemporaryRequest(rt, a); result.Code != http.StatusOK {
		t.Fatalf("clear input workspace=%d %s", result.Code, result.Body.String())
	}
	if _, err := ps.GetProcessingRepo().GetJob(ctx, job.JobID); err != nil {
		t.Error("clearing input workspace removed the submitter's job")
	}
	if result := clearTemporaryRequest(rt, b); result.Code != http.StatusOK {
		t.Fatalf("clear submission workspace=%d %s", result.Code, result.Body.String())
	}
	if _, err := ps.GetProcessingRepo().GetJob(ctx, job.JobID); err == nil {
		t.Error("mapless job survived its submission workspace")
	}
}

func TestWorkspaceClearProtectsActiveInputAfterForeignLayerDeletion(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	a, b := repo.CreateSession().ID, repo.CreateSession().ID
	ctx := context.Background()
	id := repository.GenerateDatasetID()
	if err := repo.InsertDataset(a, &models.Dataset{ID: id}); err != nil {
		t.Fatal(err)
	}
	layer, err := rt.temporary.gis.CreateLayer(ctx, models.CreateLayerRequest{MapID: b, DatasetID: id, LayerName: "Foreign raster", LayerType: "raster"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.procH.GetService().CreateProcessingJob(ctx, "", b, "", "buffer", nil, []models.ProcessingJobInput{{LayerID: layer.LayerID}}); err != nil {
		t.Fatal(err)
	}
	if err := rt.temporary.gis.DeleteLayer(ctx, layer.LayerID); err != nil {
		t.Fatal(err)
	}
	if result := clearTemporaryRequest(rt, a); result.Code != http.StatusConflict || !strings.Contains(result.Body.String(), "WORKSPACE_BUSY") {
		t.Fatalf("clear with processing dependency=%d %s", result.Code, result.Body.String())
	}
}

func TestWorkspaceClearPrunesDeletedFeatureHistory(t *testing.T) {
	rt, repo, _ := lifecycleRouter(t)
	a, b := repo.CreateSession().ID, repo.CreateSession().ID
	ctx := context.Background()
	g := rt.temporary.gis
	features := make(map[string]string)
	for _, scope := range []string{a, b, "deleted layer"} {
		owner := scope
		if scope == "deleted layer" {
			owner = a
		}
		layer, err := g.CreateLayer(ctx, models.CreateLayerRequest{MapID: owner, LayerName: scope, LayerType: "vector"})
		if err != nil {
			t.Fatal(err)
		}
		feature, err := g.CreateFeature(ctx, "", models.CreateFeatureRequest{LayerID: layer.LayerID, Geometry: models.GeoJSONGeometry{Type: "Point", Coordinates: []byte(`[77,28]`)}}, "POINT (77 28)", 4326, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.UpdateFeature(ctx, feature.FeatureID, "", nil, "", 0, nil, map[string]interface{}{"name": "edited"}); err != nil {
			t.Fatal(err)
		}
		if err := g.DeleteFeature(ctx, feature.FeatureID, ""); err != nil {
			t.Fatal(err)
		}
		if scope == "deleted layer" {
			if err := g.DeleteLayer(ctx, layer.LayerID); err != nil {
				t.Fatal(err)
			}
		}
		features[scope] = feature.FeatureID
	}
	if result := clearTemporaryRequest(rt, a); result.Code != http.StatusOK {
		t.Fatalf("clear=%d %s", result.Code, result.Body.String())
	}
	for scope, id := range features {
		history, err := g.GetFeatureHistory(ctx, id)
		if err != nil || (len(history) > 0) != (scope == b) {
			t.Errorf("scope %s retained %d history rows: %v", scope, len(history), err)
		}
	}
}
