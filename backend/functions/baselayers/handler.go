package baselayers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
)

type Handler struct {
	svc *services.BaseLayerService
}

func NewHandler(svc *services.BaseLayerService) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) GetService() *services.BaseLayerService {
	return h.svc
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, models.ErrBaseLayerNotFound):
		models.WriteError(w, http.StatusNotFound, "BASE_LAYER_NOT_FOUND", err.Error(), nil, nil)
	case errors.Is(err, models.ErrBaseLayerAccessDenied), errors.Is(err, models.ErrMapAccessDenied):
		models.WriteError(w, http.StatusForbidden, "FORBIDDEN", err.Error(), nil, nil)
	case errors.Is(err, models.ErrBaseLayerNotGeoref):
		models.WriteError(w, http.StatusUnprocessableEntity, "BASE_LAYER_NOT_GEOREFERENCED", err.Error(), nil, nil)
	case errors.Is(err, models.ErrInvalidMapViewType):
		models.WriteError(w, http.StatusBadRequest, "INVALID_MAP_VIEW", err.Error(), nil, nil)
	case errors.Is(err, models.ErrInvalidBaseLayerRequest):
		models.WriteError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error(), nil, nil)
	default:
		models.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Base layer operation failed", err.Error(), nil)
	}
}

// ListOrCreateBaseLayers handles GET /api/base-layers and POST /api/base-layers.
func (h *Handler) ListOrCreateBaseLayers(w http.ResponseWriter, r *http.Request, userID string) {
	switch r.Method {
	case http.MethodGet:
		items, worldMap, err := h.svc.ListBaseLayers(r.Context(), userID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"default_base_layer": worldMap,
			"base_layers":        items,
			"count":              len(items),
		})
	case http.MethodPost:
		var req models.CreateBaseLayerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
			return
		}
		bl, err := h.svc.RegisterBaseLayer(r.Context(), userID, req)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusCreated, map[string]interface{}{
			"base_layer": bl,
		})
	default:
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
	}
}

// BaseLayerItem handles GET/PUT/DELETE /api/base-layers/:id.
func (h *Handler) BaseLayerItem(w http.ResponseWriter, r *http.Request, userID, id string) {
	switch r.Method {
	case http.MethodGet:
		bl, err := h.svc.GetBaseLayer(r.Context(), userID, id)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"base_layer": bl,
		})
	case http.MethodPut, http.MethodPatch:
		var req models.UpdateBaseLayerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
			return
		}
		bl, err := h.svc.UpdateBaseLayer(r.Context(), userID, id, req)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"base_layer": bl,
		})
	case http.MethodDelete:
		if err := h.svc.DeleteBaseLayer(r.Context(), userID, id); err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"deleted": true,
			"id":      id,
		})
	default:
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
	}
}

// BaseLayerPreview handles GET /api/base-layers/:id/preview.
func (h *Handler) BaseLayerPreview(w http.ResponseWriter, r *http.Request, userID, id string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	preview, err := h.svc.GetBaseLayerPreview(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"preview": preview,
	})
}

// ValidateBaseLayer handles POST /api/base-layers/:id/validate.
func (h *Handler) ValidateBaseLayer(w http.ResponseWriter, r *http.Request, userID, id string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	res, err := h.svc.ValidateBaseLayer(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"validation": res,
	})
}

// WorkspaceBaseLayer handles GET/PUT /api/workspaces/:id/base-layer.
func (h *Handler) WorkspaceBaseLayer(w http.ResponseWriter, r *http.Request, userID, workspaceID string) {
	switch r.Method {
	case http.MethodGet:
		wbl, err := h.svc.GetWorkspaceBaseLayer(r.Context(), userID, workspaceID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"workspace_base_layer": wbl,
		})
	case http.MethodPut:
		var req models.SelectWorkspaceBaseLayerRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
			return
		}
		wbl, err := h.svc.SelectWorkspaceBaseLayer(r.Context(), userID, workspaceID, req)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"workspace_base_layer": wbl,
		})
	default:
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
	}
}

// WorkspaceMapView handles GET/PUT /api/workspaces/:id/map-view.
func (h *Handler) WorkspaceMapView(w http.ResponseWriter, r *http.Request, userID, workspaceID string) {
	switch r.Method {
	case http.MethodGet:
		prefs, err := h.svc.GetWorkspaceMapView(r.Context(), userID, workspaceID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"map_view": prefs,
		})
	case http.MethodPut:
		var req models.UpdateMapViewRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
			return
		}
		prefs, err := h.svc.UpdateWorkspaceMapView(r.Context(), userID, workspaceID, req)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"map_view": prefs,
		})
	default:
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
	}
}

// ListMapViews handles GET /api/map-views.
func (h *Handler) ListMapViews(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	views := h.svc.ListMapViews()
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"map_views": views,
		"count":     len(views),
	})
}

// GetMapView handles GET /api/map-views/:type.
func (h *Handler) GetMapView(w http.ResponseWriter, r *http.Request, viewType string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	view, err := h.svc.GetMapView(viewType)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"map_view": view,
	})
}

// MapplsSDKConfig handles GET /api/base-layers/mappls/sdk-config.
func (h *Handler) MapplsSDKConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	cfg := h.svc.GetMapplsSDKConfig(r.Context())
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"config": cfg,
	})
}

// MapplsUjjainWMSTile handles GET /api/base-layers/mappls_ujjain_cctv/wms-tile.
func (h *Handler) MapplsUjjainWMSTile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed", nil, nil)
		return
	}
	q := r.URL.Query()
	bbox := q.Get("bbox")
	if bbox == "" {
		bbox = q.Get("BBOX")
	}
	srs := q.Get("srs")
	if srs == "" {
		srs = q.Get("SRS")
	}
	width, _ := strconv.Atoi(q.Get("width"))
	if width == 0 {
		width, _ = strconv.Atoi(q.Get("WIDTH"))
	}
	height, _ := strconv.Atoi(q.Get("height"))
	if height == 0 {
		height, _ = strconv.Atoi(q.Get("HEIGHT"))
	}

	pngBytes, status, err := services.FetchUjjainWMSTile(r.Context(), bbox, width, height, srs)
	if err != nil {
		if status < 400 {
			status = http.StatusBadGateway
		}
		models.WriteError(w, status, "WMS_TILE_ERROR", err.Error(), nil, nil)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=120")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}

// ExportBaseLayer handles POST /api/export/base-layer and streams Custom_Base_Layer.zip.
func (h *Handler) ExportBaseLayer(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}
	var req services.BaseLayerExportRequest
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid base-layer export request payload", err.Error(), nil)
			return
		}
	}
	normFmt := strings.ToLower(strings.TrimSpace(req.Format))
	if normFmt != "" && normFmt != "custom_local_tiles" && normFmt != "xtramapcache" {
		models.WriteError(w, http.StatusBadRequest, "INVALID_EXPORT_FORMAT", fmt.Sprintf("Unsupported export format %q; supported formats are custom_local_tiles and xtramapcache", req.Format), nil, nil)
		return
	}
	res, err := h.svc.GenerateCustomBaseLayerExport(r.Context(), userID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	defer os.Remove(res.ZipPath)

	f, err := os.Open(res.ZipPath)
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed to open generated base-layer archive", err.Error(), nil)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed to stat generated base-layer archive", err.Error(), nil)
		return
	}

	filename := res.Filename
	if filename == "" {
		filename = "Custom_Base_Layer.zip"
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}

// ExportBaseLayerProgress handles GET /api/export/base-layer/progress?export_id=...
func (h *Handler) ExportBaseLayerProgress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}
	exportID := strings.TrimSpace(r.URL.Query().Get("export_id"))
	if exportID == "" {
		models.WriteError(w, http.StatusBadRequest, "MISSING_EXPORT_ID", "export_id query parameter is required", nil, nil)
		return
	}
	progress, ok := services.GetBaseLayerExportProgress(exportID)
	if !ok {
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"progress": services.BaseLayerExportProgress{
				ExportID: exportID,
				Status:   "preparing",
			},
		})
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"progress": progress,
	})
}

// ArcGISMapServerMetadata handles GET /arcgis/rest/services/:serviceName/MapServer.
func (h *Handler) ArcGISMapServerMetadata(w http.ResponseWriter, r *http.Request, userID, serviceName string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	baseURL := ""
	if r.Host != "" {
		baseURL = scheme + "://" + r.Host
	}
	meta, err := h.svc.BuildArcGISMapServerMetadata(r.Context(), userID, serviceName, baseURL)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(meta)
}

// ArcGISMapServerTile handles GET /arcgis/rest/services/:serviceName/MapServer/tile/:z/:y/:x.
// Note ArcGIS REST URL order is z / y (row) / x (column).
func (h *Handler) ArcGISMapServerTile(w http.ResponseWriter, r *http.Request, userID, serviceName, zStr, yStr, xStr string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}
	trimmedZ := strings.TrimSpace(zStr)
	trimmedY := strings.TrimSpace(yStr)
	trimmedX := strings.TrimSuffix(strings.TrimSpace(xStr), ".png")

	var z, y, x int
	var isTemplateSample bool
	if trimmedZ == "{0}" && trimmedY == "{2}" && trimmedX == "{1}" {
		bl, err := h.svc.GetBaseLayer(r.Context(), userID, serviceName)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		z, x, y = services.DefaultSampleTileForBaseLayer(bl, 12)
		isTemplateSample = true
	} else {
		var zErr, yErr, xErr error
		z, zErr = strconv.Atoi(trimmedZ)
		y, yErr = strconv.Atoi(trimmedY)
		x, xErr = strconv.Atoi(trimmedX)
		if zErr != nil || yErr != nil || xErr != nil {
			models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_COORDS", "Tile coordinates z, y, x must be integers", nil, nil)
			return
		}
	}

	pngBytes, cacheHit, err := h.svc.RenderBaseLayerTile(r.Context(), userID, serviceName, z, x, y)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if isTemplateSample {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Tile-Template-Sample", "true")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	if cacheHit {
		w.Header().Set("X-Tile-Cache", "HIT")
	} else {
		w.Header().Set("X-Tile-Cache", "MISS")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(pngBytes)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pngBytes)
}

// AnalyzeLink handles POST /api/base-layers/links/analyze.
func (h *Handler) AnalyzeLink(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}
	var req models.LinkAnalyzeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
		return
	}
	res, err := h.svc.AnalyzeLinkSource(r.Context(), userID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"analysis": res,
	})
}

// ValidateLink handles POST /api/base-layers/links/validate.
func (h *Handler) ValidateLink(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}
	var req models.LinkValidateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
		return
	}
	res, err := h.svc.ValidateLinkSource(r.Context(), userID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"validation": res,
	})
}

// RegisterLink handles POST /api/base-layers/links.
func (h *Handler) RegisterLink(w http.ResponseWriter, r *http.Request, userID string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}
	var req models.LinkRegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid JSON request payload", err.Error(), nil)
		return
	}
	bl, err := h.svc.RegisterLinkBaseLayer(r.Context(), userID, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusCreated, map[string]interface{}{
		"base_layer": bl,
	})
}

// ProxyLinkTile handles GET /api/base-layers/:id/tiles/:z/:x/:y(.png)
// and GET /api/base-layers/links/preview/:token/tiles/:z/:x/:y(.png).
func (h *Handler) ProxyLinkTile(w http.ResponseWriter, r *http.Request, userID, idOrToken, zStr, xStr, yStr string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}
	z, zErr := strconv.Atoi(strings.TrimSpace(zStr))
	x, xErr := strconv.Atoi(strings.TrimSpace(xStr))
	cleanY := strings.TrimSpace(yStr)
	if dot := strings.Index(cleanY, "."); dot > 0 {
		cleanY = cleanY[:dot]
	}
	y, yErr := strconv.Atoi(cleanY)
	if zErr != nil || xErr != nil || yErr != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_COORDS", "Tile coordinates z, x, y must be integers", nil, nil)
		return
	}

	forceRevalidate := r.URL.Query().Get("revalidate") == "1"
	data, ct, cacheHit, err := h.svc.ProxyLinkTile(r.Context(), userID, idOrToken, z, x, y, forceRevalidate)
	if err != nil {
		if errors.Is(err, models.ErrBaseLayerNotFound) || errors.Is(err, models.ErrBaseLayerAccessDenied) || errors.Is(err, models.ErrInvalidBaseLayerRequest) {
			writeServiceError(w, err)
			return
		}
		models.WriteError(w, http.StatusBadGateway, "UPSTREAM_TILE_ERROR", err.Error(), nil, nil)
		return
	}
	if ct == "" {
		ct = "image/png"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=120")
	if cacheHit {
		w.Header().Set("X-Tile-Cache", "HIT")
	} else {
		w.Header().Set("X-Tile-Cache", "MISS")
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// RefreshLink handles POST /api/base-layers/:id/refresh.
func (h *Handler) RefreshLink(w http.ResponseWriter, r *http.Request, userID, id string) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is supported", nil, nil)
		return
	}
	force := r.URL.Query().Get("force") == "1"
	st, bl, err := h.svc.RefreshLinkBaseLayer(r.Context(), userID, id, force)
	if err != nil {
		if errors.Is(err, models.ErrBaseLayerNotFound) || errors.Is(err, models.ErrBaseLayerAccessDenied) || errors.Is(err, models.ErrInvalidBaseLayerRequest) {
			writeServiceError(w, err)
			return
		}
		models.WriteError(w, http.StatusBadGateway, "UPSTREAM_REFRESH_ERROR", err.Error(), nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"refresh_status": st,
		"base_layer":     bl,
	})
}

// LinkRefreshStatus handles GET /api/base-layers/:id/refresh-status.
func (h *Handler) LinkRefreshStatus(w http.ResponseWriter, r *http.Request, userID, id string) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}
	st, err := h.svc.GetLinkRefreshStatus(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	models.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"refresh_status": st,
	})
}

// LinkEventsSSE handles GET /api/base-layers/events (Server-Sent Events).
func (h *Handler) LinkEventsSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		models.WriteError(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", "Streaming unsupported", nil, nil)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	ch := services.SubscribeLinkEvents()
	defer services.UnsubscribeLinkEvents(ch)

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, payload)
			flusher.Flush()
		}
	}
}
