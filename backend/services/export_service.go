package services

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

type ExportService struct {
	repo             *repository.SessionRepository
	storage          *storage.StorageManager
	progress         *ExportProgressManager
	gisService       *GISService
	baseLayerService *BaseLayerService
}

func NewExportService(repo *repository.SessionRepository, sm *storage.StorageManager) *ExportService {
	return &ExportService{
		repo:     repo,
		storage:  sm,
		progress: NewExportProgressManager(),
	}
}

// SetGISService connects GISService so exports include workspace vector layers, styles, and MVT tiles.
func (s *ExportService) SetGISService(gs *GISService) {
	s.gisService = gs
}

// SetBaseLayerService connects BaseLayerService so exports include workspace base layer configs and local tiles.
func (s *ExportService) SetBaseLayerService(bls *BaseLayerService) {
	s.baseLayerService = bls
}

// ProgressManager returns the progress manager instance.
func (s *ExportService) ProgressManager() *ExportProgressManager {
	if s.progress == nil {
		s.progress = NewExportProgressManager()
	}
	return s.progress
}

// GetProgress returns the live progress snapshot for an export.
func (s *ExportService) GetProgress(datasetID string) *ExportProgress {
	return s.ProgressManager().GetProgress(datasetID)
}

// CancelExport cancels an active export job.
func (s *ExportService) CancelExport(datasetID string) bool {
	return s.ProgressManager().CancelExport(datasetID)
}

// StorageManager exposes the underlying StorageManager for direct export file lookup.
func (s *ExportService) StorageManager() *storage.StorageManager {
	return s.storage
}

func safeStem(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if base == "" {
		base = name
	}
	reg := regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	clean := reg.ReplaceAllString(base, "_")
	clean = strings.Trim(clean, "._-")
	if len(clean) > 80 {
		clean = clean[:80]
	}
	if clean == "" {
		return "map_project"
	}
	return clean
}

// resolveExportRasterPath selects the active renderable raster for export (enhanced, transparent, display PNG, or original)
// without modifying dataset.StoragePath.
func (s *ExportService) resolveExportRasterPath(dataset *models.Dataset) string {
	if dataset == nil {
		return ""
	}
	datasetDir := resolveDatasetDirectory(s.storage, dataset)
	processedDir := filepath.Join(datasetDir, "processed")

	transparentPNG := filepath.Join(processedDir, "processed_transparent.png")
	enhancedPNG := filepath.Join(processedDir, "enhanced.png")
	displayPNG := filepath.Join(processedDir, "display.png")
	mbtilesPreview := filepath.Join(processedDir, "mbtiles_preview.png")

	useTransparent := false
	useEnhanced := false
	if dataset.ExtractedMetadata != nil {
		if bg, ok := dataset.ExtractedMetadata["background_removal"].(map[string]interface{}); ok {
			if enabled, _ := bg["enabled"].(bool); enabled {
				useTransparent = true
			}
		}
		if enhMap, ok := dataset.ExtractedMetadata["enhancement"].(map[string]interface{}); ok {
			en, _ := enhMap["enabled"].(bool)
			av, _ := enhMap["active_variant"].(string)
			if en && av != "original" {
				useEnhanced = true
			}
		} else if enhState, ok := dataset.ExtractedMetadata["enhancement"].(*models.EnhancementState); ok && enhState != nil {
			if enhState.Enabled && enhState.ActiveVariant != "original" {
				useEnhanced = true
			}
		}
	}

	if useTransparent && fileExists(transparentPNG) {
		return transparentPNG
	}
	if useEnhanced && fileExists(enhancedPNG) {
		return enhancedPNG
	}

	storageExt := strings.ToLower(filepath.Ext(dataset.StoragePath))
	if storageExt == ".tif" || storageExt == ".tiff" {
		if !fileExists(displayPNG) && fileExists(dataset.StoragePath) {
			_ = gis.ConvertRasterToDisplayPNG(dataset.StoragePath, displayPNG)
		}
		if fileExists(displayPNG) {
			return displayPNG
		}
	}
	if storageExt == ".mbtiles" && fileExists(mbtilesPreview) {
		return mbtilesPreview
	}
	if fileExists(dataset.StoragePath) {
		return dataset.StoragePath
	}
	if dataset.ProcessedPath != "" && fileExists(dataset.ProcessedPath) {
		return dataset.ProcessedPath
	}
	return dataset.StoragePath
}

// GenerateExport creates a Custom_Local_Tiles.zip export artifact.
// Only "custom_local_tiles" is supported.
func (s *ExportService) GenerateExport(sessionID, datasetID, format string) (string, string, error) {
	dataset, err := s.repo.GetDataset(sessionID, datasetID)
	if err != nil {
		return "", "", err
	}
	if dataset.IsOverlaySource() {
		return "", "", repository.ErrDatasetNotFound
	}

	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "custom_local_tiles"
	}
	if format != "custom_local_tiles" {
		return "", "", fmt.Errorf("INVALID_EXPORT_FORMAT: Export format %q is not supported; only custom_local_tiles is supported", format)
	}

	var zoomCfg *ZoomConfiguration
	if dataset.ExtractedMetadata != nil {
		var izPtr, minZPtr, maxZPtr *int
		if iz := int(getDim(dataset.ExtractedMetadata["initial_zoom"])); iz > 0 {
			izPtr = &iz
		}
		if _, hasMin := dataset.ExtractedMetadata["minzoom"]; hasMin {
			mz := int(getDim(dataset.ExtractedMetadata["minzoom"]))
			minZPtr = &mz
		}
		if _, hasMax := dataset.ExtractedMetadata["maxzoom"]; hasMax {
			mz := int(getDim(dataset.ExtractedMetadata["maxzoom"]))
			maxZPtr = &mz
		}
		preset, _ := dataset.ExtractedMetadata["zoom_preset"].(string)
		if izPtr != nil || minZPtr != nil || maxZPtr != nil || preset != "" {
			zoomCfg = &ZoomConfiguration{
				InitialZoom: izPtr,
				MinZoom:     minZPtr,
				MaxZoom:     maxZPtr,
				Preset:      preset,
			}
		}
	}
	opts := DefaultSelectiveExportOptions()
	opts.ZoomConfig = zoomCfg

	return s.GenerateCustomLocalTilesExport(sessionID, datasetID, SelectiveExportParams{
		Format:  "custom_local_tiles",
		Options: opts,
	})
}

// MapLibreStyle defines a MapLibre GL JS Style Specification (version 8) document.
type MapLibreStyle struct {
	Version  int                      `json:"version"`
	Name     string                   `json:"name"`
	Metadata map[string]interface{}   `json:"metadata,omitempty"`
	Sources  map[string]interface{}   `json:"sources"`
	Layers   []map[string]interface{} `json:"layers"`
}

func extractDatasetBounds(dataset *models.Dataset) []float64 {
	if dataset == nil {
		return nil
	}
	if dataset.ExtractedMetadata != nil {
		if b, ok := dataset.ExtractedMetadata["bounds"].(map[string]float64); ok {
			if norm, err := gis.NormalizeBounds(b); err == nil && len(norm) == 4 {
				return norm
			}
		}
		if bMap, ok := dataset.ExtractedMetadata["bounds"].(map[string]interface{}); ok {
			m := make(map[string]float64)
			for k, v := range bMap {
				m[k] = getDim(v)
			}
			if norm, err := gis.NormalizeBounds(m); err == nil && len(norm) == 4 {
				return norm
			}
		}
		if bList, ok := dataset.ExtractedMetadata["bounds"].([]float64); ok && len(bList) == 4 {
			return bList
		}
		if bList, ok := dataset.ExtractedMetadata["bounds"].([]interface{}); ok && len(bList) == 4 {
			res := make([]float64, 0, 4)
			for _, item := range bList {
				res = append(res, getDim(item))
			}
			if len(res) == 4 && res[2] > res[0] && res[3] > res[1] {
				return res
			}
		}
	}
	if dataset.MapLayer != nil {
		if bList, ok := dataset.MapLayer["bounds"].([]float64); ok && len(bList) == 4 {
			return bList
		}
		if bList, ok := dataset.MapLayer["bounds"].([]interface{}); ok && len(bList) == 4 {
			res := make([]float64, 0, 4)
			for _, item := range bList {
				res = append(res, getDim(item))
			}
			if len(res) == 4 && res[2] > res[0] && res[3] > res[1] {
				return res
			}
		}
		if b, ok := dataset.MapLayer["bounds"].(map[string]float64); ok {
			if norm, err := gis.NormalizeBounds(b); err == nil && len(norm) == 4 {
				return norm
			}
		}
		if bMap, ok := dataset.MapLayer["bounds"].(map[string]interface{}); ok {
			m := make(map[string]float64)
			for k, v := range bMap {
				m[k] = getDim(v)
			}
			if norm, err := gis.NormalizeBounds(m); err == nil && len(norm) == 4 {
				return norm
			}
		}
	}
	return nil
}

type ViewscapeViewerParams struct {
	Title            string
	Bounds           []float64
	RasterMinZoom    int
	RasterMaxZoom    int
	InitialZoom      int
	MinZoom          int
	MaxZoom          int
	Preset           string
	Opacity          float64
	ControlPoints    []*models.ControlPoint
	IconPoints       []*models.IconPoint
	BundledIconPaths map[string]string
}

var PresetToZoom = map[string]int{
	"house":          21,
	"building":       20,
	"street":         19,
	"neighborhood":   18,
	"local":          17,
	"district":       16,
	"city":           15,
	"large_city":     14,
	"regional":       13,
	"wide_regional":  12,
	"state":          11,
	"large_regional": 10,
	"country":        5,
	"world":          1,
}

var ZoomLevelDescriptions = map[int]string{
	21: "House level",
	20: "Building level",
	19: "Street level",
	18: "Neighborhood level",
	17: "Local area",
	16: "District level",
	15: "City level",
	14: "Large city area",
	13: "Regional level",
	12: "Wide regional view",
	11: "State-level overview",
	10: "Large regional overview",
	5:  "Country-level overview",
	1:  "World overview",
}
