package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/storage"
)

type temporaryWorkspaceState struct {
	mu         sync.RWMutex
	gis        *repository.MemoryGISRepository
	processing *repository.MemoryProcessingRepository
	registry   *repository.MemoryWorkspaceRegistryRepository
	basemaps   *repository.MemoryBaseLayerRepository
}

var errWorkspaceInUse = errors.New("workspace source data is referenced by another workspace")

func lifecyclePath(r *http.Request) string {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if strings.HasPrefix(path, "/api/v1/") {
		return strings.TrimPrefix(path, "/api/v1")
	}
	return strings.TrimPrefix(path, "/api")
}

func workspaceEndRequest(r *http.Request) (bool, string) {
	path := lifecyclePath(r)
	sid := GetSessionID(r)
	if r.Method == http.MethodDelete && path == "/workspace" {
		return true, sid
	}
	if path == "/workspace/session/end" || path == "/sessions/current/end" {
		return true, sid
	}
	if r.Method == http.MethodPost && strings.HasPrefix(path, "/sessions/") && strings.HasSuffix(path, "/end") {
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/sessions/"), "/end")
		if !strings.Contains(id, "/") {
			return true, id
		}
	}
	if r.Method == http.MethodDelete && strings.HasPrefix(path, "/sessions/") {
		id := strings.TrimPrefix(path, "/sessions/")
		if id == "current" {
			return true, sid
		}
		if !strings.Contains(id, "/") {
			return true, id
		}
	}
	return false, ""
}

func (rt *Router) guardTemporaryWorkspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ending, sid := workspaceEndRequest(r)
		if ending {
			if strings.HasSuffix(lifecyclePath(r), "/end") && r.Method != http.MethodPost {
				w.Header().Set("Allow", http.MethodPost)
				models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use POST to end a workspace", nil, nil)
				return
			}
			rt.temporary.mu.Lock()
			defer rt.temporary.mu.Unlock()
			if !validStandaloneSessionID(sid) {
				models.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "Invalid temporary workspace reference", nil, nil)
				return
			}
			if err := rt.clearTemporaryWorkspace(sid); err != nil {
				status, code, message := http.StatusInternalServerError, "CLEANUP_FAILED", "Workspace files could not be cleared; retry after processing completes"
				if errors.Is(err, repository.ErrSessionNotFound) {
					status, code, message = http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired"
				}
				if errors.Is(err, services.ErrWorkspaceBusy) {
					status, code, message = http.StatusConflict, "WORKSPACE_BUSY", "Wait for processing to finish or cancel active jobs before clearing the workspace"
				}
				if errors.Is(err, errWorkspaceInUse) {
					status, code, message = http.StatusConflict, "WORKSPACE_IN_USE", "Another workspace uses these source files; remove its dependent layers before clearing"
				}
				models.WriteError(w, status, code, message, nil, nil)
				return
			}
			models.WriteJSON(w, http.StatusOK, map[string]bool{"cleared": true, "ended": true})
			return
		}
		path := lifecyclePath(r)
		datasetID, datasetRoute := strings.CutPrefix(path, "/datasets/")
		overlayWrite := strings.HasPrefix(path, "/overlays/") && (r.Method == http.MethodPost || r.Method == http.MethodDelete)
		layerID, layerRoute := strings.CutPrefix(path, "/layers/")
		layerDelete := r.Method == http.MethodDelete && layerRoute && layerID != "" && !strings.Contains(layerID, "/")
		datasetDelete := r.Method == http.MethodDelete && datasetRoute && datasetID != "" && !strings.Contains(datasetID, "/")
		if overlayWrite || layerDelete || datasetDelete {
			rt.temporary.mu.Lock()
			defer rt.temporary.mu.Unlock()
		} else {
			rt.temporary.mu.RLock()
			defer rt.temporary.mu.RUnlock()
		}
		// A stale workspace reference cannot recreate service state after cleanup.
		if sid := GetSessionID(r); sid != "" {
			if _, err := rt.repo.WorkspaceConfiguration(sid); err != nil {
				models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(services.WithTemporaryGISWorkspace(r.Context(), GetSessionID(r))))
	})
}

func (rt *Router) hasExternalTemporaryReferences(owner, sources map[string]bool) bool {
	return rt.temporary.gis.HasExternalTemporaryReferences(owner, sources) ||
		rt.temporary.registry.HasExternalTemporaryReferences(owner, sources) ||
		rt.temporary.basemaps.HasExternalTemporaryReferences(owner, sources)
}

// deleteTemporaryDataset runs under the workspace write lock.
func (rt *Router) deleteTemporaryDataset(w http.ResponseWriter, r *http.Request, datasetID string) {
	sid := GetSessionID(r)
	var dataset *models.Dataset
	var err error
	if sid == "" {
		dataset, sid, err = rt.repo.FindDataset(datasetID)
	} else {
		dataset, err = rt.repo.GetDataset(sid, datasetID)
	}
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "DATASET_NOT_FOUND", "Dataset not found", nil, nil)
		return
	}
	scope, err := rt.repo.TemporaryWorkspaceScope(sid)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
		return
	}
	if rt.hasExternalTemporaryReferences(scope, map[string]bool{datasetID: true}) {
		models.WriteError(w, http.StatusConflict, "DATASET_IN_USE", "Another workspace uses these source files", nil, nil)
		return
	}
	layers := rt.temporary.gis.TemporaryDatasetLayerIDs(datasetID)
	err = rt.procH.GetService().WithIdleDataset(datasetID, layers, func() error {
		if dataset.IsOverlaySource() {
			if err := rt.overlayDatasets.DeleteDataset(sid, datasetID); err != nil {
				return err
			}
			rt.forgetOverlayDataset(sid, datasetID)
			models.WriteJSON(w, http.StatusOK, map[string]any{"id": datasetID, "deleted": true})
			return nil
		}
		rt.datasetsH.Delete(w, r, datasetID)
		return nil
	})
	if errors.Is(err, services.ErrWorkspaceBusy) {
		models.WriteError(w, http.StatusConflict, "WORKSPACE_BUSY", "Wait for processing to finish or cancel active jobs before deleting source files", nil, nil)
	} else if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "CLEANUP_FAILED", "Could not check whether source files are in use", nil, nil)
	}
}

// clearTemporaryWorkspace requires temporary.mu's write lock.
func (rt *Router) clearTemporaryWorkspace(sid string) error {
	var ownedLayers map[string]bool
	loadScope := func() (map[string]bool, map[string]bool, error) {
		scope, err := rt.repo.TemporaryWorkspaceScope(sid)
		if err != nil {
			return nil, nil, err
		}
		if rt.hasExternalTemporaryReferences(scope, scope) {
			return nil, nil, errWorkspaceInUse
		}
		var dependencies map[string]bool
		ownedLayers, dependencies = rt.temporary.gis.TemporaryWorkspaceLayerIDs(scope)
		return scope, dependencies, nil
	}
	return rt.procH.GetService().WithIdleWorkspace(loadScope, func(scope map[string]bool, jobs []*models.ProcessingJob) error {
		jobIDs := make(map[string]bool)
		for _, job := range jobs {
			jobIDs[job.JobID] = true
			path, err := rt.storage.SafePath(filepath.Join(rt.storage.ProcessedDir, "jobs"), job.JobID)
			if err != nil {
				return err
			}
			if err := storage.SafeRemoveAll(path); err != nil {
				return err
			}
		}
		if err := storage.SafeRemoveAll(rt.storage.GetSessionDir(sid)); err != nil {
			return err
		}
		rt.temporary.gis.ForgetTemporaryWorkspace(scope, ownedLayers)
		rt.temporary.registry.ForgetTemporaryWorkspace(scope)
		rt.temporary.basemaps.ForgetTemporaryWorkspace(scope)
		rt.temporary.processing.ForgetTemporaryWorkspace(scope, ownedLayers, jobIDs)
		rt.repo.DeleteSession(sid)
		return nil
	})
}

// CleanupExpiredWorkspaces uses the same coordinated cleanup as explicit clear.
// Busy workspaces remain intact and are reconsidered on the next cleanup pass.
func (rt *Router) CleanupExpiredWorkspaces(idleTimeout, maxLifetime time.Duration) ([]string, error) {
	rt.temporary.mu.Lock()
	defer rt.temporary.mu.Unlock()
	var removed []string
	var failures []error
	now := time.Now()
	for _, session := range rt.repo.ListSessions() {
		expired := session.LastActiveAt != nil && now.Sub(*session.LastActiveAt) > idleTimeout || session.CreatedAt != nil && now.Sub(*session.CreatedAt) > maxLifetime
		if !expired {
			continue
		}
		if err := rt.clearTemporaryWorkspace(session.ID); err != nil {
			if !errors.Is(err, services.ErrWorkspaceBusy) && !errors.Is(err, errWorkspaceInUse) {
				failures = append(failures, err)
			}
			continue
		}
		removed = append(removed, session.ID)
	}
	return removed, errors.Join(failures...)
}
