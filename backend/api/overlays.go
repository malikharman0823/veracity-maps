package api

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
)

type overlayFile struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
}

func (rt *Router) routeOverlays(w http.ResponseWriter, r *http.Request, path string) {
	sid := GetSessionID(r)
	if sid == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
		return
	}
	switch {
	case path == "" && r.Method == http.MethodGet:
		rt.listOverlays(w, r, sid)
		return
	case path == "/import" && r.Method == http.MethodPost:
		rt.importOverlays(w, r, sid)
		return
	}

	layerID, suffix, subpath := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	changeReference := subpath && suffix == "map" && (r.Method == http.MethodPost || r.Method == http.MethodDelete)
	deleteLayer := !subpath && r.Method == http.MethodDelete
	if layerID == "" || (!changeReference && !deleteLayer) {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Overlay endpoint not found", nil, nil)
		return
	}
	ctx := r.Context()
	layer, err := rt.temporary.gis.GetLayer(ctx, layerID)
	if err != nil || layer.MapID != sid || !layer.IsOverlayWorkspaceLayer() {
		writeOverlayNotFound(w)
		return
	}
	if changeReference {
		rt.writeOverlayMapReference(w, sid, layerID, r.Method == http.MethodDelete)
		return
	}
	err = rt.procH.GetService().WithIdleDataset(layer.DatasetID, map[string]bool{layerID: true}, func() error {
		if err := rt.temporary.gis.DeleteLayer(ctx, layerID); err != nil {
			return err
		}
		rt.temporary.registry.ForgetOverlayLayer(sid, layerID)
		return nil
	})
	if errors.Is(err, services.ErrWorkspaceBusy) {
		models.WriteError(w, http.StatusConflict, "WORKSPACE_BUSY", "Wait for processing to finish or cancel active jobs before deleting this overlay", nil, nil)
		return
	}
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "CLEANUP_FAILED", "The overlay could not be removed", nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (rt *Router) listOverlays(w http.ResponseWriter, r *http.Request, sid string) {
	layers, _ := rt.temporary.gis.GetLayers(r.Context(), sid)
	overlays := make([]*models.MapLayer, 0)
	for _, layer := range layers {
		if layer.IsOverlayWorkspaceLayer() {
			overlays = append(overlays, layer)
		}
	}
	datasets, err := rt.repo.ListDatasets(sid)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
		return
	}
	files := make([]overlayFile, 0)
	for _, ds := range datasets {
		if ds.IsOverlaySource() {
			files = append(files, overlayFile{ID: ds.ID, Filename: ds.Filename})
		}
	}
	models.WriteJSON(w, http.StatusOK, map[string]any{
		"workspace_id": sid, "layers": overlays, "files": files, "count": len(overlays),
	})
}

func (rt *Router) importOverlays(w http.ResponseWriter, r *http.Request, sid string) {
	r.Body = http.MaxBytesReader(w, r.Body, rt.maxRequestBytes)
	err := r.ParseMultipartForm(1 << 20)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeOverlayTooLarge(w)
		} else {
			models.WriteError(w, http.StatusBadRequest, "INVALID_MULTIPART", "Upload a GeoJSON, GeoPackage or KML file", nil, nil)
		}
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		models.WriteError(w, http.StatusBadRequest, "INVALID_MULTIPART", "Upload one file in the file field", nil, nil)
		return
	}
	if files[0].Size > rt.maxRequestBytes-(1<<20) {
		writeOverlayTooLarge(w)
		return
	}
	dataset, err := rt.overlayDatasets.HandleOverlayUpload(sid, files[0])
	if errors.Is(err, gis.ErrOverlayBridgeUnavailable) {
		models.WriteError(w, http.StatusServiceUnavailable, "GIS_UNAVAILABLE", "The GDAL vector bridge is unavailable", nil, nil)
		return
	}
	if errors.Is(err, services.ErrInvalidOverlayUpload) {
		models.WriteError(w, http.StatusBadRequest, "INVALID_FILE_TYPE", "Upload a valid GeoJSON, GeoPackage or KML file with the matching extension", nil, nil)
		return
	}
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "OVERLAY_IMPORT_FAILED", "The overlay source could not be saved", nil, nil)
		return
	}
	registry := rt.wsRegH.GetService()
	added, _, err := registry.AddDatasetLayers(r.Context(), "", sid, models.AddDatasetLayersRequest{DatasetID: dataset.ID})
	layers := make([]*models.MapLayer, 0, len(added))
	for _, registered := range added {
		if err != nil {
			break
		}
		var layer *models.MapLayer
		layer, err = rt.temporary.gis.GetLayer(r.Context(), registered.GISLayerID)
		if err == nil {
			layers = append(layers, layer)
		}
	}
	if err != nil || len(layers) == 0 {
		rt.forgetOverlayDataset(sid, dataset.ID)
		if cleanupErr := rt.overlayDatasets.DeleteDataset(sid, dataset.ID); cleanupErr != nil {
			log.Printf("overlay import rollback failed for %s", dataset.ID)
			models.WriteError(w, http.StatusInternalServerError, "CLEANUP_FAILED", "The failed overlay source could not be cleared", nil, nil)
			return
		}
		models.WriteError(w, http.StatusBadRequest, "OVERLAY_IMPORT_FAILED", "No overlay layers could be imported from this file", nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusCreated, map[string]any{
		"dataset_id": dataset.ID, "filename": dataset.Filename, "layers": layers,
	})
}

func (rt *Router) forgetOverlayDataset(sid, datasetID string) {
	ids := rt.temporary.gis.TemporaryDatasetLayerIDs(datasetID)
	rt.temporary.gis.ForgetTemporaryWorkspace(map[string]bool{datasetID: true}, ids)
	rt.temporary.registry.ForgetOverlayDataset(sid, datasetID)
}

func (rt *Router) detachOverlayFromMain(w http.ResponseWriter, r *http.Request, layerID string) bool {
	layer, err := rt.temporary.gis.GetLayer(r.Context(), layerID)
	if err != nil || !layer.IsOverlayWorkspaceLayer() {
		return false
	}
	rt.writeOverlayMapReference(w, GetSessionID(r), layerID, true)
	return true
}

func (rt *Router) writeOverlayMapReference(w http.ResponseWriter, sid, layerID string, workspaceOnly bool) {
	layer, err := rt.temporary.gis.SetOverlayWorkspaceOnly(sid, layerID, workspaceOnly)
	if err != nil {
		writeOverlayNotFound(w)
		return
	}
	models.WriteJSON(w, http.StatusOK, layer)
}

func writeOverlayNotFound(w http.ResponseWriter) {
	models.WriteError(w, http.StatusNotFound, "OVERLAY_NOT_FOUND", "Overlay layer not found", nil, nil)
}

func writeOverlayTooLarge(w http.ResponseWriter) {
	models.WriteError(w, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "Overlay file exceeds the upload size limit", nil, nil)
}
