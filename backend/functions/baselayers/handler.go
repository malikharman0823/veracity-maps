package baselayers

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/services/georeference"
	"github.com/malikharman0823/veracity-maps/services/jobs"
	"github.com/malikharman0823/veracity-maps/services/raster"
	"github.com/malikharman0823/veracity-maps/services/tileauth"
	"github.com/malikharman0823/veracity-maps/services/tilegeneration"
)

const (
	maxUploadBytes = 100 * 1024 * 1024 // 100 MB
	maxJSONBytes   = 1024 * 1024       // 1 MB
)

var safeIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// 1x1 transparent PNG used when a raster tile inside the preview bounds was omitted as empty/transparent.
var transparent1x1PNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

// Handler serves all /api/base-layer/* endpoints.
type Handler struct {
	manager    *jobs.Manager
	httpClient *http.Client
}

// NewHandler creates a new Base Layer Importer HTTP handler.
func NewHandler(mgr *jobs.Manager) *Handler {
	return &Handler{
		manager:    mgr,
		httpClient: services.NewSafeTileHTTPClient(),
	}
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request body", err.Error(), nil)
		return false
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Request must contain a single JSON object", nil, nil)
		return false
	}
	return true
}

// AnalyzeURL handles POST /api/base-layer/analyze-url.
func (h *Handler) AnalyzeURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is supported", nil, nil)
		return
	}

	var req struct {
		URLTemplate string `json:"url_template"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	res, err := tileauth.AnalyzeTileURL(ctx, req.URLTemplate, h.httpClient)
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_URL", err.Error(), nil, "url_template")
		return
	}

	models.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"analysis": map[string]any{
			"normalized_url":     res.NormalizedURL,
			"provider":           res.Provider,
			"tile_scheme":        res.TileScheme,
			"image_format":       res.ImageFormat,
			"placeholders":       res.Placeholders,
			"auth_required":      res.AuthRequired,
			"auth_type":          res.AuthType,
			"required_variables": res.RequiredVariables,
			"credential_target":  res.CredentialTarget,
			"param_name":         res.ParamName,
			"probe_status":       res.ProbeStatus,
			"probe_error":        res.ProbeError,
			"notes":              res.Notes,
		},
	})
}

// TestURL handles POST /api/base-layer/test-url.
func (h *Handler) TestURL(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is supported", nil, nil)
		return
	}

	var req struct {
		URLTemplate string                      `json:"url_template"`
		Credentials *tileauth.CredentialsConfig `json:"credentials,omitempty"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	analysis, err := tileauth.AnalyzeTileURL(ctx, req.URLTemplate, nil)
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_URL", err.Error(), nil, "url_template")
		return
	}

	var applied *tileauth.AppliedAuth
	if req.Credentials != nil {
		applied, err = tileauth.ResolveAuth(ctx, req.Credentials, analysis, h.httpClient)
		if err != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_CREDENTIALS", err.Error(), nil, "credentials")
			return
		}
	}

	testRes, testErr := tileauth.TestTileAccess(ctx, h.httpClient, analysis.NormalizedURL, applied)
	if testErr != nil {
		status := http.StatusBadGateway
		if testRes != nil && (testRes.FailureCategory == "unauthorized" || testRes.FailureCategory == "forbidden") {
			status = http.StatusUnauthorized
		}
		models.WriteJSON(w, status, map[string]any{
			"success": false,
			"result":  testRes,
			"error": map[string]any{
				"code":    "CONNECTION_TEST_FAILED",
				"message": applied.Redact(testErr.Error()),
			},
		})
		return
	}

	models.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"result":  testRes,
	})
}

// Upload handles POST /api/base-layer/upload.
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is supported", nil, nil)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		models.WriteError(w, http.StatusBadRequest, "UPLOAD_TOO_LARGE", "Uploaded file exceeds 100 MB limit or invalid multipart form", err.Error(), nil)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "MISSING_FILE", "Multipart field 'file' is required", err.Error(), "file")
		return
	}
	defer file.Close()

	page := 1
	if pStr := strings.TrimSpace(r.FormValue("page")); pStr != "" {
		if p, convErr := strconv.Atoi(pStr); convErr == nil && p > 0 {
			page = p
		}
	}

	fileID := jobs.NewID()
	workDir, err := h.manager.CreateFileDir(fileID)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed to create upload workspace", nil, nil)
		return
	}

	safeName := filepath.Base(header.Filename)
	if safeName == "" || safeName == "." || safeName == ".." {
		safeName = "upload"
	}
	srcPath := filepath.Join(workDir, "source_"+safeName)
	out, err := os.OpenFile(srcPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed to store uploaded file", nil, nil)
		return
	}
	written, copyErr := io.Copy(out, file)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.RemoveAll(workDir)
		models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed to write uploaded file", nil, nil)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	info, renderPath, err := raster.InspectFile(ctx, srcPath, page, workDir)
	if err != nil {
		_ = os.RemoveAll(workDir)
		models.WriteError(w, http.StatusBadRequest, "INVALID_RASTER", err.Error(), nil, "file")
		return
	}

	rec := &jobs.FileRecord{
		ID:           fileID,
		OriginalName: safeName,
		FileSize:     written,
		SourcePath:   srcPath,
		WorkDir:      workDir,
		RenderPath:   renderPath,
		Info:         info,
		CreatedAt:    time.Now().UTC(),
	}

	// If already georeferenced, generate WGS84 PNG overlay for MapLibre display.
	if info.IsGeoreferenced {
		preview4326 := filepath.Join(workDir, "existing_preview_4326.png")
		if pErr := georeference.GeneratePreviewPNG(ctx, renderPath, preview4326); pErr == nil {
			rec.Preview4326Path = preview4326
		}
	}

	h.manager.PutFile(rec)

	models.WriteJSON(w, http.StatusOK, map[string]any{
		"success":     true,
		"file":        rec,
		"preview_url": "/api/base-layer/file/" + fileID + "/preview",
	})
}

// FileRoutes handles GET /api/base-layer/file/{id}/info, /preview, and POST /select-page.
func (h *Handler) FileRoutes(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/base-layer/file/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) != 2 || !safeIDRe.MatchString(parts[0]) {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Invalid file route", nil, nil)
		return
	}
	fileID, action := parts[0], parts[1]

	rec, ok := h.manager.GetFile(fileID)
	if !ok {
		models.WriteError(w, http.StatusNotFound, "FILE_NOT_FOUND", "Uploaded file not found or expired", nil, nil)
		return
	}

	switch action {
	case "info":
		if r.Method != http.MethodGet {
			models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is supported", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]any{
			"success":     true,
			"file":        rec,
			"preview_url": "/api/base-layer/file/" + fileID + "/preview",
		})

	case "preview":
		if r.Method != http.MethodGet {
			models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is supported", nil, nil)
			return
		}
		target := rec.RenderPath
		if r.URL.Query().Get("georef") == "1" && rec.Preview4326Path != "" {
			target = rec.Preview4326Path
		}
		if target == "" {
			models.WriteError(w, http.StatusNotFound, "PREVIEW_NOT_FOUND", "Preview image unavailable", nil, nil)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, target)

	case "page":
		if r.Method != http.MethodPost {
			models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is supported", nil, nil)
			return
		}
		var req struct {
			Page int `json:"page"`
		}
		if !decodeJSONBody(w, r, &req) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		info, renderPath, err := raster.InspectFile(ctx, rec.SourcePath, req.Page, rec.WorkDir)
		if err != nil {
			models.WriteError(w, http.StatusBadRequest, "PAGE_RENDER_FAILED", err.Error(), nil, "page")
			return
		}
		rec.Info = info
		rec.RenderPath = renderPath
		rec.GeorefTIFFPath = ""
		rec.Preview4326Path = ""
		models.WriteJSON(w, http.StatusOK, map[string]any{
			"success":     true,
			"file":        rec,
			"preview_url": "/api/base-layer/file/" + fileID + "/preview?t=" + strconv.FormatInt(time.Now().UnixNano(), 10),
		})

	default:
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Unknown file action", nil, nil)
	}
}

// Georeference handles POST /api/base-layer/georeference.
func (h *Handler) Georeference(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is supported", nil, nil)
		return
	}

	var req struct {
		FileID    string             `json:"file_id"`
		GCPs      []georeference.GCP `json:"gcps"`
		Method    string             `json:"method"`
		TargetCRS string             `json:"target_crs"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}

	rec, ok := h.manager.GetFile(req.FileID)
	if !ok {
		models.WriteError(w, http.StatusNotFound, "FILE_NOT_FOUND", "Uploaded file not found", nil, "file_id")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	res, err := georeference.ApplyGCPs(ctx, georeference.Request{
		SourceRasterPath: rec.RenderPath,
		WorkDir:          rec.WorkDir,
		GCPs:             req.GCPs,
		Method:           req.Method,
		TargetCRS:        req.TargetCRS,
	})
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "GEOREFERENCE_FAILED", err.Error(), nil, nil)
		return
	}

	rec.GeorefTIFFPath = res.GeoTIFFPath
	rec.Preview4326Path = res.PreviewPNGPath
	rec.Info.Bounds = res.Bounds
	rec.Info.CRS = res.CRS
	rec.Info.IsGeoreferenced = true

	models.WriteJSON(w, http.StatusOK, map[string]any{
		"success":     true,
		"result":      res,
		"preview_url": "/api/base-layer/file/" + rec.ID + "/preview?georef=1&t=" + strconv.FormatInt(time.Now().UnixNano(), 10),
	})
}

// StartExport handles POST /api/base-layer/export for both URL and Raster imports.
func (h *Handler) StartExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST is supported", nil, nil)
		return
	}

	var req struct {
		InputType   string                      `json:"input_type"` // "url" or "raster"
		Name        string                      `json:"name"`
		ID          string                      `json:"id"`
		Attribution string                      `json:"attribution,omitempty"`
		MinZoom     int                         `json:"min_zoom"`
		MaxZoom     int                         `json:"max_zoom"`
		Bounds      []float64                   `json:"bounds"`
		Workers     int                         `json:"workers,omitempty"`
		URLTemplate string                      `json:"url_template,omitempty"`
		SourceType  string                      `json:"source_type,omitempty"`
		Credentials *tileauth.CredentialsConfig `json:"credentials,omitempty"`
		FileID      string                      `json:"file_id,omitempty"`
	}
	if !decodeJSONBody(w, r, &req) {
		return
	}

	if strings.TrimSpace(req.Name) == "" {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Base layer name is required", nil, "name")
		return
	}
	if !safeIDRe.MatchString(strings.TrimSpace(req.ID)) {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "Base layer ID must be 1-64 alphanumeric, underscore, or hyphen characters", nil, "id")
		return
	}

	inputType := strings.ToLower(strings.TrimSpace(req.InputType))
	if inputType != "url" && inputType != "raster" {
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", "input_type must be 'url' or 'raster'", nil, "input_type")
		return
	}

	jobID := jobs.NewID()
	jobDir, err := h.manager.CreateJobDir(jobID)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed to create export workspace", nil, nil)
		return
	}
	archivePath := filepath.Join(jobDir, req.ID+".zip")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	job := &jobs.JobRecord{
		ID:          jobID,
		InputType:   inputType,
		LayerName:   req.Name,
		LayerID:     req.ID,
		Status:      jobs.StatusRunning,
		Stage:       "initializing",
		Bounds:      req.Bounds,
		CRS:         "EPSG:3857",
		MinZoom:     req.MinZoom,
		MaxZoom:     req.MaxZoom,
		WorkDir:     jobDir,
		ArchivePath: archivePath,
		Cancel:      cancel,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}

	if inputType == "url" {
		srcType := strings.ToLower(strings.TrimSpace(req.SourceType))
		if srcType == "" {
			srcType = "xyz"
		}
		exportReq := services.TileURLExportRequest{
			SourceType:  srcType,
			Name:        req.Name,
			ID:          req.ID,
			URLTemplate: req.URLTemplate,
			Attribution: req.Attribution,
			Bounds:      req.Bounds,
			MinZoom:     &req.MinZoom,
			MaxZoom:     &req.MaxZoom,
			TileSize:    256,
			Workers:     req.Workers,
		}
		if err := services.ValidateTileURLExportRequest(exportReq); err != nil {
			cancel()
			_ = os.RemoveAll(jobDir)
			models.WriteError(w, http.StatusBadRequest, "INVALID_EXPORT_REQUEST", err.Error(), nil, nil)
			return
		}

		var applied *tileauth.AppliedAuth
		if req.Credentials != nil {
			analysis, _ := tileauth.AnalyzeTileURL(ctx, req.URLTemplate, nil)
			applied, err = tileauth.ResolveAuth(ctx, req.Credentials, analysis, h.httpClient)
			if err != nil {
				cancel()
				_ = os.RemoveAll(jobDir)
				models.WriteError(w, http.StatusBadRequest, "INVALID_CREDENTIALS", err.Error(), nil, "credentials")
				return
			}
		}

		h.manager.PutJob(job)
		go func() {
			defer cancel()
			h.manager.UpdateJob(jobID, func(j *jobs.JobRecord) { j.Stage = "downloading_tiles" })
			written, dlErr := services.ExportTilesToXtraMapCache(ctx, exportReq, archivePath, services.TileExportOptions{
				Client:     h.httpClient,
				Auth:       applied,
				MaxRetries: 2,
				OnProgress: func(done, total int) {
					pct := 0
					if total > 0 {
						pct = (done * 100) / total
					}
					h.manager.UpdateJob(jobID, func(j *jobs.JobRecord) {
						j.Done = done
						j.Total = total
						j.Percent = pct
					})
				},
			})
			h.finishJob(jobID, written, dlErr, applied)
		}()
	} else {
		rec, ok := h.manager.GetFile(req.FileID)
		if !ok {
			cancel()
			_ = os.RemoveAll(jobDir)
			models.WriteError(w, http.StatusNotFound, "FILE_NOT_FOUND", "Uploaded raster file not found", nil, "file_id")
			return
		}
		srcRaster := rec.GeorefTIFFPath
		if srcRaster == "" {
			if rec.Info == nil || !rec.Info.IsGeoreferenced {
				cancel()
				_ = os.RemoveAll(jobDir)
				models.WriteError(w, http.StatusBadRequest, "NOT_GEOREFERENCED", "Raster must be georeferenced before exporting", nil, "file_id")
				return
			}
			srcRaster = rec.RenderPath
		}
		bounds := req.Bounds
		if len(bounds) != 4 {
			bounds = rec.Info.Bounds
		}
		if len(bounds) != 4 {
			cancel()
			_ = os.RemoveAll(jobDir)
			models.WriteError(w, http.StatusBadRequest, "INVALID_BOUNDS", "Valid geographic bounds are required", nil, "bounds")
			return
		}
		job.Bounds = bounds

		exportReq := services.TileURLExportRequest{
			SourceType:  "raster",
			Name:        req.Name,
			ID:          req.ID,
			Attribution: req.Attribution,
			Bounds:      bounds,
			MinZoom:     &req.MinZoom,
			MaxZoom:     &req.MaxZoom,
			TileSize:    256,
			TileFormat:  "png",
		}

		h.manager.PutJob(job)
		go func() {
			defer cancel()
			h.manager.UpdateJob(jobID, func(j *jobs.JobRecord) { j.Stage = "generating_tiles" })
			written, genErr := tilegeneration.GenerateAndExportXtraMapCache(ctx, srcRaster, exportReq, archivePath, func(done, total int) {
				pct := 0
				if total > 0 {
					pct = (done * 100) / total
				}
				h.manager.UpdateJob(jobID, func(j *jobs.JobRecord) {
					j.Done = done
					j.Total = total
					j.Percent = pct
				})
			})
			h.finishJob(jobID, written, genErr, nil)
		}()
	}

	models.WriteJSON(w, http.StatusAccepted, map[string]any{
		"success": true,
		"job_id":  jobID,
		"job":     job,
	})
}

func (h *Handler) finishJob(jobID string, written int, err error, applied *tileauth.AppliedAuth) {
	if err != nil {
		msg := err.Error()
		if applied != nil {
			msg = applied.Redact(msg)
		}
		h.manager.UpdateJob(jobID, func(j *jobs.JobRecord) {
			if j.Status == jobs.StatusCancelled {
				return
			}
			j.Status = jobs.StatusFailed
			j.Stage = "failed"
			j.Error = msg
		})
		return
	}

	var fileSize int64
	if j, ok := h.manager.GetJob(jobID); ok {
		if st, stErr := os.Stat(j.ArchivePath); stErr == nil {
			fileSize = st.Size()
		}
	}

	h.manager.UpdateJob(jobID, func(j *jobs.JobRecord) {
		j.Status = jobs.StatusCompleted
		j.Stage = "completed"
		j.Done = written
		if j.Total < written {
			j.Total = written
		}
		j.Percent = 100
		j.FileSize = fileSize
	})
}

// JobRoutes handles GET /api/base-layer/job/{id}/progress and DELETE /api/base-layer/job/{id}.
func (h *Handler) JobRoutes(w http.ResponseWriter, r *http.Request) {
	trimmed := strings.TrimPrefix(r.URL.Path, "/api/base-layer/job/")
	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 0 || !safeIDRe.MatchString(parts[0]) {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Invalid job route", nil, nil)
		return
	}
	jobID := parts[0]

	if len(parts) == 1 && r.Method == http.MethodDelete {
		if !h.manager.DeleteJob(jobID) {
			models.WriteError(w, http.StatusNotFound, "JOB_NOT_FOUND", "Export job not found", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "cancelled": true})
		return
	}

	if len(parts) == 2 && parts[1] == "progress" && r.Method == http.MethodGet {
		j, ok := h.manager.GetJob(jobID)
		if !ok {
			models.WriteError(w, http.StatusNotFound, "JOB_NOT_FOUND", "Export job not found", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "job": j})
		return
	}

	models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Unknown job route", nil, nil)
}

// ExportRoutes handles GET /api/base-layer/export/{id}/download and /preview/...
func (h *Handler) ExportRoutes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET is supported", nil, nil)
		return
	}

	trimmed := strings.TrimPrefix(r.URL.Path, "/api/base-layer/export/")
	parts := strings.SplitN(strings.Trim(trimmed, "/"), "/", 3)
	if len(parts) < 2 || !safeIDRe.MatchString(parts[0]) {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Invalid export route", nil, nil)
		return
	}
	jobID, action := parts[0], parts[1]

	j, ok := h.manager.GetJob(jobID)
	if !ok || j.Status != jobs.StatusCompleted {
		models.WriteError(w, http.StatusNotFound, "EXPORT_NOT_READY", "Completed export archive not found", nil, nil)
		return
	}

	switch action {
	case "download":
		f, err := os.Open(j.ArchivePath)
		if err != nil {
			models.WriteError(w, http.StatusNotFound, "FILE_MISSING", "Export archive missing on disk", nil, nil)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			models.WriteError(w, http.StatusInternalServerError, "STAT_FAILED", "Could not read archive size", nil, nil)
			return
		}

		filename := j.LayerID + ".zip"
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
		w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
		_, _ = io.Copy(w, f)

	case "preview":
		entry := "index.html"
		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			entry = path.Clean(strings.TrimPrefix(parts[2], "/"))
		}
		if entry == "." || entry == ".." || strings.HasPrefix(entry, "../") {
			models.WriteError(w, http.StatusBadRequest, "INVALID_PATH", "Invalid preview path", nil, nil)
			return
		}

		zr, err := zip.OpenReader(j.ArchivePath)
		if err != nil {
			models.WriteError(w, http.StatusInternalServerError, "ARCHIVE_ERROR", "Could not open .xtramapcache archive", nil, nil)
			return
		}
		defer zr.Close()

		for _, zf := range zr.File {
			if zf.Name == entry {
				rc, err := zf.Open()
				if err != nil {
					models.WriteError(w, http.StatusInternalServerError, "READ_ERROR", "Could not read archive entry", nil, nil)
					return
				}
				defer rc.Close()

				switch {
				case strings.HasSuffix(entry, ".html"):
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
				case strings.HasSuffix(entry, ".json"):
					w.Header().Set("Content-Type", "application/json")
				case strings.HasSuffix(entry, ".xml"):
					w.Header().Set("Content-Type", "application/xml")
				case strings.HasSuffix(entry, ".png"):
					w.Header().Set("Content-Type", "image/png")
				case strings.HasSuffix(entry, ".pbf"):
					w.Header().Set("Content-Type", "application/x-protobuf")
				}
				_, _ = io.Copy(w, rc)
				return
			}
		}
		if strings.HasSuffix(entry, ".png") {
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "public, max-age=60")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(transparent1x1PNG)
			return
		}
		w.WriteHeader(http.StatusNotFound)

	default:
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Unknown export action", nil, nil)
	}
}
