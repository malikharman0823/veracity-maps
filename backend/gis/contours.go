package gis

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/malikharman0823/veracity-maps/models"
)

// TerrainContoursParams configures DEM contour extraction via GDAL or WhiteboxTools.
type TerrainContoursParams struct {
	Engine         string   `json:"engine"`
	Interval       float64  `json:"interval"`
	BaseContour    float64  `json:"base_contour"`
	MinElevation   *float64 `json:"min_elevation,omitempty"`
	MaxElevation   *float64 `json:"max_elevation,omitempty"`
	IndexInterval  float64  `json:"index_interval"`
	Smooth         bool     `json:"smooth"`
	OutputFormat   string   `json:"output_format"`
	ElevationField string   `json:"elevation_field"`
	IsEstimated    bool     `json:"is_estimated"`
}

// TerrainContoursResult returns generated GeoPackage/GeoJSON paths and vector LineString features.
type TerrainContoursResult struct {
	Success        bool                 `json:"success"`
	Error          string               `json:"error,omitempty"`
	Inspection     *DEMInspectionResult `json:"inspection,omitempty"`
	Engine         string               `json:"engine"`
	CRS            string               `json:"crs"`
	ElevationUnits string               `json:"elevation_units"`
	Interval       float64              `json:"interval"`
	IndexInterval  float64              `json:"index_interval"`
	BaseContour    float64              `json:"base_contour"`
	ElevationField string               `json:"elevation_field"`
	FeatureCount   int                  `json:"feature_count"`
	IndexCount     int                  `json:"index_count"`
	GPKGPath       string               `json:"gpkg_path"`
	GeoJSONPath    string               `json:"geojson_path"`
	Features       []struct {
		Geometry   map[string]interface{} `json:"geometry"`
		Properties map[string]interface{} `json:"properties"`
	} `json:"features"`
}

// GenerateTerrainContours extracts elevation contour LineStrings from a validated DEM raster.
func GenerateTerrainContours(ctx context.Context, srcPath, outGPKG, outGeoJSON string, params TerrainContoursParams) (*TerrainContoursResult, []OverlayFeatureItem, error) {
	if params.Engine == "" {
		params.Engine = "gdal"
	}
	if params.Interval <= 0 {
		params.Interval = 5.0
	}
	if params.ElevationField == "" {
		params.ElevationField = "elevation"
	}

	payload := map[string]interface{}{
		"raster_path":         srcPath,
		"output_gpkg_path":    outGPKG,
		"output_geojson_path": outGeoJSON,
		"engine":              params.Engine,
		"interval":            params.Interval,
		"base_contour":        params.BaseContour,
		"index_interval":      params.IndexInterval,
		"smooth":              params.Smooth,
		"elevation_field":     params.ElevationField,
		"is_estimated":        params.IsEstimated,
	}
	if params.MinElevation != nil {
		payload["min_elevation"] = *params.MinElevation
	}
	if params.MaxElevation != nil {
		payload["max_elevation"] = *params.MaxElevation
	}

	var res TerrainContoursResult
	if err := RunTerrainCommand(ctx, "contours", payload, &res); err != nil {
		return nil, nil, err
	}
	if !res.Success {
		if res.Inspection != nil && !res.Inspection.ValidDEM {
			return nil, nil, &TerrainValidationError{
				Code:    "INVALID_DEM_RASTER",
				Message: res.Error,
				Field:   "raster_dataset_id",
			}
		}
		return nil, nil, fmt.Errorf("%s", res.Error)
	}

	items := make([]OverlayFeatureItem, 0, len(res.Features))
	for _, f := range res.Features {
		geomType, _ := f.Geometry["type"].(string)
		rawCoords, _ := json.Marshal(f.Geometry["coordinates"])
		items = append(items, OverlayFeatureItem{
			Geometry: models.GeoJSONGeometry{
				Type:        geomType,
				Coordinates: rawCoords,
			},
			Properties: f.Properties,
		})
	}
	return &res, items, nil
}

// TerrainSlopeParams configures classified polygonized slope extraction from a validated DEM.
type TerrainSlopeParams struct {
	Engine               string    `json:"engine"`
	Units                string    `json:"units"`
	ClassificationRanges []float64 `json:"classification_ranges,omitempty"`
	ColorRamp            []string  `json:"color_ramp,omitempty"`
	SimplifyTolerance    float64   `json:"simplify_tolerance,omitempty"`
	IsEstimated          bool      `json:"is_estimated"`
}

// TerrainAspectParams configures classified polygonized aspect extraction from a validated DEM.
type TerrainAspectParams struct {
	Engine            string  `json:"engine"`
	SimplifyTolerance float64 `json:"simplify_tolerance,omitempty"`
	IsEstimated       bool    `json:"is_estimated"`
}

// TerrainDerivativeVectorResult holds GeoTIFF + polygonized GeoJSON results for slope or aspect.
type TerrainDerivativeVectorResult struct {
	Success      bool                 `json:"success"`
	Error        string               `json:"error,omitempty"`
	Inspection   *DEMInspectionResult `json:"inspection,omitempty"`
	Engine       string               `json:"engine"`
	CRS          string               `json:"crs"`
	Units        string               `json:"units,omitempty"`
	FeatureCount int                  `json:"feature_count"`
	GeoTIFFPath  string               `json:"geotiff_path"`
	GeoJSONPath  string               `json:"geojson_path"`
	Features     []struct {
		Geometry   map[string]interface{} `json:"geometry"`
		Properties map[string]interface{} `json:"properties"`
	} `json:"features"`
}

func runTerrainDerivativeVector(ctx context.Context, op string, payload map[string]interface{}) (*TerrainDerivativeVectorResult, []OverlayFeatureItem, error) {
	var res TerrainDerivativeVectorResult
	if err := RunTerrainCommand(ctx, op, payload, &res); err != nil {
		return nil, nil, err
	}
	if !res.Success {
		if res.Inspection != nil && !res.Inspection.ValidDEM {
			return nil, nil, &TerrainValidationError{
				Code:    "INVALID_DEM_RASTER",
				Message: res.Error,
				Field:   "raster_dataset_id",
			}
		}
		return nil, nil, fmt.Errorf("%s", res.Error)
	}
	items := make([]OverlayFeatureItem, 0, len(res.Features))
	for _, f := range res.Features {
		geomType, _ := f.Geometry["type"].(string)
		rawCoords, _ := json.Marshal(f.Geometry["coordinates"])
		items = append(items, OverlayFeatureItem{
			Geometry: models.GeoJSONGeometry{
				Type:        geomType,
				Coordinates: rawCoords,
			},
			Properties: f.Properties,
		})
	}
	return &res, items, nil
}

// GenerateTerrainSlope computes slope GeoTIFF and simplified polygonized GeoJSON zones from a DEM.
func GenerateTerrainSlope(ctx context.Context, srcPath, outGeoTIFF, outGeoJSON string, params TerrainSlopeParams) (*TerrainDerivativeVectorResult, []OverlayFeatureItem, error) {
	if params.Engine == "" {
		params.Engine = "gdal"
	}
	if params.Units == "" {
		params.Units = "degrees"
	}
	payload := map[string]interface{}{
		"raster_path":         srcPath,
		"output_geotiff_path": outGeoTIFF,
		"output_geojson_path": outGeoJSON,
		"engine":              params.Engine,
		"units":               params.Units,
		"simplify_tolerance":  params.SimplifyTolerance,
		"is_estimated":        params.IsEstimated,
	}
	if len(params.ClassificationRanges) >= 2 {
		payload["classification_ranges"] = params.ClassificationRanges
	}
	if len(params.ColorRamp) > 0 {
		payload["color_ramp"] = params.ColorRamp
	}
	return runTerrainDerivativeVector(ctx, "slope", payload)
}

// GenerateTerrainAspect computes aspect GeoTIFF and simplified polygonized GeoJSON zones from a DEM.
func GenerateTerrainAspect(ctx context.Context, srcPath, outGeoTIFF, outGeoJSON string, params TerrainAspectParams) (*TerrainDerivativeVectorResult, []OverlayFeatureItem, error) {
	if params.Engine == "" {
		params.Engine = "gdal"
	}
	payload := map[string]interface{}{
		"raster_path":         srcPath,
		"output_geotiff_path": outGeoTIFF,
		"output_geojson_path": outGeoJSON,
		"engine":              params.Engine,
		"simplify_tolerance":  params.SimplifyTolerance,
		"is_estimated":        params.IsEstimated,
	}
	return runTerrainDerivativeVector(ctx, "aspect", payload)
}
