package gis

import (
	"context"
	"fmt"
)

// TerrainHillshadeParams configures hillshade generation across GDAL, WhiteboxTools, or RichDEM.
type TerrainHillshadeParams struct {
	Engine            string  `json:"engine"`
	Algorithm         string  `json:"algorithm"`
	Azimuth           float64 `json:"azimuth"`
	Altitude          float64 `json:"altitude"`
	ZFactor           float64 `json:"z_factor"`
	Scale             float64 `json:"scale"`
	Multidirectional  bool    `json:"multidirectional"`
	ComputeEdges      bool    `json:"compute_edges"`
	OutputResolution  float64 `json:"output_resolution"`
	Brightness        float64 `json:"brightness"`
	Contrast          float64 `json:"contrast"`
	TransparentNoData bool    `json:"transparent_nodata"`
}

// TerrainHillshadeResult returns metadata and output file paths for a generated hillshade.
type TerrainHillshadeResult struct {
	Success          bool                 `json:"success"`
	Error            string               `json:"error,omitempty"`
	Inspection       *DEMInspectionResult `json:"inspection,omitempty"`
	Engine           string               `json:"engine"`
	Algorithm        string               `json:"algorithm"`
	Width            int                  `json:"width"`
	Height           int                  `json:"height"`
	CRS              string               `json:"crs"`
	Bounds           []float64            `json:"bounds"`
	EffectiveZFactor float64              `json:"effective_z_factor"`
	GeoTIFFPath      string               `json:"geotiff_path"`
	PNGPath          string               `json:"png_path"`
}

// GenerateTerrainHillshade executes strict DEM validation and hillshade computation.
func GenerateTerrainHillshade(ctx context.Context, srcPath, outGeoTIFF, outPNG string, params TerrainHillshadeParams) (*TerrainHillshadeResult, error) {
	if params.Engine == "" {
		params.Engine = "gdal"
	}
	if params.Algorithm == "" {
		params.Algorithm = "horn"
	}
	if params.Azimuth <= 0 || params.Azimuth > 360 {
		params.Azimuth = 315.0
	}
	if params.Altitude <= 0 || params.Altitude > 90 {
		params.Altitude = 45.0
	}
	if params.ZFactor <= 0 {
		params.ZFactor = 1.0
	}
	if params.Scale <= 0 {
		params.Scale = 1.0
	}
	if params.Contrast <= 0 {
		params.Contrast = 1.0
	}

	payload := map[string]interface{}{
		"raster_path":         srcPath,
		"output_geotiff_path": outGeoTIFF,
		"output_png_path":     outPNG,
		"engine":              params.Engine,
		"algorithm":           params.Algorithm,
		"azimuth":             params.Azimuth,
		"altitude":            params.Altitude,
		"z_factor":            params.ZFactor,
		"scale":               params.Scale,
		"multidirectional":    params.Multidirectional,
		"compute_edges":       params.ComputeEdges,
		"output_resolution":   params.OutputResolution,
		"brightness":          params.Brightness,
		"contrast":            params.Contrast,
		"transparent_nodata":  params.TransparentNoData,
	}

	var res TerrainHillshadeResult
	if err := RunTerrainCommand(ctx, "hillshade", payload, &res); err != nil {
		return nil, err
	}
	if !res.Success {
		if res.Inspection != nil && !res.Inspection.ValidDEM {
			return nil, &TerrainValidationError{
				Code:    "INVALID_DEM_RASTER",
				Message: res.Error,
				Field:   "raster_dataset_id",
			}
		}
		return nil, fmt.Errorf("%s", res.Error)
	}
	return &res, nil
}
