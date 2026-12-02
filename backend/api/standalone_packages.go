package api

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/storage"
)

var (
	publishRateMu    sync.Mutex
	publishRateState = make(map[string][]time.Time)
)

func allowPublishRate(r *http.Request) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil || host == "" {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	now := time.Now()
	cutoff := now.Add(-1 * time.Minute)

	publishRateMu.Lock()
	defer publishRateMu.Unlock()
	hits := publishRateState[host]
	kept := hits[:0]
	for _, t := range hits {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 30 {
		publishRateState[host] = kept
		return false
	}
	publishRateState[host] = append(kept, now)
	return true
}

func randomShareID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "map_" + hex.EncodeToString(b[:])
}

func validShareID(id string) bool {
	if !strings.HasPrefix(id, "map_") || len(id) != 28 {
		return false
	}
	_, err := hex.DecodeString(id[4:])
	return err == nil
}

func (rt *Router) publishedPackagesDir() string {
	if rt.storage != nil && rt.storage.ProcessedDir != "" {
		return filepath.Join(rt.storage.ProcessedDir, "shared_packages")
	}
	return filepath.Join(os.TempDir(), "veracity_shared_packages")
}

func (rt *Router) handleStandaloneMTMapExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}
	sid := GetSessionID(r)
	if sid == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
		return
	}
	var req services.MTMapExportRequest
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	}
	var gisRepo = rt.temporary.gis
	pkgBytes, filename, err := services.ExportMTMapPackage(r.Context(), rt.repo, gisRepo, sid, req)
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "EXPORT_FAILED", err.Error(), nil, nil)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("X-Package-Format", services.MTMapFormatID)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pkgBytes)
}

func (rt *Router) handleStandaloneMTMapOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only POST method is allowed", nil, nil)
		return
	}
	sid := GetSessionID(r)
	if sid == "" {
		models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
		return
	}
	if err := r.ParseMultipartForm(rt.maxRequestBytes); err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_MULTIPART", "Invalid multipart upload", nil, nil)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "MISSING_FILE", "A .mtmap package file is required", nil, nil)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, rt.maxRequestBytes))
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "READ_ERROR", "Failed reading uploaded package", nil, nil)
		return
	}
	tempRoot := filepath.Join(os.TempDir(), "veracity_mtmap_open")
	if rt.storage != nil && rt.storage.ProcessedDir != "" {
		tempRoot = filepath.Join(rt.storage.ProcessedDir, "mtmap_open")
	}
	res, err := services.OpenMTMapPackage(r.Context(), rt.repo, rt.temporary.gis, tempRoot, sid, data)
	if err != nil {
		models.WriteError(w, http.StatusBadRequest, "INVALID_PACKAGE", err.Error(), nil, nil)
		return
	}
	models.WriteJSON(w, http.StatusOK, res)
}

func (rt *Router) handleStandalonePublish(w http.ResponseWriter, r *http.Request, path string) {
	switch {
	case path == "/api/publish" && r.Method == http.MethodPost:
		if !allowPublishRate(r) {
			models.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many publish requests; please wait a moment", nil, nil)
			return
		}
		sid := GetSessionID(r)
		if sid == "" {
			models.WriteError(w, http.StatusNotFound, "SESSION_NOT_FOUND", "Workspace is missing or expired", nil, nil)
			return
		}
		var req services.MTMapExportRequest
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		}
		pkgBytes, _, err := services.ExportMTMapPackage(r.Context(), rt.repo, rt.temporary.gis, sid, req)
		if err != nil {
			models.WriteError(w, http.StatusBadRequest, "PUBLISH_FAILED", err.Error(), nil, nil)
			return
		}
		shareID := randomShareID()
		pkgDir := filepath.Join(rt.publishedPackagesDir(), shareID)
		if err := os.MkdirAll(pkgDir, 0755); err != nil {
			models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed storing published package", nil, nil)
			return
		}
		pkgPath := filepath.Join(pkgDir, "package.mtmap")
		if err := os.WriteFile(pkgPath, pkgBytes, 0644); err != nil {
			models.WriteError(w, http.StatusInternalServerError, "STORAGE_ERROR", "Failed writing published package", nil, nil)
			return
		}
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		sharePath := "/shared/" + shareID
		shareURL := sharePath
		if r.Host != "" {
			shareURL = scheme + "://" + r.Host + sharePath
		}
		models.WriteJSON(w, http.StatusCreated, map[string]interface{}{
			"id":          shareID,
			"share_path":  sharePath,
			"share_url":   shareURL,
			"package_url": sharePath + "/package.mtmap",
			"created_at":  time.Now().UTC().Format(time.RFC3339),
			"size_bytes":  len(pkgBytes),
		})
		return

	case strings.HasPrefix(path, "/api/publish/") && r.Method == http.MethodDelete:
		shareID := strings.TrimPrefix(path, "/api/publish/")
		if !validShareID(shareID) {
			models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Published map not found", nil, nil)
			return
		}
		pkgDir := filepath.Join(rt.publishedPackagesDir(), shareID)
		if _, err := os.Stat(pkgDir); os.IsNotExist(err) {
			models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Published map not found", nil, nil)
			return
		}
		if err := storage.SafeRemoveAll(pkgDir); err != nil {
			models.WriteError(w, http.StatusInternalServerError, "DELETE_FAILED", "Failed removing published map", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]interface{}{
			"id":      shareID,
			"deleted": true,
		})
		return

	default:
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Unsupported publish method", nil, nil)
	}
}

func (rt *Router) handleStandaloneShared(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET/HEAD allowed on shared maps", nil, nil)
		return
	}
	rem := strings.TrimPrefix(path, "/shared/")
	parts := strings.SplitN(rem, "/", 2)
	shareID := parts[0]
	if !validShareID(shareID) {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Shared map not found", nil, nil)
		return
	}
	pkgPath := filepath.Join(rt.publishedPackagesDir(), shareID, "package.mtmap")
	pkgBytes, err := os.ReadFile(pkgPath)
	if err != nil {
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Shared map not found or has been removed", nil, nil)
		return
	}

	// 1. /shared/:id -> serve read-only SPA viewer for browsers or manifest JSON for API clients
	if len(parts) == 1 || parts[1] == "" {
		if strings.Contains(r.Header.Get("Accept"), "text/html") && serveSPA(w, r) {
			return
		}
		zr, err := zip.NewReader(bytes.NewReader(pkgBytes), int64(len(pkgBytes)))
		if err != nil {
			models.WriteError(w, http.StatusInternalServerError, "INVALID_PACKAGE", "Corrupted shared package", nil, nil)
			return
		}
		for _, f := range zr.File {
			if f.Name == "manifest.json" {
				rc, _ := f.Open()
				raw, _ := io.ReadAll(io.LimitReader(rc, 10<<20))
				_ = rc.Close()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(raw)
				return
			}
		}
		models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Manifest missing from shared package", nil, nil)
		return
	}

	subPath := parts[1]
	if subPath == "package.mtmap" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.mtmap"`, shareID))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pkgBytes)
		return
	}

	// Serve validated inner archive resource (e.g. manifest.json, overlays/*.geojson)
	if strings.Contains(subPath, "..") || strings.HasPrefix(subPath, "/") || strings.HasPrefix(subPath, "\\") {
		models.WriteError(w, http.StatusBadRequest, "INVALID_PATH", "Invalid shared resource path", nil, nil)
		return
	}
	zr, err := zip.NewReader(bytes.NewReader(pkgBytes), int64(len(pkgBytes)))
	if err != nil {
		models.WriteError(w, http.StatusInternalServerError, "INVALID_PACKAGE", "Corrupted shared package", nil, nil)
		return
	}
	for _, f := range zr.File {
		if f.Name == subPath {
			rc, err := f.Open()
			if err != nil {
				models.WriteError(w, http.StatusInternalServerError, "READ_ERROR", "Failed reading shared resource", nil, nil)
				return
			}
			raw, _ := io.ReadAll(io.LimitReader(rc, 64<<20))
			_ = rc.Close()
			if strings.HasSuffix(subPath, ".geojson") || strings.HasSuffix(subPath, ".json") {
				w.Header().Set("Content-Type", "application/json")
			} else if strings.HasSuffix(subPath, ".png") {
				w.Header().Set("Content-Type", "image/png")
			} else {
				w.Header().Set("Content-Type", "application/octet-stream")
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
			return
		}
	}
	models.WriteError(w, http.StatusNotFound, "NOT_FOUND", "Shared resource not found", nil, nil)
}
