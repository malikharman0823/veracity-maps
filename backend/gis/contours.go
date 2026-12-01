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
