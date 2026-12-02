package services

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ValidationResult captures the telemetry of strict format validation.
type ValidationResult struct {
	Valid      bool   `json:"valid"`
	Format     string `json:"format"`
	FilePath   string `json:"file_path"`
	FailedStep string `json:"failed_step,omitempty"`
	Reason     string `json:"reason,omitempty"`
	DatasetID  string `json:"dataset_id,omitempty"`
	Details    string `json:"details,omitempty"`
}

// CustomLocalTilesInspection holds verified metadata and tile statistics for a Custom_Local_Tiles.zip archive.
type CustomLocalTilesInspection struct {
	TileCount int
	MinZoom   int
	MaxZoom   int
	Bounds    [4]float64
}

type tileMapResourceXML struct {
	XMLName    xml.Name `xml:"TileMap"`
	SRS        string   `xml:"SRS"`
	TileFormat struct {
		Width     int    `xml:"width,attr"`
		Height    int    `xml:"height,attr"`
		MimeType  string `xml:"mime-type,attr"`
		Extension string `xml:"extension,attr"`
	} `xml:"TileFormat"`
	TileSets struct {
		TileSets []struct {
			Href  string `xml:"href,attr"`
			Order int    `xml:"order,attr"`
		} `xml:"TileSet"`
	} `xml:"TileSets"`
}

// ValidateExport performs centralized strict geospatial format validation before any
// generated file is returned to the user or downloaded.
// Only "custom_local_tiles" is supported.
func ValidateExport(filePath, format, datasetID string) (*ValidationResult, error) {
	normFormat := strings.ToLower(strings.TrimSpace(format))
	if normFormat == "" {
		normFormat = "custom_local_tiles"
	}

	if normFormat != "custom_local_tiles" {
		return &ValidationResult{
			Valid:      false,
			Format:     normFormat,
			FilePath:   filePath,
			FailedStep: "unsupported_format",
			Reason:     fmt.Sprintf("Unsupported export format %q; only custom_local_tiles is supported", format),
			DatasetID:  datasetID,
		}, fmt.Errorf("INVALID_EXPORT_FORMAT: Unsupported export format %q; only custom_local_tiles is supported", format)
	}

	fi, err := os.Stat(filePath)
	if err != nil || fi.Size() == 0 {
		return &ValidationResult{
			Valid:      false,
			Format:     normFormat,
			FilePath:   filePath,
			FailedStep: "file_exists",
			Reason:     "Exported file does not exist or is empty (0 bytes)",
			DatasetID:  datasetID,
		}, fmt.Errorf("VALIDATION_FAILED: [%s] Failed at step 'file_exists': Exported file is missing or 0 bytes (dataset: %s)", normFormat, datasetID)
	}

	res, _, err := inspectAndValidateCustomLocalTilesZIP(filePath, datasetID)
	return res, err
}

// InspectCustomLocalTilesZIP validates and inspects a Custom_Local_Tiles.zip archive,
// returning its verified tile count, zoom range, and WGS84 bounds.
func InspectCustomLocalTilesZIP(filePath string) (*CustomLocalTilesInspection, error) {
	_, insp, err := inspectAndValidateCustomLocalTilesZIP(filePath, "")
	return insp, err
}

func validateFailure(filePath, datasetID, step, reason string, err error) (*ValidationResult, error) {
	res := &ValidationResult{
		Valid:      false,
		Format:     "custom_local_tiles",
		FilePath:   filePath,
		FailedStep: step,
		Reason:     reason,
		DatasetID:  datasetID,
	}
	if err != nil {
		return res, fmt.Errorf("VALIDATION_FAILED: [custom_local_tiles] Failed at step '%s': %w (dataset: %s)", step, err, datasetID)
	}
	return res, fmt.Errorf("VALIDATION_FAILED: [custom_local_tiles] Failed at step '%s': %s (dataset: %s)", step, reason, datasetID)
}

func inspectAndValidateCustomLocalTilesZIP(filePath, datasetID string) (*ValidationResult, *CustomLocalTilesInspection, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		res, vErr := validateFailure(filePath, datasetID, "zip_open", fmt.Sprintf("Cannot open ZIP archive: %v", err), err)
		return res, nil, vErr
	}
	defer zr.Close()

	if len(zr.File) == 0 {
		res, vErr := validateFailure(filePath, datasetID, "zip_empty", "Custom Local Tiles archive contains zero entries", nil)
		return res, nil, vErr
	}

	requiredRoot := map[string]*zip.File{
		"metadata.json":       nil,
		"tilemapresource.xml": nil,
		"leaflet.html":        nil,
		"index.html":          nil,
	}

	seen := make(map[string]struct{}, len(zr.File))
	type tileEntry struct {
		z, x, y int
		file    *zip.File
	}
	var tiles []tileEntry

	for _, f := range zr.File {
		if strings.Contains(f.Name, `\`) {
			res, vErr := validateFailure(filePath, datasetID, "zip_path_format", fmt.Sprintf("Backslash path not allowed in ZIP: %q", f.Name), nil)
			return res, nil, vErr
		}
		cleanSlash := filepath.ToSlash(f.Name)
		if strings.HasPrefix(cleanSlash, "/") || strings.Contains(cleanSlash, "..") {
			res, vErr := validateFailure(filePath, datasetID, "zip_slip_check", fmt.Sprintf("Unsafe path traversal entry detected: %q", f.Name), nil)
			return res, nil, vErr
		}
		if _, dup := seen[cleanSlash]; dup {
			res, vErr := validateFailure(filePath, datasetID, "duplicate_entry", fmt.Sprintf("Duplicate ZIP entry detected: %q", cleanSlash), nil)
			return res, nil, vErr
		}
		seen[cleanSlash] = struct{}{}

		if f.FileInfo().IsDir() {
			trimmed := strings.TrimSuffix(cleanSlash, "/")
			parts := strings.Split(trimmed, "/")
			if len(parts) < 1 || len(parts) > 2 {
				res, vErr := validateFailure(filePath, datasetID, "unexpected_directory", fmt.Sprintf("Unexpected nested directory %q; only root-level {z}/{x}/{y}.png allowed", cleanSlash), nil)
				return res, nil, vErr
			}
			for _, p := range parts {
				if _, pErr := strconv.Atoi(p); pErr != nil {
					res, vErr := validateFailure(filePath, datasetID, "unexpected_directory", fmt.Sprintf("Unexpected directory %q; only root-level {z}/{x}/{y}.png allowed", cleanSlash), nil)
					return res, nil, vErr
				}
			}
			continue
		}

		if _, isReq := requiredRoot[cleanSlash]; isReq {
			requiredRoot[cleanSlash] = f
			continue
		}

		// Must strictly match {z}/{x}/{y}.png at root level
		parts := strings.Split(cleanSlash, "/")
		if len(parts) != 3 || !strings.HasSuffix(parts[2], ".png") {
			res, vErr := validateFailure(filePath, datasetID, "unexpected_entry", fmt.Sprintf("Unexpected archive entry %q; expected root metadata/html files or {z}/{x}/{y}.png", cleanSlash), nil)
			return res, nil, vErr
		}
		z, zErr := strconv.Atoi(parts[0])
		x, xErr := strconv.Atoi(parts[1])
		yStr := strings.TrimSuffix(parts[2], ".png")
		y, yErr := strconv.Atoi(yStr)
		if zErr != nil || xErr != nil || yErr != nil || z < 0 || z > 24 || x < 0 || y < 0 {
			res, vErr := validateFailure(filePath, datasetID, "invalid_tile_coords", fmt.Sprintf("Invalid XYZ tile coordinates in %q", cleanSlash), nil)
			return res, nil, vErr
		}
		maxCoord := 1 << uint(z)
		if x >= maxCoord || y >= maxCoord {
			res, vErr := validateFailure(filePath, datasetID, "tile_coords_out_of_range", fmt.Sprintf("Tile coordinates out of range for z=%d in %q", z, cleanSlash), nil)
			return res, nil, vErr
		}
		tiles = append(tiles, tileEntry{z: z, x: x, y: y, file: f})
	}

	for name, f := range requiredRoot {
		if f == nil {
			res, vErr := validateFailure(filePath, datasetID, "missing_required_file", fmt.Sprintf("Archive lacks required root file %q", name), nil)
			return res, nil, vErr
		}
	}

	// Validate metadata.json
	metaDoc, err := readJSONFromZipFile(requiredRoot["metadata.json"])
	if err != nil {
		res, vErr := validateFailure(filePath, datasetID, "metadata_json_parse", fmt.Sprintf("Invalid metadata.json: %v", err), err)
		return res, nil, vErr
	}
	if fmtVal, _ := metaDoc["format"].(string); !strings.EqualFold(fmtVal, "png") {
		res, vErr := validateFailure(filePath, datasetID, "metadata_format", fmt.Sprintf("metadata.json format must be 'png', got %q", fmtVal), nil)
		return res, nil, vErr
	}
	if crsVal, _ := metaDoc["crs"].(string); !strings.EqualFold(crsVal, "EPSG:3857") {
		res, vErr := validateFailure(filePath, datasetID, "metadata_crs", fmt.Sprintf("metadata.json crs must be 'EPSG:3857', got %q", crsVal), nil)
		return res, nil, vErr
	}
	bounds, ok := parseBounds4(metaDoc["bounds"])
	if !ok {
		res, vErr := validateFailure(filePath, datasetID, "metadata_bounds", "metadata.json lacks valid 4-element WGS84 bounds [west, south, east, north]", nil)
		return res, nil, vErr
	}
	metaMinZ, okMin := parseJSONInt(metaDoc["minzoom"])
	metaMaxZ, okMax := parseJSONInt(metaDoc["maxzoom"])
	if !okMin || !okMax || metaMinZ < 0 || metaMaxZ < metaMinZ || metaMaxZ > 24 {
		res, vErr := validateFailure(filePath, datasetID, "metadata_zoom", "metadata.json lacks valid minzoom/maxzoom", nil)
		return res, nil, vErr
	}

	// Validate tilemapresource.xml
	xmlBytes, err := readBytesFromZipFile(requiredRoot["tilemapresource.xml"], 2*1024*1024)
	if err != nil {
		res, vErr := validateFailure(filePath, datasetID, "tilemapresource_read", fmt.Sprintf("Could not read tilemapresource.xml: %v", err), err)
		return res, nil, vErr
	}
	var tmr tileMapResourceXML
	if err := xml.Unmarshal(xmlBytes, &tmr); err != nil {
		res, vErr := validateFailure(filePath, datasetID, "tilemapresource_xml", fmt.Sprintf("Invalid XML in tilemapresource.xml: %v", err), err)
		return res, nil, vErr
	}
	if !strings.EqualFold(strings.TrimSpace(tmr.SRS), "EPSG:3857") {
		res, vErr := validateFailure(filePath, datasetID, "tilemapresource_srs", fmt.Sprintf("tilemapresource.xml SRS must be EPSG:3857, got %q", tmr.SRS), nil)
		return res, nil, vErr
	}
	if tmr.TileFormat.Width != 256 || tmr.TileFormat.Height != 256 || !strings.EqualFold(tmr.TileFormat.Extension, "png") {
		res, vErr := validateFailure(filePath, datasetID, "tilemapresource_format", "tilemapresource.xml TileFormat must be 256x256 png", nil)
		return res, nil, vErr
	}

	// Validate leaflet.html and index.html are non-empty
	for _, htmlName := range []string{"leaflet.html", "index.html"} {
		b, hErr := readBytesFromZipFile(requiredRoot[htmlName], 2*1024*1024)
		if hErr != nil || len(strings.TrimSpace(string(b))) == 0 {
			res, vErr := validateFailure(filePath, datasetID, htmlName+"_empty", fmt.Sprintf("%s is missing or empty", htmlName), hErr)
			return res, nil, vErr
		}
	}

	if len(tiles) == 0 {
		res, vErr := validateFailure(filePath, datasetID, "zero_tiles", "Archive contains zero PNG tiles", nil)
		return res, nil, vErr
	}

	actualMinZ, actualMaxZ := tiles[0].z, tiles[0].z
	for idx, t := range tiles {
		if t.z < metaMinZ || t.z > metaMaxZ {
			res, vErr := validateFailure(filePath, datasetID, "tile_zoom_mismatch", fmt.Sprintf("Tile %s zoom %d outside metadata minzoom..maxzoom (%d..%d)", t.file.Name, t.z, metaMinZ, metaMaxZ), nil)
			return res, nil, vErr
		}
		if t.z < actualMinZ {
			actualMinZ = t.z
		}
		if t.z > actualMaxZ {
			actualMaxZ = t.z
		}

		rc, rErr := t.file.Open()
		if rErr != nil {
			res, vErr := validateFailure(filePath, datasetID, "tile_open", fmt.Sprintf("Cannot open tile %s: %v", t.file.Name, rErr), rErr)
			return res, nil, vErr
		}
		if idx < 16 {
			img, imgFmt, decErr := image.Decode(rc)
			_ = rc.Close()
			if decErr != nil || imgFmt != "png" {
				res, vErr := validateFailure(filePath, datasetID, "tile_png_decode", fmt.Sprintf("Tile %s is not a valid PNG: %v", t.file.Name, decErr), decErr)
				return res, nil, vErr
			}
			b := img.Bounds()
			if b.Dx() != 256 || b.Dy() != 256 {
				res, vErr := validateFailure(filePath, datasetID, "tile_dimensions", fmt.Sprintf("Tile %s must be 256x256, got %dx%d", t.file.Name, b.Dx(), b.Dy()), nil)
				return res, nil, vErr
			}
		} else {
			cfg, imgFmt, decErr := image.DecodeConfig(rc)
			_ = rc.Close()
			if decErr != nil || imgFmt != "png" {
				res, vErr := validateFailure(filePath, datasetID, "tile_png_header", fmt.Sprintf("Tile %s is not a valid PNG: %v", t.file.Name, decErr), decErr)
				return res, nil, vErr
			}
			if cfg.Width != 256 || cfg.Height != 256 {
				res, vErr := validateFailure(filePath, datasetID, "tile_dimensions", fmt.Sprintf("Tile %s must be 256x256, got %dx%d", t.file.Name, cfg.Width, cfg.Height), nil)
				return res, nil, vErr
			}
		}
	}

	insp := &CustomLocalTilesInspection{
		TileCount: len(tiles),
		MinZoom:   actualMinZ,
		MaxZoom:   actualMaxZ,
		Bounds:    bounds,
	}
	res := &ValidationResult{
		Valid:    true,
		Format:   "custom_local_tiles",
		FilePath: filePath,
		Details:  fmt.Sprintf("Valid Custom Local Tiles package: %d PNG tiles (z%d-z%d)", len(tiles), actualMinZ, actualMaxZ),
	}
	return res, insp, nil
}

func readBytesFromZipFile(f *zip.File, maxBytes int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxBytes))
}

func readJSONFromZipFile(f *zip.File) (map[string]interface{}, error) {
	b, err := readBytesFromZipFile(f, 4*1024*1024)
	if err != nil {
		return nil, err
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func parseBounds4(raw interface{}) ([4]float64, bool) {
	var out [4]float64
	arr, ok := raw.([]interface{})
	if !ok || len(arr) != 4 {
		return out, false
	}
	for i, item := range arr {
		v, ok := item.(float64)
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			return out, false
		}
		out[i] = v
	}
	if out[0] < -180 || out[2] > 180 || out[0] > out[2] {
		return out, false
	}
	if out[1] < -90 || out[3] > 90 || out[1] > out[3] {
		return out, false
	}
	return out, true
}

func parseJSONInt(raw interface{}) (int, bool) {
	switch v := raw.(type) {
	case float64:
		return int(v), true
	case int:
		return v, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return n, err == nil
	default:
		return 0, false
	}
}
