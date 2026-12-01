package gis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// TerrainValidationError represents a user-facing validation failure (e.g., RGB image passed as DEM).
type TerrainValidationError struct {
	Code    string
	Message string
	Field   string
}

func (e *TerrainValidationError) Error() string {
	return e.Message
}

// DEMInspectionResult contains metadata and elevation statistics returned by GDAL/rasterio inspection.
type DEMInspectionResult struct {
	ValidDEM              bool                   `json:"valid_dem"`
	Classification        string                 `json:"classification"`
	TerrainClassification string                 `json:"terrain_classification,omitempty"`
	Confidence            float64                `json:"confidence"`
	Evidence              []string               `json:"evidence,omitempty"`
	Error                 string                 `json:"error,omitempty"`
	Driver                string                 `json:"driver,omitempty"`
	Width                 int                    `json:"width,omitempty"`
	Height                int                    `json:"height,omitempty"`
	BandCount             int                    `json:"band_count,omitempty"`
	DType                 string                 `json:"dtype,omitempty"`
	CRS                   string                 `json:"crs,omitempty"`
	HasCRS                bool                   `json:"has_crs"`
	IsGeographic          bool                   `json:"is_geographic"`
	IsProjected           bool                   `json:"is_projected"`
	Resolution            []float64              `json:"resolution,omitempty"`
	ResolutionMeters      []float64              `json:"resolution_meters,omitempty"`
	Bounds                []float64              `json:"bounds,omitempty"`
	NoData                *float64               `json:"nodata,omitempty"`
	NoDataRatio           float64                `json:"nodata_ratio"`
	ElevationUnits        string                 `json:"elevation_units,omitempty"`
	ElevationUnitsDetail  string                 `json:"elevation_units_detail,omitempty"`
	RecommendedZFactor    float64                `json:"recommended_z_factor,omitempty"`
	Statistics            map[string]interface{} `json:"statistics,omitempty"`
}

// TerrainQualityAssessment summarizes AI-assisted quality checks and warnings.
type TerrainQualityAssessment struct {
	Status     string                 `json:"status"`
	Confidence float64                `json:"confidence"`
	Warnings   []string               `json:"warnings"`
	Checks     map[string]interface{} `json:"checks,omitempty"`
}

// TerrainRecommendation holds AI-suggested parameters for hillshade and contours.
type TerrainRecommendation struct {
	ValidDEM              bool                   `json:"valid_dem"`
	Error                 string                 `json:"error,omitempty"`
	DEMClassification     string                 `json:"dem_classification,omitempty"`
	TerrainClassification string                 `json:"terrain_classification,omitempty"`
	Confidence            float64                `json:"confidence,omitempty"`
	Rationale             string                 `json:"rationale,omitempty"`
	Hillshade             map[string]interface{} `json:"hillshade,omitempty"`
	Contours              map[string]interface{} `json:"contours,omitempty"`
}

// TerrainInspectResponse combines inspection, quality, and AI recommendations.
type TerrainInspectResponse struct {
	Success         bool                      `json:"success"`
	Error           string                    `json:"error,omitempty"`
	Inspection      *DEMInspectionResult      `json:"inspection,omitempty"`
	Quality         *TerrainQualityAssessment `json:"quality,omitempty"`
	Recommendations *TerrainRecommendation    `json:"recommendations,omitempty"`
}

// TerrainEnginesResponse reports runtime engine availability (GDAL, WhiteboxTools, RichDEM).
type TerrainEnginesResponse struct {
	Success bool                   `json:"success"`
	Engines map[string]interface{} `json:"engines"`
}

func resolveTerrainScriptPath() string {
	return ResolveScriptPath(filepath.Join("terrain", "terrain_ops.py"))
}

// RunTerrainCommand executes backend/scripts/terrain/terrain_ops.py with a JSON payload file.
func RunTerrainCommand(ctx context.Context, cmdName string, payload interface{}, out interface{}) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	pyExe := ResolvePythonInterpreter()
	scriptPath := resolveTerrainScriptPath()
	if _, err := os.Stat(scriptPath); err != nil {
		return fmt.Errorf("terrain processing script not found at %s: %w", scriptPath, err)
	}

	tmpFile, err := os.CreateTemp("", "veracity-terrain-payload-*.json")
	if err != nil {
		return fmt.Errorf("failed creating terrain payload temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	rawPayload, err := json.Marshal(payload)
	if err != nil {
		tmpFile.Close()
		return err
	}
	if _, err := tmpFile.Write(rawPayload); err != nil {
		tmpFile.Close()
		return err
	}
	_ = tmpFile.Close()

	cmd := exec.CommandContext(runCtx, pyExe, scriptPath, cmdName, tmpPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errTxt := strings.TrimSpace(stderr.String())
		if errTxt == "" {
			errTxt = strings.TrimSpace(stdout.String())
		}
		return fmt.Errorf("terrain engine execution (%s) failed: %v %s", cmdName, err, errTxt)
	}

	rawOut := strings.TrimSpace(stdout.String())
	if rawOut == "" {
		return fmt.Errorf("terrain engine (%s) returned empty output", cmdName)
	}
	if err := json.Unmarshal([]byte(rawOut), out); err != nil {
		return fmt.Errorf("invalid JSON from terrain engine (%s): %w (%s)", cmdName, err, rawOut)
	}
	return nil
}

// GetTerrainEngines inspects available terrain processing engines (GDAL, WhiteboxTools, RichDEM).
func GetTerrainEngines(ctx context.Context) (*TerrainEnginesResponse, error) {
	var resp TerrainEnginesResponse
	if err := RunTerrainCommand(ctx, "engines", map[string]interface{}{}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// InspectDEMRaster validates and classifies a DEM/DTM raster and runs AI quality & parameter analysis.
func InspectDEMRaster(ctx context.Context, rasterPath string) (*TerrainInspectResponse, error) {
	var resp TerrainInspectResponse
	if err := RunTerrainCommand(ctx, "inspect", map[string]interface{}{"raster_path": rasterPath}, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// RecommendTerrainParameters computes AI parameter recommendations for a valid DEM raster.
func RecommendTerrainParameters(ctx context.Context, rasterPath string) (*TerrainInspectResponse, error) {
	var resp TerrainInspectResponse
	if err := RunTerrainCommand(ctx, "recommend", map[string]interface{}{"raster_path": rasterPath}, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, &TerrainValidationError{
			Code:    "INVALID_DEM_RASTER",
			Message: resp.Error,
			Field:   "raster_dataset_id",
		}
	}
	return &resp, nil
}

// ImageLayerInspectResult describes a PNG/JPG/JPEG/GeoTIFF Map Layer and its elevation classification (A/B/C/D).
type ImageLayerInspectResult struct {
	Success                bool                 `json:"success"`
	Error                  string               `json:"error,omitempty"`
	Driver                 string               `json:"driver,omitempty"`
	Width                  int                  `json:"width,omitempty"`
	Height                 int                  `json:"height,omitempty"`
	BandCount              int                  `json:"band_count,omitempty"`
	DType                  string               `json:"dtype,omitempty"`
	HasWorldFile           bool                 `json:"has_world_file"`
	WorldFile              string               `json:"world_file,omitempty"`
	IsGeoreferenced        bool                 `json:"is_georeferenced"`
	CRS                    string               `json:"crs,omitempty"`
	Bounds                 []float64            `json:"bounds,omitempty"`
	Resolution             []float64            `json:"resolution,omitempty"`
	NoDataRatio            float64              `json:"nodata_ratio"`
	ContentType            string               `json:"content_type,omitempty"`
	ContentNote            string               `json:"content_note,omitempty"`
	InputClass             string               `json:"input_class,omitempty"`
	InputClassLabel        string               `json:"input_class_label,omitempty"`
	HasAssociatedElevation bool                 `json:"has_associated_elevation"`
	RecommendedMode        string               `json:"recommended_mode,omitempty"`
	DEMInfo                *DEMInspectionResult `json:"dem_info,omitempty"`
	Limitations            []string             `json:"limitations,omitempty"`
}

// TerrainReconstructParams configures elevation surface reconstruction from PNG/JPG/GeoTIFF layers.
type TerrainReconstructParams struct {
	RasterPath            string    `json:"raster_path"`
	OutputDEMPath         string    `json:"output_dem_path"`
	Mode                  string    `json:"mode"`
	Bounds                []float64 `json:"bounds,omitempty"`
	CRS                   string    `json:"crs,omitempty"`
	ElevationDatasetPath  string    `json:"elevation_dataset_path,omitempty"`
	InputImagePaths       []string  `json:"input_image_paths,omitempty"`
	ReferenceMinElevation *float64  `json:"reference_min_elevation,omitempty"`
	ReferenceMaxElevation *float64  `json:"reference_max_elevation,omitempty"`
}

// TerrainReconstructResult returns reconstructed DEM GeoTIFF path, mode, accuracy category, and quality checks.
type TerrainReconstructResult struct {
	Success              bool                     `json:"success"`
	Error                string                   `json:"error,omitempty"`
	Mode                 string                   `json:"mode"`
	ReconstructionMethod string                   `json:"reconstruction_method"`
	ElevationSource      string                   `json:"elevation_source"`
	AccuracyCategory     string                   `json:"accuracy_category"`
	IsEstimated          bool                     `json:"is_estimated"`
	ElevationUnits       string                   `json:"elevation_units"`
	CRS                  string                   `json:"crs"`
	Bounds               []float64                `json:"bounds,omitempty"`
	Width                int                      `json:"width,omitempty"`
	Height               int                      `json:"height,omitempty"`
	DEMPath              string                   `json:"dem_path"`
	Inspection           *ImageLayerInspectResult `json:"inspection,omitempty"`
	Quality              map[string]interface{}   `json:"quality,omitempty"`
}

// InspectImageLayer inspects a Map Layer image (PNG/JPG/JPEG/GeoTIFF) and classifies it into A/B/C/D.
func InspectImageLayer(ctx context.Context, rasterPath string, bounds []float64, crs string, assocDEMPath string, overlappingCount int) (*ImageLayerInspectResult, error) {
	payload := map[string]interface{}{
		"raster_path":            rasterPath,
		"bounds":                 bounds,
		"crs":                    crs,
		"elevation_dataset_path": assocDEMPath,
		"overlapping_count":      overlappingCount,
	}
	var resp ImageLayerInspectResult
	if err := RunTerrainCommand(ctx, "inspect_layer", payload, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, fmt.Errorf("%s", resp.Error)
	}
	return &resp, nil
}

// ReconstructTerrainSurface builds a validated Float32 elevation GeoTIFF from an image layer via Mode A/B/C.
func ReconstructTerrainSurface(ctx context.Context, params TerrainReconstructParams) (*TerrainReconstructResult, error) {
	var resp TerrainReconstructResult
	if err := RunTerrainCommand(ctx, "reconstruct", params, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, &TerrainValidationError{
			Code:    "TERRAIN_RECONSTRUCTION_ERROR",
			Message: resp.Error,
			Field:   "mode",
		}
	}
	return &resp, nil
}
