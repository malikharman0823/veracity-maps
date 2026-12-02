package services

import (
	"fmt"
	"strings"
)

// ZoomConfiguration controls initial, min, and max camera zoom levels and preset in exported projects.
type ZoomConfiguration struct {
	InitialZoom *int   `json:"initial_zoom,omitempty"`
	MinZoom     *int   `json:"min_zoom,omitempty"`
	MaxZoom     *int   `json:"max_zoom,omitempty"`
	Preset      string `json:"preset,omitempty"`
}

// SelectiveExportOptions controls what supporting assets and metadata are included in a project .zip package.
type SelectiveExportOptions struct {
	IncludeBuildingConfig   bool                     `json:"include_building_configuration"`
	IncludeControlPoints    bool                     `json:"include_control_points"`
	IncludeIcons            bool                     `json:"include_icons"`
	IncludeLayerStyles      bool                     `json:"include_layer_styles"`
	IncludeOriginalRasters  bool                     `json:"include_original_rasters"`
	IncludeProcessedRasters bool                     `json:"include_processed_rasters"`
	IncludeBaseMapSettings  bool                     `json:"include_base_map_settings"`
	IncludeProjectMetadata  bool                     `json:"include_project_metadata"`
	ZoomConfig              *ZoomConfiguration       `json:"zoom_config,omitempty"`
	TileSize                int                      `json:"tile_size,omitempty"`
	RasterFormat            string                   `json:"raster_format,omitempty"`
	ImageQuality            int                      `json:"image_quality,omitempty"`
	BaseLayerSources        []map[string]interface{} `json:"base_layer_sources,omitempty"`
}

// DefaultSelectiveExportOptions returns defaults for MBTiles-backed project .zip exports.
func DefaultSelectiveExportOptions() *SelectiveExportOptions {
	return &SelectiveExportOptions{
		IncludeBuildingConfig:   true,
		IncludeControlPoints:    true,
		IncludeIcons:            true,
		IncludeLayerStyles:      true,
		IncludeOriginalRasters:  true,
		IncludeProcessedRasters: true,
		IncludeBaseMapSettings:  true,
		IncludeProjectMetadata:  true,
		ZoomConfig:              nil,
		TileSize:                256,
		RasterFormat:            "png",
		ImageQuality:            85,
	}
}

// SelectiveExportParams specifies the requested scope and options.
type SelectiveExportParams struct {
	Format      string
	ProjectName string
	WorkspaceID string
	BuildingIDs []string
	FloorIDs    []string
	LayerIDs    []string
	Options     *SelectiveExportOptions
}

// LayerAssetRefs tracks non-duplicated archive paths for each exported layer.
type LayerAssetRefs struct {
	MBTiles       string `json:"mbtiles,omitempty"`
	Original      string `json:"original,omitempty"`
	Enhanced      string `json:"enhanced,omitempty"`
	Processed     string `json:"processed,omitempty"`
	MainRaster    string `json:"main_raster,omitempty"`
	WorldFile     string `json:"world_file,omitempty"`
	Vectors       string `json:"vectors,omitempty"`
	SourceVectors string `json:"source_vectors,omitempty"`
	Annotations   string `json:"annotations,omitempty"`
}

// ExportManifest defines the top-level manifest.json schema (MapTiler-compatible v1.0 / v3.0.0 project package).
type ExportManifest struct {
	Format             string                   `json:"format"`
	SchemaVersion      string                   `json:"schema_version"`
	Application        string                   `json:"application"`
	ApplicationVersion string                   `json:"application_version"`
	FormatVersion      string                   `json:"format_version"`
	FormatName         string                   `json:"format_name"`
	Generator          string                   `json:"generator"`
	ExportTimestamp    string                   `json:"export_timestamp"`
	ProjectID          string                   `json:"project_id"`
	ProjectName        string                   `json:"project_name"`
	PrimaryDatasetID   string                   `json:"primary_dataset_id"`
	ProjectMBTiles     string                   `json:"project_mbtiles"`
	CustomLocalTiles   string                   `json:"custom_local_tiles,omitempty"`
	MainRaster         string                   `json:"main_raster,omitempty"`
	LayerMBTiles       map[string]string        `json:"layer_mbtiles,omitempty"`
	CRS                string                   `json:"crs,omitempty"`
	Bounds             []float64                `json:"bounds,omitempty"`
	Center             []float64                `json:"center,omitempty"`
	ZoomConfiguration  map[string]interface{}   `json:"zoom_configuration,omitempty"`
	Datasets           []map[string]interface{} `json:"datasets,omitempty"`
	Layers             []map[string]interface{} `json:"layers,omitempty"`
	Buildings          []map[string]interface{} `json:"buildings,omitempty"`
	Assets             map[string]string        `json:"assets,omitempty"`
	Project            map[string]interface{}   `json:"project,omitempty"`
	SelectedBuildings  []string                 `json:"selected_buildings"`
	SelectedFloors     []string                 `json:"selected_floors"`
	SelectedLayers     []string                 `json:"selected_layers"`
	IncludedOptions    *SelectiveExportOptions  `json:"included_options"`
	Resources          []string                 `json:"resources"`
}

// GenerateSelectiveExport creates either a standalone SQLite .mbtiles archive or a structured
// MBTiles-backed .zip project package containing selected buildings, floors, layers, vectors, and metadata.
func (s *ExportService) GenerateSelectiveExport(sessionID, primaryDatasetID string, params SelectiveExportParams) (string, string, error) {
	primaryDs, err := s.repo.GetDataset(sessionID, primaryDatasetID)
	if err != nil || primaryDs == nil || primaryDs.IsOverlaySource() {
		return "", "", fmt.Errorf("DATASET_NOT_FOUND: Primary dataset not found: %w", err)
	}

	normFormat := strings.ToLower(strings.TrimSpace(params.Format))
	if normFormat == "" {
		normFormat = "custom_local_tiles"
	}
	if normFormat != "custom_local_tiles" {
		return "", "", fmt.Errorf("INVALID_EXPORT_FORMAT: Export format %q is not supported; only custom_local_tiles is supported", params.Format)
	}

	params.Format = "custom_local_tiles"
	return s.GenerateCustomLocalTilesExport(sessionID, primaryDatasetID, params)
}
