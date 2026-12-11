package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
)

func (rt *Router) requestBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if r.Host != "" {
		return scheme + "://" + r.Host
	}
	return ""
}

func (rt *Router) handleSessionMapPublish(w http.ResponseWriter, r *http.Request, path string) bool {
	// Match /api/sessions/{id}/maps/publish or /api/sessions/{id}/maps/{mapId}/publish
	clean := strings.TrimPrefix(path, "/api")
	if !strings.HasPrefix(clean, "/sessions/") {
		return false
	}
	rem := strings.TrimPrefix(clean, "/sessions/")
	parts := strings.Split(rem, "/")
	if len(parts) < 3 || parts[1] != "maps" {
		return false
	}
	sid := parts[0]
	if sid == "current" {
		sid = GetSessionID(r)
	}

	// POST/GET /api/sessions/{id}/maps/publish
	if len(parts) == 3 && parts[2] == "publish" {
		if rt.unifiedPub == nil {
			models.WriteError(w, http.StatusServiceUnavailable, "PUBLISH_UNAVAILABLE", "Unified publishing is not initialized", nil, nil)
			return true
		}
		if !rt.validateSessionCredential(w, r, sid, "", false) {
			return true
		}
		switch r.Method {
		case http.MethodGet:
			recs := rt.unifiedPub.ListSessionPublications(sid)
			models.WriteJSON(w, http.StatusOK, map[string]interface{}{
				"publications": recs,
				"count":        len(recs),
			})
			return true
		case http.MethodPost:
			var req services.UnifiedPublishRequest
			if r.Body != nil {
				if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
					models.WriteError(w, http.StatusBadRequest, "INVALID_JSON", "Invalid publish request payload", err.Error(), nil)
					return true
				}
			}
			res, err := rt.unifiedPub.PublishSessionMap(r.Context(), sid, req, rt.requestBaseURL(r))
			if err != nil {
				status := http.StatusInternalServerError
				code := "PUBLISH_FAILED"
				if errors.Is(err, repository.ErrSessionNotFound) {
					status, code = http.StatusNotFound, "SESSION_NOT_FOUND"
				}
				models.WriteError(w, status, code, err.Error(), nil, nil)
				return true
			}
			models.WriteJSON(w, http.StatusCreated, res)
			return true
		default:
			models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use GET or POST", nil, nil)
			return true
		}
	}

	// DELETE /api/sessions/{id}/maps/{mapId}/publish
	if len(parts) == 4 && parts[3] == "publish" {
		if r.Method != http.MethodDelete {
			models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Use DELETE to revoke a publication", nil, nil)
			return true
		}
		if !rt.validateSessionCredential(w, r, sid, "", false) {
			return true
		}
		mapID := parts[2]
		if err := rt.unifiedPub.RevokePublication(sid, mapID); err != nil {
			status, code := http.StatusInternalServerError, "REVOKE_FAILED"
			if errors.Is(err, services.ErrUnifiedMapNotFound) {
				status, code = http.StatusNotFound, "PUBLISHED_MAP_NOT_FOUND"
			}
			models.WriteError(w, status, code, err.Error(), nil, nil)
			return true
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"map_id":  mapID,
			"revoked": true,
		})
		return true
	}

	return false
}

func (rt *Router) handleUnifiedSharedMap(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Shared maps are read-only", nil, nil)
		return
	}
	if rt.unifiedPub == nil {
		models.WriteError(w, http.StatusServiceUnavailable, "PUBLISH_UNAVAILABLE", "Unified publishing is not initialized", nil, nil)
		return
	}
	rem := strings.TrimPrefix(path, "/api/shared/maps/")
	parts := strings.Split(strings.Trim(rem, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		models.WriteError(w, http.StatusNotFound, "PUBLISHED_MAP_NOT_FOUND", "Share token is required", nil, nil)
		return
	}
	token := parts[0]
	m, err := rt.unifiedPub.ResolveByToken(token)
	if err != nil {
		code := "PUBLISHED_MAP_NOT_FOUND"
		msg := "Published map not found"
		if errors.Is(err, services.ErrUnifiedMapRevoked) {
			code, msg = "PUBLISHED_MAP_REVOKED", "This published map link has been revoked"
		} else if errors.Is(err, services.ErrUnifiedMapExpired) {
			code, msg = "PUBLISHED_MAP_EXPIRED", "This published map link has expired"
		}
		models.WriteError(w, http.StatusNotFound, code, msg, nil, nil)
		return
	}

	w.Header().Set("Access-Control-Allow-Origin", "*")

	// GET /api/shared/maps/{token}
	if len(parts) == 1 {
		models.WriteJSON(w, http.StatusOK, m)
		return
	}

	switch parts[1] {
	case "style.json":
		if len(parts) != 2 {
			models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found", nil, nil)
			return
		}
		baseURL := rt.requestBaseURL(r)
		style := buildUnifiedMapLibreStyle(m, token, baseURL)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(style)
		return

	case "layers":
		if len(parts) != 2 {
			models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"map_id":        m.MapID,
			"base_layer":    m.BaseLayer,
			"raster_layers": m.RasterLayers,
			"vector_layers": m.VectorLayers,
		})
		return

	case "base":
		if len(parts) != 2 {
			models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"map_id":     m.MapID,
			"base_layer": m.BaseLayer,
		})
		return

	case "raster":
		if len(parts) != 6 {
			models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_PATH", "Expected /raster/{layerId}/{z}/{x}/{y}", nil, nil)
			return
		}
		layerID := parts[2]
		z, errZ := strconv.Atoi(parts[3])
		x, errX := strconv.Atoi(parts[4])
		yStr := strings.TrimSuffix(strings.TrimSuffix(parts[5], ".png"), ".jpg")
		y, errY := strconv.Atoi(yStr)
		if errZ != nil || errX != nil || errY != nil || z < 0 || z > 25 || x < 0 || y < 0 {
			models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_COORDS", "Tile coordinates z, x, y must be valid integers", nil, nil)
			return
		}
		data, ext, tErr := rt.unifiedPub.ServeRasterTile(r.Context(), m, layerID, z, x, y)
		if errors.Is(tErr, services.ErrUnifiedMapNotFound) {
			models.WriteError(w, http.StatusNotFound, "LAYER_NOT_FOUND", "Raster layer not found in published map", nil, nil)
			return
		}
		if tErr != nil {
			models.WriteError(w, http.StatusInternalServerError, "TILE_ERROR", tErr.Error(), nil, nil)
			return
		}
		if len(data) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ct := "image/png"
		if ext == ".jpg" || ext == ".jpeg" {
			ct = "image/jpeg"
		} else if ext == ".webp" {
			ct = "image/webp"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return

	case "vector":
		if len(parts) != 6 {
			models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_PATH", "Expected /vector/{layerId}/{z}/{x}/{y}.pbf", nil, nil)
			return
		}
		layerID := parts[2]
		z, errZ := strconv.Atoi(parts[3])
		x, errX := strconv.Atoi(parts[4])
		yStr := strings.TrimSuffix(strings.TrimSuffix(parts[5], ".pbf"), ".mvt")
		y, errY := strconv.Atoi(yStr)
		if errZ != nil || errX != nil || errY != nil || z < 0 || z > 25 || x < 0 || y < 0 {
			models.WriteError(w, http.StatusBadRequest, "INVALID_TILE_COORDS", "Tile coordinates z, x, y must be valid integers", nil, nil)
			return
		}
		data, tErr := rt.unifiedPub.ServeVectorTile(m, layerID, z, x, y)
		if errors.Is(tErr, services.ErrUnifiedMapNotFound) {
			models.WriteError(w, http.StatusNotFound, "LAYER_NOT_FOUND", "Vector layer not found in published map", nil, nil)
			return
		}
		if tErr != nil {
			models.WriteError(w, http.StatusInternalServerError, "TILE_ERROR", tErr.Error(), nil, nil)
			return
		}
		if len(data) == 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.mapbox-vector-tile")
		if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
			w.Header().Set("Content-Encoding", "gzip")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}

	models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Shared map resource not found", nil, nil)
}

func buildUnifiedMapLibreStyle(m *services.UnifiedMapManifest, token, baseURL string) map[string]interface{} {
	sources := make(map[string]interface{})
	layers := make([]map[string]interface{}, 0)

	// Base layer source
	baseTileURL := m.BaseLayer.TileURL
	if baseTileURL == "" {
		baseTileURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	} else if strings.HasPrefix(baseTileURL, "/") && baseURL != "" {
		baseTileURL = strings.TrimRight(baseURL, "/") + baseTileURL
	}
	sources["base-layer"] = map[string]interface{}{
		"type":        "raster",
		"tiles":       []string{baseTileURL},
		"tileSize":    256,
		"attribution": m.BaseLayer.Attribution,
	}
	vis := "visible"
	if !m.BaseLayer.Visible {
		vis = "none"
	}
	layers = append(layers, map[string]interface{}{
		"id":     "base-layer",
		"type":   "raster",
		"source": "base-layer",
		"layout": map[string]interface{}{"visibility": vis},
		"paint":  map[string]interface{}{"raster-opacity": m.BaseLayer.Opacity},
	})

	// Raster layers
	for _, rl := range m.RasterLayers {
		srcID := "raster-" + rl.ID
		tileURL := fmt.Sprintf("/api/shared/maps/%s/raster/%s/{z}/{x}/{y}", token, rl.ID)
		if baseURL != "" {
			tileURL = strings.TrimRight(baseURL, "/") + tileURL
		}
		src := map[string]interface{}{
			"type":     "raster",
			"tiles":    []string{tileURL},
			"tileSize": 256,
			"minzoom":  rl.MinZoom,
			"maxzoom":  rl.MaxZoom,
		}
		if len(rl.Bounds) == 4 {
			src["bounds"] = rl.Bounds
		}
		sources[srcID] = src
		rVis := "visible"
		if !rl.Visible {
			rVis = "none"
		}
		layers = append(layers, map[string]interface{}{
			"id":     srcID,
			"type":   "raster",
			"source": srcID,
			"layout": map[string]interface{}{"visibility": rVis},
			"paint":  map[string]interface{}{"raster-opacity": rl.Opacity},
		})
	}

	// Vector layers
	for _, vl := range m.VectorLayers {
		srcID := "vector-" + vl.ID
		tileURL := fmt.Sprintf("/api/shared/maps/%s/vector/%s/{z}/{x}/{y}.pbf", token, vl.ID)
		if baseURL != "" {
			tileURL = strings.TrimRight(baseURL, "/") + tileURL
		}
		src := map[string]interface{}{
			"type":    "vector",
			"tiles":   []string{tileURL},
			"minzoom": vl.MinZoom,
			"maxzoom": vl.MaxZoom,
		}
		if len(vl.Bounds) == 4 {
			src["bounds"] = vl.Bounds
		}
		sources[srcID] = src
		vVis := "visible"
		if !vl.Visible {
			vVis = "none"
		}
		gt := strings.ToLower(vl.GeometryType)
		switch {
		case strings.Contains(gt, "polygon"):
			layers = append(layers, map[string]interface{}{
				"id":           srcID + "-fill",
				"type":         "fill",
				"source":       srcID,
				"source-layer": vl.ID,
				"layout":       map[string]interface{}{"visibility": vVis},
				"paint":        map[string]interface{}{"fill-color": "#3ecf8e", "fill-opacity": 0.45},
			})
		case strings.Contains(gt, "line"):
			layers = append(layers, map[string]interface{}{
				"id":           srcID + "-line",
				"type":         "line",
				"source":       srcID,
				"source-layer": vl.ID,
				"layout":       map[string]interface{}{"visibility": vVis},
				"paint":        map[string]interface{}{"line-color": "#3ecf8e", "line-width": 2},
			})
		default:
			layers = append(layers, map[string]interface{}{
				"id":           srcID + "-circle",
				"type":         "circle",
				"source":       srcID,
				"source-layer": vl.ID,
				"layout":       map[string]interface{}{"visibility": vVis},
				"paint":        map[string]interface{}{"circle-radius": 5, "circle-color": "#3ecf8e"},
			})
		}
	}

	return map[string]interface{}{
		"version": 8,
		"name":    m.Name,
		"center":  m.Viewport.Center,
		"zoom":    m.Viewport.Zoom,
		"sources": sources,
		"layers":  layers,
	}
}
