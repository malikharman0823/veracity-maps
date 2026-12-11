package api

import (
	"encoding/hex"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/functions/baselayers"
	"github.com/malikharman0823/veracity-maps/functions/datasets"
	"github.com/malikharman0823/veracity-maps/functions/export"
	"github.com/malikharman0823/veracity-maps/functions/georeference"
	gisHandler "github.com/malikharman0823/veracity-maps/functions/gis"
	"github.com/malikharman0823/veracity-maps/functions/processing"
	"github.com/malikharman0823/veracity-maps/functions/publish"
	"github.com/malikharman0823/veracity-maps/functions/terrain"
	"github.com/malikharman0823/veracity-maps/functions/upload"
	"github.com/malikharman0823/veracity-maps/functions/workspaceregistry"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/storage"
)

// NewStandaloneRouter wires the local GIS workspace without accounts, mail or a database.
// Workspace IDs identify temporary processing state; they do not authenticate a user.
func NewStandaloneRouter(cfg *config.Config, repo *repository.SessionRepository, sm *storage.StorageManager) *Router {
	ds := services.NewDatasetService(cfg, repo, sm)
	georef := services.NewGeoreferenceService(repo, sm)
	exports := services.NewExportService(repo, sm)
	state := &temporaryWorkspaceState{gis: repository.NewMemoryGISRepository(), processing: repository.NewMemoryProcessingRepository(), registry: repository.NewMemoryWorkspaceRegistryRepository(), basemaps: repository.NewMemoryBaseLayerRepository()}
	gs := services.NewGISService(state.gis, nil, repo)
	ps := services.NewProcessingService(state.processing, gs, nil, repo, sm.ProcessedDir)
	bs := services.NewBaseLayerService(state.basemaps, repo, nil, cfg)
	ws := services.NewWorkspaceRegistryService(state.registry, gs, repo, nil)
	ws.SetProcessingRepo(ps.GetProcessingRepo())
	ds.SetGISService(gs)
	georef.SetGISRepo(gs.GetGISRepo())
	exports.SetGISService(gs)
	exports.SetBaseLayerService(bs)
	middleware := NewMiddleware(repo, nil)
	middleware.standalone = true
	pubDir := cfg.PublishedStorageDir
	if strings.TrimSpace(pubDir) == "" {
		pubDir = filepath.Join(sm.ProcessedDir, "published")
	}
	idleTimeout := cfg.SessionIdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = cfg.WorkspaceTTL
	}
	maxLifetime := cfg.SessionMaxLifetime
	if maxLifetime <= 0 {
		maxLifetime = 24 * 60 * 60 * 1e9
	}
	hbInterval := cfg.SessionHeartbeatInterval
	if hbInterval <= 0 {
		hbInterval = 30 * 1e9
	}
	reattachGrace := cfg.SessionReattachGrace
	if reattachGrace < 0 {
		reattachGrace = 15 * 1e9
	}
	rt := &Router{
		standalone: true, temporary: state, storage: sm, repo: repo, middleware: middleware,
		publishedDir:             pubDir,
		sessionIdleTimeout:       idleTimeout,
		sessionMaxLifetime:       maxLifetime,
		sessionHeartbeatInterval: hbInterval,
		sessionReattachGrace:     reattachGrace,
		overlayDatasets:          ds,
		// Multipart framing is bounded separately from the actual file limit.
		maxRequestBytes: cfg.MaxUploadSizeBytes + (1 << 20),
		uploadH:         upload.NewHandler(ds, repo, sm), datasetsH: datasets.NewHandler(ds, repo),
		georefH: georeference.NewHandler(georef, repo), exportH: export.NewHandler(exports, repo),
		gisH: gisHandler.NewHandler(gs), procH: processing.NewHandler(ps), terrainH: terrain.NewHandler(ps),
		baseLayerH: baselayers.NewHandler(bs), wsRegH: workspaceregistry.NewHandler(ws),
	}
	// Preserve the existing local tile exporter without enabling legacy account
	// publishing endpoints. Its working files stay inside this temporary run.
	localExport := services.NewPublishService(filepath.Join(sm.ProcessedDir, "tile-export"), repo, sm, exports, gs, nil)
	rt.localExportH = publish.NewHandler(localExport, cfg.AppPublicURL)
	rt.unifiedPub = services.NewUnifiedPublishService(pubDir, repo, sm, gs, bs, localExport)
	return rt
}

func validStandaloneSessionID(id string) bool {
	if len(id) != 37 || !strings.HasPrefix(id, "sess_") {
		return false
	}
	_, err := hex.DecodeString(id[5:])
	return err == nil
}

func requestUserID(r *http.Request) string {
	if user := GetUser(r); user != nil {
		return user.ID
	}
	return "standalone"
}

func (rt *Router) routeStandalone(w http.ResponseWriter, r *http.Request, path string) bool {
	if path == "/api/overlays" || strings.HasPrefix(path, "/api/overlays/") {
		rt.routeOverlays(w, r, strings.TrimPrefix(path, "/api/overlays"))
		return true
	}
	if path == "/api/workspace" && (r.Method == http.MethodGet || r.Method == http.MethodPatch) {
		rt.workspaceConfiguration(w, r)
		return true
	}
	if strings.HasPrefix(path, "/arcgis/rest/services/") && rt.baseLayerH != nil {
		if rt.routeArcGISRestService(w, r, path) {
			return true
		}
	}
	if path == "/api/export/base-layer" && rt.baseLayerH != nil {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, rt.maxRequestBytes)
		}
		rt.baseLayerH.ExportBaseLayer(w, r, requestUserID(r))
		return true
	}
	if path == "/api/export/base-layer/progress" && rt.baseLayerH != nil {
		rt.baseLayerH.ExportBaseLayerProgress(w, r)
		return true
	}
	if (path == "/api/export" || path == "/api/export/custom-local-tiles" || path == "/export/custom-local-tiles") && rt.localExportH != nil {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, rt.maxRequestBytes)
		}
		rt.localExportH.ExportCustomLocalTiles(w, r, nil, GetSessionID(r))
		return true
	}
	if path == "/api/maps/open" {
		rt.handleStandaloneMTMapOpen(w, r)
		return true
	}
	if path == "/api/publish" || strings.HasPrefix(path, "/api/publish/") {
		rt.handleStandalonePublish(w, r, path)
		return true
	}
	if strings.HasPrefix(path, "/api/shared/maps/") {
		rt.handleUnifiedSharedMap(w, r, path)
		return true
	}
	if strings.HasPrefix(path, "/shared/") {
		rt.handleStandaloneShared(w, r, path)
		return true
	}
	if rt.handleSessionMapPublish(w, r, path) {
		return true
	}
	clean := strings.TrimPrefix(path, "/api")
	if strings.HasPrefix(clean, "/sessions/") {
		id := strings.Split(strings.TrimPrefix(clean, "/sessions/"), "/")[0]
		switch id {
		case "current", "status", "heartbeat", "close", "clear":
		default:
			if !validStandaloneSessionID(id) {
				models.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "Invalid temporary workspace reference", nil, nil)
				return true
			}
		}
		if strings.HasSuffix(clean, "/map-config") {
			models.WriteError(w, http.StatusGone, "FEATURE_RETIRED", "Use the validated temporary workspace configuration endpoint", nil, nil)
			return true
		}
	}
	for _, prefix := range []string{"/auth", "/profile", "/projects", "/organizations", "/invitations", "/map-invitations", "/user", "/files", "/share"} {
		if clean == prefix || strings.HasPrefix(clean, prefix+"/") {
			models.WriteError(w, http.StatusGone, "FEATURE_RETIRED", "Accounts and collaboration are no longer part of Veracity Maps", nil, nil)
			return true
		}
	}
	if strings.HasPrefix(clean, "/maps/") {
		parts := strings.Split(strings.TrimPrefix(clean, "/maps/"), "/")
		if len(parts) > 1 {
			switch parts[1] {
			case "shares", "share-links", "invitations", "lock", "recent", "saved", "revisions":
				models.WriteError(w, http.StatusGone, "FEATURE_RETIRED", "Personal libraries and collaboration have been retired", nil, nil)
				return true
			}
		}
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, rt.maxRequestBytes)
	}
	return false
}
