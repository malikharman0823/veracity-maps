package tileurl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services"
)

const maxTileURLRequestBytes = 1024 * 1024

type Handler struct{}

func NewHandler() *Handler {
	return &Handler{}
}

// Export handles POST /api/export/tile-url.
func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		models.WriteError(
			w,
			http.StatusMethodNotAllowed,
			"METHOD_NOT_ALLOWED",
			"Only POST method is supported",
			nil,
			nil,
		)
		return
	}

	// Limit the JSON request size.
	r.Body = http.MaxBytesReader(
		w,
		r.Body,
		maxTileURLRequestBytes,
	)

	var req services.TileURLExportRequest

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		models.WriteError(
			w,
			http.StatusBadRequest,
			"INVALID_JSON",
			"Invalid tile export request",
			err.Error(),
			nil,
		)
		return
	}

	// Reject additional JSON values after the request object.
	var extra interface{}
	if err := decoder.Decode(&extra); err != io.EOF {
		models.WriteError(
			w,
			http.StatusBadRequest,
			"INVALID_JSON",
			"Request must contain only one JSON object",
			nil,
			nil,
		)
		return
	}

	// Validate the request before downloading.
	if err := services.ValidateTileURLExportRequest(req); err != nil {
		models.WriteError(
			w,
			http.StatusBadRequest,
			"INVALID_TILE_EXPORT_REQUEST",
			err.Error(),
			nil,
			nil,
		)
		return
	}

	// Apply an overall export timeout.
	ctx, cancel := context.WithTimeout(
		r.Context(),
		10*time.Minute,
	)
	defer cancel()

	// Download the requested tiles.
	tiles, err := services.DownloadXYZTiles(ctx, req)
	if err != nil {
		if ctx.Err() != nil {
			models.WriteError(
				w,
				http.StatusRequestTimeout,
				"TILE_EXPORT_TIMEOUT",
				"Tile export was cancelled or timed out",
				nil,
				nil,
			)
			return
		}

		models.WriteError(
			w,
			http.StatusBadGateway,
			"TILE_DOWNLOAD_FAILED",
			"Could not download all requested tiles",
			err.Error(),
			nil,
		)
		return
	}

	// Generate ZIP in memory.
	var zipBuffer bytes.Buffer

	if err := services.CreateTileURLExportZIP(
		&zipBuffer,
		req,
		tiles,
	); err != nil {
		models.WriteError(
			w,
			http.StatusInternalServerError,
			"ZIP_GENERATION_FAILED",
			"Could not generate the tile export ZIP",
			err.Error(),
			nil,
		)
		return
	}

	// Generate a safe .xtramapcache download filename.
	filename := buildExportFilename(req.OutputName, req.ID)

	disposition := mime.FormatMediaType(
		"attachment",
		map[string]string{
			"filename": filename,
		},
	)

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", fmt.Sprintf(
		"%d",
		zipBuffer.Len(),
	))

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(zipBuffer.Bytes())
}

var unsafeFilenameChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func buildExportFilename(outputName, id string) string {
	filename := strings.TrimSpace(outputName)
	filename = filepath.Base(filename)

	if filename == "" || filename == "." || filename == ".." || filename == string(filepath.Separator) || filename == "/" {
		filename = strings.TrimSpace(id) + "_base_layer.xtramapcache"
	}

	lowerFilename := strings.ToLower(filename)
	if strings.HasSuffix(lowerFilename, ".zip") {
		filename = filename[:len(filename)-4] + ".xtramapcache"
	} else if !strings.HasSuffix(lowerFilename, ".xtramapcache") {
		filename += ".xtramapcache"
	}

	return unsafeFilenameChars.ReplaceAllString(filename, "_")
}
