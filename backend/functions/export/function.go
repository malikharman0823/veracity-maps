package export

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
)

type Handler struct {
	exportService *services.ExportService
	repo          *repository.SessionRepository
}

func NewHandler(es *services.ExportService, repo *repository.SessionRepository) *Handler {
	return &Handler{
		exportService: es,
		repo:          repo,
	}
}

func (h *Handler) GetService() *services.ExportService {
	return h.exportService
}

func exportContentType(filename string) string {
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".mbtiles"):
		return "application/octet-stream"
	case strings.HasSuffix(lower, ".tif"), strings.HasSuffix(lower, ".tiff"):
		return "image/tiff"
	default:
		return "application/zip"
	}
}

func (h *Handler) Export(w http.ResponseWriter, r *http.Request, datasetID string) {
	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session is missing or expired", nil, nil)
		return
	}

	format := "custom_local_tiles"
	var req ExportRequest
	isSelective := false

	switch r.Method {
	case http.MethodPost:
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&req)
		}
		if strings.TrimSpace(req.Format) != "" {
			format = strings.ToLower(strings.TrimSpace(req.Format))
		}
		isSelective = true
	case http.MethodGet:
		if qFormat := strings.TrimSpace(r.URL.Query().Get("format")); qFormat != "" {
			format = strings.ToLower(qFormat)
		}
	default:
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET or POST method is supported", nil, nil)
		return
	}

	if format != "custom_local_tiles" {
		models.WriteError(w, http.StatusBadRequest, "INVALID_EXPORT_FORMAT", fmt.Sprintf("Unsupported export format %q; only custom_local_tiles is supported", format), nil, nil)
		return
	}

	var filePath, filename string
	var err error

	if isSelective {
		var selOpts *services.SelectiveExportOptions
		if req.Options != nil {
			selOpts = &services.SelectiveExportOptions{
				IncludeBuildingConfig:   req.Options.IncludeBuildingConfig,
				IncludeControlPoints:    req.Options.IncludeControlPoints,
				IncludeIcons:            req.Options.IncludeIcons,
				IncludeLayerStyles:      req.Options.IncludeLayerStyles,
				IncludeOriginalRasters:  req.Options.IncludeOriginalRaster,
				IncludeProcessedRasters: req.Options.IncludeProcessedRaster,
				IncludeBaseMapSettings:  req.Options.IncludeBaseMapSettings,
				IncludeProjectMetadata:  req.Options.IncludeProjectMetadata,
				ZoomConfig:              req.Options.ZoomConfig,
				TileSize:                req.Options.TileSize,
				RasterFormat:            req.Options.RasterFormat,
				ImageQuality:            req.Options.ImageQuality,
				BaseLayerSources:        req.Options.BaseLayerSources,
			}
		} else if req.ZoomConfig != nil {
			selOpts = services.DefaultSelectiveExportOptions()
			selOpts.ZoomConfig = req.ZoomConfig
		}
		if selOpts != nil && selOpts.ZoomConfig == nil && req.ZoomConfig != nil {
			selOpts.ZoomConfig = req.ZoomConfig
		}
		filePath, filename, err = h.exportService.GenerateSelectiveExport(sessionID, datasetID, services.SelectiveExportParams{
			Format:      format,
			ProjectName: req.ProjectName,
			WorkspaceID: req.WorkspaceID,
			BuildingIDs: req.BuildingIDs,
			FloorIDs:    req.FloorIDs,
			LayerIDs:    req.LayerIDs,
			Options:     selOpts,
		})
	} else {
		filePath, filename, err = h.exportService.GenerateExport(sessionID, datasetID, format)
	}

	if err != nil {
		errCode := "EXPORT_FAILED"
		msg := err.Error()
		if strings.Contains(msg, ":") {
			parts := strings.SplitN(msg, ":", 2)
			errCode = strings.TrimSpace(parts[0])
			msg = strings.TrimSpace(parts[1])
		}
		models.WriteError(w, http.StatusBadRequest, errCode, msg, nil, nil)
		return
	}

	accept := r.Header.Get("Accept")
	wantsBinaryStream := r.Method == http.MethodGet ||
		accept == "application/zip" ||
		strings.Contains(accept, "octet-stream") ||
		strings.Contains(accept, "application/x-sqlite3")

	if wantsBinaryStream {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.Header().Set("Content-Type", exportContentType(filename))
		http.ServeFile(w, r, filePath)
		return
	}

	downloadURL := fmt.Sprintf("/api/exports/%s/download?session_id=%s&file=%s", datasetID, sessionID, filename)
	var fileSize int64
	if fi, statErr := os.Stat(filePath); statErr == nil {
		fileSize = fi.Size()
	}
	var tileCount, minZoom, maxZoom int
	if insp, inspErr := services.InspectCustomLocalTilesZIP(filePath); inspErr == nil && insp != nil {
		tileCount = insp.TileCount
		minZoom = insp.MinZoom
		maxZoom = insp.MaxZoom
	}
	models.WriteJSON(w, http.StatusOK, ExportResponse{
		ExportID:    datasetID,
		Status:      "completed",
		Format:      "custom_local_tiles",
		Filename:    filename,
		DownloadURL: downloadURL,
		FileSize:    fileSize,
		TileCount:   tileCount,
		MinZoom:     minZoom,
		MaxZoom:     maxZoom,
	})
}

// GetProgress returns the real-time execution metrics for an active export.
func (h *Handler) GetProgress(w http.ResponseWriter, r *http.Request, datasetID string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}

	prog := h.exportService.GetProgress(datasetID)
	if prog == nil {
		// Return idle state if no active or recent export exists
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"dataset_id":  datasetID,
			"status":      "idle",
			"stage":       "Idle",
			"stage_index": 0,
			"percent":     0.0,
		})
		return
	}

	models.WriteJSON(w, http.StatusOK, prog)
}

// CancelExport aborts an in-progress export.
func (h *Handler) CancelExport(w http.ResponseWriter, r *http.Request, datasetID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}

	success := h.exportService.CancelExport(datasetID)
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"dataset_id": datasetID,
		"cancelled":  success,
	})
}

func (h *Handler) Download(w http.ResponseWriter, r *http.Request, exportID string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}

	sessionID := models.GetSessionID(r)
	if sessionID == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Session is missing or expired", nil, nil)
		return
	}

	requestedFile := filepath.Base(strings.TrimSpace(r.URL.Query().Get("file")))
	if requestedFile == "" || requestedFile == "." || requestedFile == "/" {
		requestedFile = "export.zip"
	}

	// 1. Serve the already-generated export artifact directly from <datasetDir>/exports/<requestedFile>
	var filePath string
	if sm := h.exportService.StorageManager(); sm != nil {
		candidate := filepath.Join(sm.GetDatasetDir(sessionID, exportID), "exports", requestedFile)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			filePath = candidate
		}
	}

	// 2. Fallback: generate matching format on demand (.mbtiles vs project_zip)
	if filePath == "" {
		fallbackFormat := "project_zip"
		if strings.HasSuffix(strings.ToLower(requestedFile), ".mbtiles") {
			fallbackFormat = "mbtiles"
		}
		var err error
		filePath, _, err = h.exportService.GenerateExport(sessionID, exportID, fallbackFormat)
		if err != nil {
			models.WriteError(w, http.StatusNotFound, "EXPORT_NOT_FOUND", "Export could not be generated: "+err.Error(), nil, nil)
			return
		}
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		models.WriteError(w, http.StatusNotFound, "FILE_NOT_FOUND", "Export artifact was not found", nil, nil)
		return
	}

	serveName := filepath.Base(filePath)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, serveName))
	w.Header().Set("Content-Type", exportContentType(serveName))
	http.ServeFile(w, r, filePath)
}
