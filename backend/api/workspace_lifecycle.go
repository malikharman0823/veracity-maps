package api

import (
	"encoding/json"
	"errors"
	"io"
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
		if id == "clear" {
			return false, ""
		}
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
		isSessionClearOrClose := path == "/sessions/clear" || path == "/sessions/close"
		if overlayWrite || layerDelete || datasetDelete {
			rt.temporary.mu.Lock()
			defer rt.temporary.mu.Unlock()
		} else if !isSessionClearOrClose {
			rt.temporary.mu.RLock()
			defer rt.temporary.mu.RUnlock()
		}
		// A stale workspace reference cannot recreate service state after cleanup.
		if sid := GetSessionID(r); sid != "" {
			if _, err := rt.repo.WorkspaceConfiguration(sid); err != nil {
				models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
				return
			}
			if sec := GetSessionSecret(r); sec != "" && rt.repo.HasSessionSecret(sid) && !rt.repo.ValidateSessionSecret(sid, sec) {
				models.WriteError(w, http.StatusForbidden, "INVALID_SESSION_CREDENTIAL", "Invalid session credential", nil, nil)
				return
			}
			if sess, err := rt.repo.GetSession(sid); err == nil && sess.Status == repository.SessionStatusClosing {
				switch path {
				case "/sessions/heartbeat", "/sessions/current", "/sessions/status", "/sessions/close", "/sessions/clear":
				default:
					models.WriteError(w, http.StatusConflict, "SESSION_CLOSING", "Session is closing; reattach or create a new session", nil, nil)
					return
				}
			}
		}
		next.ServeHTTP(w, r.WithContext(services.WithTemporaryGISWorkspace(r.Context(), GetSessionID(r))))
	})
}

func (rt *Router) validateSessionCredential(w http.ResponseWriter, r *http.Request, sid, bodySecret string, requireSecret bool) bool {
	if sid == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "No active session ID provided", nil, nil)
		return false
	}
	if _, err := rt.repo.GetSession(sid); err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found or expired", nil, nil)
		return false
	}
	if !rt.repo.HasSessionSecret(sid) {
		return true
	}
	sec := strings.TrimSpace(bodySecret)
	if sec == "" {
		sec = GetSessionSecret(r)
	}
	if sec == "" {
		if requireSecret {
			models.WriteError(w, http.StatusUnauthorized, "SESSION_CREDENTIAL_REQUIRED", "Session credential is required", nil, nil)
			return false
		}
		return true
	}
	if !rt.repo.ValidateSessionSecret(sid, sec) {
		models.WriteError(w, http.StatusForbidden, "INVALID_SESSION_CREDENTIAL", "Invalid session credential", nil, nil)
		return false
	}
	return true
}

func (rt *Router) sessionStatusPayload(r *http.Request, sid string) (map[string]interface{}, error) {
	activeJobs := 0
	if rt.temporary != nil && rt.temporary.processing != nil {
		if jobs, err := rt.temporary.processing.ListJobs(r.Context(), "standalone", sid, 100); err == nil {
			for _, job := range jobs {
				if job.Status == models.JobStatusQueued || job.Status == models.JobStatusValidating || job.Status == models.JobStatusRunning {
					activeJobs++
				}
			}
		}
	}
	var storageUsage int64
	if rt.storage != nil {
		storageUsage = storage.CalculateDirSize(rt.storage.GetSessionDir(sid))
	}
	return rt.repo.SessionStatusSnapshot(sid, activeJobs, storageUsage)
}

func (rt *Router) handleSessionCurrent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	if r.Method == http.MethodDelete {
		rt.handleSessionClear(w, r)
		return
	}
	sid := GetSessionID(r)
	if !rt.validateSessionCredential(w, r, sid, "", false) {
		return
	}
	ttl := rt.sessionIdleTimeout
	if ttl <= 0 {
		ttl = time.Hour
	}
	if _, err := rt.repo.TouchHeartbeat(sid, ttl); err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found", nil, nil)
		return
	}
	payload, err := rt.sessionStatusPayload(r, sid)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found", nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, payload)
}

func (rt *Router) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is allowed", nil, nil)
		return
	}
	sid := GetSessionID(r)
	if !rt.validateSessionCredential(w, r, sid, "", true) {
		return
	}
	payload, err := rt.sessionStatusPayload(r, sid)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found", nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, payload)
}

func (rt *Router) handleSessionHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}
	sid := GetSessionID(r)
	if !rt.validateSessionCredential(w, r, sid, "", true) {
		return
	}
	ttl := rt.sessionIdleTimeout
	if ttl <= 0 {
		ttl = time.Hour
	}
	if _, err := rt.repo.TouchHeartbeat(sid, ttl); err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found or expired", nil, nil)
		return
	}
	payload, err := rt.sessionStatusPayload(r, sid)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found", nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, payload)
}

func (rt *Router) handleSessionClose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}
	var body struct {
		SessionID     string `json:"session_id"`
		SessionSecret string `json:"session_secret"`
		Immediate     bool   `json:"immediate"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body)
	}
	sid := strings.TrimSpace(body.SessionID)
	if sid == "" {
		sid = GetSessionID(r)
	}
	if !rt.validateSessionCredential(w, r, sid, body.SessionSecret, true) {
		return
	}
	if _, err := rt.repo.MarkSessionClosing(sid); err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found", nil, nil)
		return
	}
	immediate := body.Immediate || strings.EqualFold(r.URL.Query().Get("immediate"), "true") || r.URL.Query().Get("immediate") == "1"
	grace := rt.sessionReattachGrace
	if immediate || grace <= 0 {
		rt.temporary.mu.Lock()
		err := rt.clearTemporaryWorkspace(sid)
		rt.temporary.mu.Unlock()
		if err != nil && !errors.Is(err, repository.ErrSessionNotFound) {
			if errors.Is(err, services.ErrWorkspaceBusy) {
				models.WriteJSON(w, http.StatusAccepted, map[string]interface{}{
					"session_id": sid,
					"status":     repository.SessionStatusClosing,
					"closed":     true,
				})
				return
			}
			models.WriteError(w, http.StatusInternalServerError, "CLEANUP_FAILED", err.Error(), nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"session_id": sid,
			"status":     repository.SessionStatusDeleted,
			"closed":     true,
			"deleted":    true,
		})
		return
	}

	time.AfterFunc(grace, func() {
		rt.temporary.mu.Lock()
		defer rt.temporary.mu.Unlock()
		sess, err := rt.repo.GetSession(sid)
		if err != nil || sess.Status != repository.SessionStatusClosing {
			return
		}
		_ = rt.clearTemporaryWorkspace(sid)
	})

	models.WriteJSON(w, http.StatusAccepted, map[string]interface{}{
		"session_id":             sid,
		"status":                 repository.SessionStatusClosing,
		"closed":                 true,
		"reattach_grace_seconds": int(grace.Seconds()),
	})
}

func (rt *Router) handleSessionClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only DELETE or POST method is allowed", nil, nil)
		return
	}
	sid := GetSessionID(r)
	if !rt.validateSessionCredential(w, r, sid, "", true) {
		return
	}
	rt.temporary.mu.Lock()
	defer rt.temporary.mu.Unlock()
	if err := rt.clearTemporaryWorkspace(sid); err != nil {
		status, code := http.StatusInternalServerError, "CLEANUP_FAILED"
		if errors.Is(err, repository.ErrSessionNotFound) {
			status, code = http.StatusNotFound, "SESSION_NOT_FOUND"
		} else if errors.Is(err, services.ErrWorkspaceBusy) {
			status, code = http.StatusConflict, "WORKSPACE_BUSY"
		} else if errors.Is(err, errWorkspaceInUse) {
			status, code = http.StatusConflict, "WORKSPACE_IN_USE"
		}
		models.WriteError(w, status, code, err.Error(), nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"session_id": sid,
		"status":     repository.SessionStatusDeleted,
		"cleared":    true,
		"deleted":    true,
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
			if fullSess, err := rt.repo.GetSession(session.ID); err == nil {
				if !fullSess.ExpiresAt.IsZero() && now.After(fullSess.ExpiresAt) {
					expired = true
				} else if fullSess.Status == repository.SessionStatusClosing && fullSess.ClosingAt != nil && now.Sub(*fullSess.ClosingAt) >= rt.sessionReattachGrace {
					expired = true
				}
			}
		}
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
