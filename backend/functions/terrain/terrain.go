package terrain

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
)

// Handler exposes HTTP endpoints for Raster Terrain Analysis (DEM Inspection, AI Recommendations, Hillshade, Contours).
type Handler struct {
	svc *services.ProcessingService
}

func NewHandler(svc *services.ProcessingService) *Handler {
	return &Handler{svc: svc}
}

func writeTerrainSuccess(w http.ResponseWriter, status int, msg string, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": msg,
		"data":    data,
	})
}

func userIDFromUser(u *models.User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

// GetEngines handles GET /api/terrain/engines
func (h *Handler) GetEngines(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetTerrainEngines(r.Context())
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	writeTerrainSuccess(w, http.StatusOK, "Terrain processing engines retrieved", res)
}

// InspectDEM handles POST /api/terrain/inspect
func (h *Handler) InspectDEM(w http.ResponseWriter, r *http.Request, _ *models.User) {
	var req InspectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	res, err := h.svc.InspectTerrainDEM(r.Context(), req.RasterDatasetID)
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	writeTerrainSuccess(w, http.StatusOK, "DEM raster inspected", res)
}

// InspectLayer handles POST /api/terrain/inspect-layer (inspects PNG/JPG/JPEG/GeoTIFF Map Layers)
func (h *Handler) InspectLayer(w http.ResponseWriter, r *http.Request, user *models.User) {
	var req InspectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	res, err := h.svc.InspectTerrainLayer(r.Context(), userIDFromUser(user), req.MapID, req.LayerID, req.RasterDatasetID, req.ElevationDatasetID, req.OverlappingCount)
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	writeTerrainSuccess(w, http.StatusOK, "Map layer inspected for terrain reconstruction", res)
}

// ReconstructSurface handles POST /api/terrain/reconstruct
func (h *Handler) ReconstructSurface(w http.ResponseWriter, r *http.Request, user *models.User) {
	var req ReconstructRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	res, err := h.svc.ReconstructTerrainSurface(r.Context(), userIDFromUser(user), req.MapID, req.LayerID, req.RasterDatasetID, req.Mode, req.ElevationDatasetID, req.InputDatasetIDs, req.ReferenceMinElevation, req.ReferenceMaxElevation)
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	writeTerrainSuccess(w, http.StatusOK, "Elevation surface reconstructed", res)
}

// RecommendParams handles POST /api/terrain/recommend
func (h *Handler) RecommendParams(w http.ResponseWriter, r *http.Request, _ *models.User) {
	var req InspectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	res, err := h.svc.RecommendTerrainParameters(r.Context(), req.RasterDatasetID)
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	writeTerrainSuccess(w, http.StatusOK, "AI terrain parameter recommendations generated", res)
}

// RunHillshade handles POST /api/terrain/hillshade
func (h *Handler) RunHillshade(w http.ResponseWriter, r *http.Request, user *models.User, sessionID string) {
	var req HillshadeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	computeEdges := true
	if req.ComputeEdges != nil {
		computeEdges = *req.ComputeEdges
	}
	transparentNoData := true
	if req.TransparentNoData != nil {
		transparentNoData = *req.TransparentNoData
	}
	job, err := h.svc.SubmitRasterHillshade(r.Context(), userIDFromUser(user), sessionID, models.RasterHillshadeRequest{
		MapID:                 req.MapID,
		RasterDatasetID:       req.RasterDatasetID,
		LayerID:               req.LayerID,
		Mode:                  req.Mode,
		ElevationDatasetID:    req.ElevationDatasetID,
		InputDatasetIDs:       req.InputDatasetIDs,
		ReferenceMinElevation: req.ReferenceMinElevation,
		ReferenceMaxElevation: req.ReferenceMaxElevation,
		Engine:                req.Engine,
		Algorithm:             req.Algorithm,
		Azimuth:               req.Azimuth,
		Altitude:              req.Altitude,
		ZFactor:               req.ZFactor,
		Scale:                 req.Scale,
		Multidirectional:      req.Multidirectional,
		ComputeEdges:          &computeEdges,
		OutputResolution:      req.OutputResolution,
		Brightness:            req.Brightness,
		Contrast:              req.Contrast,
		TransparentNoData:     &transparentNoData,
		OutputName:            req.OutputName,
		StrictDEM:             true,
		Sync:                  req.Sync,
	})
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	status := http.StatusAccepted
	if job.Status == "completed" {
		status = http.StatusOK
	}
	writeTerrainSuccess(w, status, "Terrain hillshade job executed", job)
}

// RunContours handles POST /api/terrain/contours
func (h *Handler) RunContours(w http.ResponseWriter, r *http.Request, user *models.User, sessionID string) {
	var req ContoursRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	job, err := h.svc.SubmitRasterContours(r.Context(), userIDFromUser(user), sessionID, models.RasterContoursRequest{
		MapID:                 req.MapID,
		RasterDatasetID:       req.RasterDatasetID,
		LayerID:               req.LayerID,
		Mode:                  req.Mode,
		ElevationDatasetID:    req.ElevationDatasetID,
		InputDatasetIDs:       req.InputDatasetIDs,
		ReferenceMinElevation: req.ReferenceMinElevation,
		ReferenceMaxElevation: req.ReferenceMaxElevation,
		Engine:                req.Engine,
		Interval:              req.Interval,
		BaseContour:           req.BaseContour,
		MinElevation:          req.MinElevation,
		MaxElevation:          req.MaxElevation,
		IndexInterval:         req.IndexInterval,
		Smooth:                req.Smooth,
		OutputFormat:          req.OutputFormat,
		ElevationField:        req.ElevationField,
		OutputName:            req.OutputName,
		StrictDEM:             true,
		Sync:                  req.Sync,
	})
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	status := http.StatusAccepted
	if job.Status == "completed" {
		status = http.StatusOK
	}
	writeTerrainSuccess(w, status, "Terrain contours job executed", job)
}

// RunSlope handles POST /api/terrain/slope
func (h *Handler) RunSlope(w http.ResponseWriter, r *http.Request, user *models.User, sessionID string) {
	var req SlopeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	job, err := h.svc.SubmitTerrainSlope(r.Context(), userIDFromUser(user), sessionID, models.RasterSlopeRequest{
		MapID:                 req.MapID,
		RasterDatasetID:       req.RasterDatasetID,
		LayerID:               req.LayerID,
		Mode:                  req.Mode,
		ElevationDatasetID:    req.ElevationDatasetID,
		InputDatasetIDs:       req.InputDatasetIDs,
		ReferenceMinElevation: req.ReferenceMinElevation,
		ReferenceMaxElevation: req.ReferenceMaxElevation,
		Engine:                req.Engine,
		Units:                 req.Units,
		ClassificationRanges:  req.ClassificationRanges,
		ColorRamp:             req.ColorRamp,
		SimplifyTolerance:     req.SimplifyTolerance,
		OutputName:            req.OutputName,
		Sync:                  req.Sync,
	})
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	status := http.StatusAccepted
	if job.Status == "completed" {
		status = http.StatusOK
	}
	writeTerrainSuccess(w, status, "Terrain slope job executed", job)
}

// RunAspect handles POST /api/terrain/aspect
func (h *Handler) RunAspect(w http.ResponseWriter, r *http.Request, user *models.User, sessionID string) {
	var req AspectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON payload", nil, nil)
		return
	}
	if err := req.Validate(); err != nil {
		writeTerrainError(w, err)
		return
	}
	job, err := h.svc.SubmitTerrainAspect(r.Context(), userIDFromUser(user), sessionID, models.RasterAspectRequest{
		MapID:                 req.MapID,
		RasterDatasetID:       req.RasterDatasetID,
		LayerID:               req.LayerID,
		Mode:                  req.Mode,
		ElevationDatasetID:    req.ElevationDatasetID,
		InputDatasetIDs:       req.InputDatasetIDs,
		ReferenceMinElevation: req.ReferenceMinElevation,
		ReferenceMaxElevation: req.ReferenceMaxElevation,
		Engine:                req.Engine,
		SimplifyTolerance:     req.SimplifyTolerance,
		OutputName:            req.OutputName,
		Sync:                  req.Sync,
	})
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	status := http.StatusAccepted
	if job.Status == "completed" {
		status = http.StatusOK
	}
	writeTerrainSuccess(w, status, "Terrain aspect job executed", job)
}

// DownloadOutput handles GET /api/terrain/jobs/:jobId/download?format=geotiff|gpkg|geojson
func (h *Handler) DownloadOutput(w http.ResponseWriter, r *http.Request, user *models.User, jobID string) {
	job, err := h.svc.GetProcessingJob(r.Context(), jobID, userIDFromUser(user))
	if err != nil {
		writeTerrainError(w, err)
		return
	}
	if job == nil || job.OutputConfig == nil {
		models.WriteError(w, http.StatusNotFound, "OUTPUT_NOT_FOUND", "No downloadable terrain outputs for this job", nil, nil)
		return
	}

	fmtReq := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	var key, contentType, filename string
	switch fmtReq {
	case "geotiff", "tif", "tiff":
		key = "geotiff_path"
		contentType = "image/tiff"
		filename = jobID + "_hillshade.tif"
	case "gpkg", "geopackage":
		key = "gpkg_path"
		contentType = "application/geopackage+sqlite3"
		filename = jobID + "_contours.gpkg"
	case "geojson", "json":
		key = "geojson_path"
		contentType = "application/geo+json"
		filename = jobID + "_contours.geojson"
	default:
		if _, ok := job.OutputConfig["geotiff_path"]; ok {
			key = "geotiff_path"
			contentType = "image/tiff"
			filename = jobID + "_hillshade.tif"
		} else if _, ok := job.OutputConfig["gpkg_path"]; ok {
			key = "gpkg_path"
			contentType = "application/geopackage+sqlite3"
			filename = jobID + "_contours.gpkg"
		}
	}

	outPath, _ := job.OutputConfig[key].(string)
	if outPath == "" {
		models.WriteError(w, http.StatusNotFound, "OUTPUT_FORMAT_NOT_FOUND", "Requested terrain output format is not available for this job", nil, nil)
		return
	}
	cleanPath := filepath.Clean(outPath)
	if _, err := os.Stat(cleanPath); err != nil {
		models.WriteError(w, http.StatusNotFound, "OUTPUT_FILE_MISSING", "Generated output file could not be found on disk", nil, nil)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	http.ServeFile(w, r, cleanPath)
}
