package terrain

import (
	"strings"

	"github.com/malikharman0823/veracity-maps/models"
)

// InspectRequest requests DEM inspection, AI classification, and quality assessment.
type InspectRequest struct {
	RasterDatasetID    string `json:"raster_dataset_id"`
	LayerID            string `json:"layer_id,omitempty"`
	MapID              string `json:"map_id,omitempty"`
	ElevationDatasetID string `json:"elevation_dataset_id,omitempty"`
	OverlappingCount   int    `json:"overlapping_count,omitempty"`
}

func (r *InspectRequest) Validate() error {
	if strings.TrimSpace(r.RasterDatasetID) == "" && strings.TrimSpace(r.LayerID) == "" {
		return models.NewValidationError("MISSING_RASTER_DATASET", "raster_dataset_id or layer_id is required", "raster_dataset_id")
	}
	return nil
}

// ReconstructRequest requests elevation surface reconstruction from a Map Layer (PNG/JPG/GeoTIFF).
type ReconstructRequest struct {
	MapID                 string   `json:"map_id"`
	RasterDatasetID       string   `json:"raster_dataset_id"`
	LayerID               string   `json:"layer_id,omitempty"`
	Mode                  string   `json:"mode,omitempty"`
	ElevationDatasetID    string   `json:"elevation_dataset_id,omitempty"`
	InputDatasetIDs       []string `json:"input_dataset_ids,omitempty"`
	ReferenceMinElevation *float64 `json:"reference_min_elevation,omitempty"`
	ReferenceMaxElevation *float64 `json:"reference_max_elevation,omitempty"`
}

func (r *ReconstructRequest) Validate() error {
	if strings.TrimSpace(r.RasterDatasetID) == "" && strings.TrimSpace(r.LayerID) == "" {
		return models.NewValidationError("MISSING_RASTER_DATASET", "raster_dataset_id or layer_id is required", "raster_dataset_id")
	}
	if strings.TrimSpace(r.Mode) == "" {
		r.Mode = "auto"
	}
	return nil
}

// HillshadeRequest defines parameters for DEM or reconstructed-image hillshade generation.
type HillshadeRequest struct {
	MapID                 string   `json:"map_id"`
	RasterDatasetID       string   `json:"raster_dataset_id"`
	LayerID               string   `json:"layer_id,omitempty"`
	Mode                  string   `json:"mode,omitempty"`
	ElevationDatasetID    string   `json:"elevation_dataset_id,omitempty"`
	InputDatasetIDs       []string `json:"input_dataset_ids,omitempty"`
	ReferenceMinElevation *float64 `json:"reference_min_elevation,omitempty"`
	ReferenceMaxElevation *float64 `json:"reference_max_elevation,omitempty"`
	Engine                string   `json:"engine"`
	Algorithm             string   `json:"algorithm"`
	Azimuth               float64  `json:"azimuth"`
	Altitude              float64  `json:"altitude"`
	ZFactor               float64  `json:"z_factor"`
	Scale                 float64  `json:"scale"`
	Multidirectional      bool     `json:"multidirectional"`
	ComputeEdges          *bool    `json:"compute_edges,omitempty"`
	OutputResolution      float64  `json:"output_resolution"`
	Brightness            float64  `json:"brightness"`
	Contrast              float64  `json:"contrast"`
	TransparentNoData     *bool    `json:"transparent_nodata,omitempty"`
	OutputName            string   `json:"output_name"`
	Sync                  bool     `json:"sync,omitempty"`
}

func (r *HillshadeRequest) Validate() error {
	if strings.TrimSpace(r.RasterDatasetID) == "" && strings.TrimSpace(r.LayerID) == "" {
		return models.NewValidationError("MISSING_RASTER_DATASET", "raster_dataset_id or layer_id is required", "raster_dataset_id")
	}
	if r.Engine == "" {
		r.Engine = "gdal"
	}
	if r.Algorithm == "" {
		r.Algorithm = "horn"
	}
	if r.Azimuth <= 0 || r.Azimuth > 360 {
		r.Azimuth = 315.0
	}
	if r.Altitude <= 0 || r.Altitude > 90 {
		r.Altitude = 45.0
	}
	if r.ZFactor <= 0 {
		r.ZFactor = 1.0
	}
	if r.Scale <= 0 {
		r.Scale = 1.0
	}
	if r.Contrast <= 0 {
		r.Contrast = 1.0
	}
	return nil
}

// ContoursRequest defines parameters for DEM or reconstructed-image contour line extraction.
type ContoursRequest struct {
	MapID                 string   `json:"map_id"`
	RasterDatasetID       string   `json:"raster_dataset_id"`
	LayerID               string   `json:"layer_id,omitempty"`
	Mode                  string   `json:"mode,omitempty"`
	ElevationDatasetID    string   `json:"elevation_dataset_id,omitempty"`
	InputDatasetIDs       []string `json:"input_dataset_ids,omitempty"`
	ReferenceMinElevation *float64 `json:"reference_min_elevation,omitempty"`
	ReferenceMaxElevation *float64 `json:"reference_max_elevation,omitempty"`
	Engine                string   `json:"engine"`
	Interval              float64  `json:"interval"`
	BaseContour           float64  `json:"base_contour"`
	MinElevation          *float64 `json:"min_elevation,omitempty"`
	MaxElevation          *float64 `json:"max_elevation,omitempty"`
	IndexInterval         float64  `json:"index_interval"`
	Smooth                bool     `json:"smooth"`
	OutputFormat          string   `json:"output_format"`
	ElevationField        string   `json:"elevation_field"`
	OutputName            string   `json:"output_name"`
	Sync                  bool     `json:"sync,omitempty"`
}

func (r *ContoursRequest) Validate() error {
	if strings.TrimSpace(r.RasterDatasetID) == "" && strings.TrimSpace(r.LayerID) == "" {
		return models.NewValidationError("MISSING_RASTER_DATASET", "raster_dataset_id or layer_id is required", "raster_dataset_id")
	}
	if r.Engine == "" {
		r.Engine = "gdal"
	}
	if r.Interval <= 0 {
		r.Interval = 5.0
	}
	if r.OutputFormat == "" {
		r.OutputFormat = "gpkg"
	}
	if strings.TrimSpace(r.ElevationField) == "" {
		r.ElevationField = "elevation"
	}
	return nil
}

type SlopeRequest struct {
	MapID                 string    `json:"map_id"`
	RasterDatasetID       string    `json:"raster_dataset_id"`
	LayerID               string    `json:"layer_id,omitempty"`
	Mode                  string    `json:"mode,omitempty"`
	ElevationDatasetID    string    `json:"elevation_dataset_id,omitempty"`
	InputDatasetIDs       []string  `json:"input_dataset_ids,omitempty"`
	ReferenceMinElevation *float64  `json:"reference_min_elevation,omitempty"`
	ReferenceMaxElevation *float64  `json:"reference_max_elevation,omitempty"`
	Engine                string    `json:"engine,omitempty"`
	Units                 string    `json:"units,omitempty"`
	ClassificationRanges  []float64 `json:"classification_ranges,omitempty"`
	ColorRamp             []string  `json:"color_ramp,omitempty"`
	SimplifyTolerance     float64   `json:"simplify_tolerance,omitempty"`
	OutputName            string    `json:"output_name,omitempty"`
	Sync                  bool      `json:"sync,omitempty"`
}

func (r *SlopeRequest) Validate() error {
	if strings.TrimSpace(r.RasterDatasetID) == "" && strings.TrimSpace(r.LayerID) == "" {
		return models.NewValidationError("MISSING_RASTER_DATASET", "raster_dataset_id or layer_id is required", "raster_dataset_id")
	}
	if r.Engine == "" {
		r.Engine = "gdal"
	}
	if r.Units == "" {
		r.Units = "degrees"
	}
	return nil
}

type AspectRequest struct {
	MapID                 string   `json:"map_id"`
	RasterDatasetID       string   `json:"raster_dataset_id"`
	LayerID               string   `json:"layer_id,omitempty"`
	Mode                  string   `json:"mode,omitempty"`
	ElevationDatasetID    string   `json:"elevation_dataset_id,omitempty"`
	InputDatasetIDs       []string `json:"input_dataset_ids,omitempty"`
	ReferenceMinElevation *float64 `json:"reference_min_elevation,omitempty"`
	ReferenceMaxElevation *float64 `json:"reference_max_elevation,omitempty"`
	Engine                string   `json:"engine,omitempty"`
	SimplifyTolerance     float64  `json:"simplify_tolerance,omitempty"`
	OutputName            string   `json:"output_name,omitempty"`
	Sync                  bool     `json:"sync,omitempty"`
}

func (r *AspectRequest) Validate() error {
	if strings.TrimSpace(r.RasterDatasetID) == "" && strings.TrimSpace(r.LayerID) == "" {
		return models.NewValidationError("MISSING_RASTER_DATASET", "raster_dataset_id or layer_id is required", "raster_dataset_id")
	}
	if r.Engine == "" {
		r.Engine = "gdal"
	}
	return nil
}
