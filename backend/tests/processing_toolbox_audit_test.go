package tests

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/services"
)

func createGradientTestPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8(((x + y) * 255) / (w + h))
			img.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png failed: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png failed: %v", err)
	}
}

func TestProcessingToolboxValidationMatrixAll24Algorithms(t *testing.T) {
	sessionRepo := repository.NewSessionRepository()
	gisRepo := repository.NewMemoryGISRepository()
	procRepo := repository.NewMemoryProcessingRepository()
	gisService := services.NewGISService(gisRepo, nil, sessionRepo)
	procService := services.NewProcessingService(procRepo, gisService, nil, sessionRepo, t.TempDir())

	algs := procService.GetProcessingAlgorithms()
	if len(algs) != 24 {
		t.Fatalf("expected 24 registered algorithms, got %d", len(algs))
	}

	buildValidParams := func(alg models.ProcessingAlgorithm) map[string]interface{} {
		p := make(map[string]interface{})
		for _, spec := range alg.Parameters {
			if spec.DefaultValue != nil {
				p[spec.Name] = spec.DefaultValue
				continue
			}
			switch spec.Type {
			case "layer":
				p[spec.Name] = "lyr_dummy_" + spec.Name
			case "dataset":
				if spec.Name == "input_rasters" || spec.Name == "raster_dataset_ids" {
					p[spec.Name] = []string{"ds_dummy_1"}
				} else {
					p[spec.Name] = "ds_dummy_" + spec.Name
				}
			case "number":
				v := 10.0
				if spec.Min != nil && v < *spec.Min {
					v = *spec.Min
				}
				if spec.Max != nil && v > *spec.Max {
					v = *spec.Max
				}
				p[spec.Name] = v
			case "select":
				if len(spec.Options) > 0 {
					p[spec.Name] = spec.Options[0]
				} else {
					p[spec.Name] = "default"
				}
			case "boolean":
				p[spec.Name] = false
			case "fields":
				p[spec.Name] = []string{"name"}
			default:
				p[spec.Name] = "A * 1"
			}
		}
		return p
	}

	totalMalformedChecked := 0
	for _, alg := range algs {
		base := buildValidParams(alg)
		if _, err := procService.ValidateProcessingRequest(models.ProcessingJobRequest{
			AlgorithmName: alg.AlgorithmID,
			Parameters:    base,
		}); err != nil {
			t.Errorf("[%s] valid baseline params rejected: %v", alg.AlgorithmID, err)
		}

		for _, spec := range alg.Parameters {
			testInvalid := func(caseName string, badVal interface{}) {
				totalMalformedChecked++
				params := make(map[string]interface{}, len(base))
				for k, v := range base {
					params[k] = v
				}
				params[spec.Name] = badVal
				if _, err := procService.ValidateProcessingRequest(models.ProcessingJobRequest{
					AlgorithmName: alg.AlgorithmID,
					Parameters:    params,
				}); err == nil {
					t.Errorf("[%s] %s (%s=%#v): expected validation rejection, got nil error", alg.AlgorithmID, caseName, spec.Name, badVal)
				}
			}

			switch spec.Type {
			case "layer", "dataset":
				testInvalid("object-id", map[string]interface{}{"unexpected": true})
			case "number":
				testInvalid("non-number", "not-a-number")
				if spec.Min != nil {
					testInvalid("below-min", *spec.Min-1)
				}
				if spec.Max != nil {
					testInvalid("above-max", *spec.Max+1)
				}
			case "select":
				if len(spec.Options) > 0 {
					testInvalid("unsupported-option", "audit-invalid-option")
				}
			case "boolean":
				testInvalid("invalid-bool", "not-a-bool")
			case "fields":
				testInvalid("invalid-fields", map[string]interface{}{"bad": true})
			}
		}
	}
	t.Logf("Validated %d malformed parameter cases across all 24 algorithms", totalMalformedChecked)
}

func TestProcessingToolboxAll24AlgorithmsKnownResults(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	sessionRepo := repository.NewSessionRepository()
	gisRepo := repository.NewMemoryGISRepository()
	procRepo := repository.NewMemoryProcessingRepository()
	gisService := services.NewGISService(gisRepo, nil, sessionRepo)
	procService := services.NewProcessingService(procRepo, gisService, nil, sessionRepo, filepath.Join(tmpDir, "processed"))

	sessID := sessionRepo.CreateSession().ID
	mapID := "map_audit_all24"
	userID := "user_audit"

	mustCreateLayer := func(name, geomType string) *models.MapLayer {
		l, err := gisService.CreateLayer(ctx, userID, models.CreateLayerRequest{
			MapID:        mapID,
			LayerName:    name,
			LayerType:    "vector",
			GeometryType: geomType,
			CRS:          "EPSG:4326",
		})
		if err != nil {
			t.Fatalf("create layer %s failed: %v", name, err)
		}
		return l
	}
	mustAddFeature := func(layerID, gType, coordsJSON string, props map[string]interface{}) {
		if _, err := gisService.CreateFeature(ctx, userID, models.CreateFeatureRequest{
			LayerID:    layerID,
			Geometry:   models.GeoJSONGeometry{Type: gType, Coordinates: []byte(coordsJSON)},
			Properties: props,
			CRS:        "EPSG:4326",
		}); err != nil {
			t.Fatalf("create feature on %s failed: %v", layerID, err)
		}
	}

	// Vector fixtures
	sqLayerA := mustCreateLayer("SquareA", "Polygon")
	mustAddFeature(sqLayerA.LayerID, "Polygon", `[[[77.0,28.0],[77.2,28.0],[77.2,28.2],[77.0,28.2],[77.0,28.0]]]`, map[string]interface{}{"zone": "A", "val": 100})

	sqLayerB := mustCreateLayer("SquareB", "Polygon")
	mustAddFeature(sqLayerB.LayerID, "Polygon", `[[[77.1,28.1],[77.3,28.1],[77.3,28.3],[77.1,28.3],[77.1,28.1]]]`, map[string]interface{}{"zone": "B", "val": 50})

	dissolveLayer := mustCreateLayer("DissolveSquares", "Polygon")
	mustAddFeature(dissolveLayer.LayerID, "Polygon", `[[[77.0,28.0],[77.1,28.0],[77.1,28.1],[77.0,28.1],[77.0,28.0]]]`, map[string]interface{}{"zone": "A"})
	mustAddFeature(dissolveLayer.LayerID, "Polygon", `[[[77.1,28.0],[77.2,28.0],[77.2,28.1],[77.1,28.1],[77.1,28.0]]]`, map[string]interface{}{"zone": "A"})

	ptsLayer := mustCreateLayer("Points", "Point")
	mustAddFeature(ptsLayer.LayerID, "Point", `[77.05,28.05]`, map[string]interface{}{"name": "inside1", "weight": 10})
	mustAddFeature(ptsLayer.LayerID, "Point", `[77.15,28.15]`, map[string]interface{}{"name": "inside2", "weight": 20})
	mustAddFeature(ptsLayer.LayerID, "Point", `[77.50,28.50]`, map[string]interface{}{"name": "outside", "weight": 5})

	facLayer := mustCreateLayer("Facilities", "Point")
	mustAddFeature(facLayer.LayerID, "Point", `[77.06,28.05]`, map[string]interface{}{"name": "near_fac"})
	mustAddFeature(facLayer.LayerID, "Point", `[77.90,28.90]`, map[string]interface{}{"name": "far_fac"})

	// Raster fixtures (2 georeferenced PNGs)
	r1Path := filepath.Join(tmpDir, "r1.png")
	r2Path := filepath.Join(tmpDir, "r2.png")
	createGradientTestPNG(t, r1Path, 64, 64)
	createGradientTestPNG(t, r2Path, 64, 64)
	ds1 := &models.Dataset{
		ID:                 "ds_audit_r1",
		SessionID:          sessID,
		Filename:           "r1.png",
		StoragePath:        r1Path,
		GeoreferenceStatus: "completed",
		ExtractedMetadata: map[string]interface{}{
			"width":  64,
			"height": 64,
			"crs":    "EPSG:4326",
			"bounds": map[string]float64{"min_x": 77.0, "min_y": 28.0, "max_x": 77.2, "max_y": 28.2},
		},
	}
	ds2 := &models.Dataset{
		ID:                 "ds_audit_r2",
		SessionID:          sessID,
		Filename:           "r2.png",
		StoragePath:        r2Path,
		GeoreferenceStatus: "completed",
		ExtractedMetadata: map[string]interface{}{
			"width":  64,
			"height": 64,
			"crs":    "EPSG:4326",
			"bounds": map[string]float64{"min_x": 77.2, "min_y": 28.0, "max_x": 77.4, "max_y": 28.2},
		},
	}
	_ = sessionRepo.InsertDataset(sessID, ds1)
	_ = sessionRepo.InsertDataset(sessID, ds2)

	runExec := func(alg string, params map[string]interface{}) *models.ProcessingJob {
		job, err := procService.ExecuteGenericJob(ctx, userID, sessID, models.ProcessingJobRequest{
			MapID:         mapID,
			AlgorithmName: alg,
			Parameters:    params,
			OutputName:    "Audit " + alg,
		})
		if err != nil {
			t.Errorf("[%s] ExecuteGenericJob error: %v", alg, err)
			return nil
		}
		if job.Status != models.JobStatusCompleted {
			t.Errorf("[%s] job status=%s error=%s", alg, job.Status, job.ErrorMessage)
			return job
		}
		return job
	}

	// 1. buffer
	if j := runExec("buffer", map[string]interface{}{"input_layer_id": ptsLayer.LayerID, "distance": 500.0, "unit": "meters", "segments": 16.0}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) != 3 {
			t.Errorf("[buffer] expected 3 buffered features, got %d", len(feats))
		}
	}

	// 2. centroid (exact known center 77.1, 28.1)
	if j := runExec("centroid", map[string]interface{}{"input_layer_id": sqLayerA.LayerID}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) != 1 {
			t.Errorf("[centroid] expected 1 centroid, got %d", len(feats))
		} else {
			var pt []float64
			_ = json.Unmarshal(feats[0].Geometry.Coordinates, &pt)
			if len(pt) < 2 || math.Abs(pt[0]-77.1) > 1e-3 || math.Abs(pt[1]-28.1) > 1e-3 {
				t.Errorf("[centroid] expected (77.1, 28.1), got %v", pt)
			}
		}
	}

	// 3. calculate_geometry
	if j := runExec("calculate_geometry", map[string]interface{}{"input_layer_id": sqLayerA.LayerID}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) != 1 {
			t.Errorf("[calculate_geometry] expected 1 feature, got %d", len(feats))
		} else {
			if area, ok := feats[0].Properties["geom_area"].(float64); !ok || area <= 0 {
				t.Errorf("[calculate_geometry] expected positive geom_area, got %#v", feats[0].Properties)
			}
			cx, _ := feats[0].Properties["centroid_x"].(float64)
			cy, _ := feats[0].Properties["centroid_y"].(float64)
			if math.Abs(cx-77.1) > 1e-3 || math.Abs(cy-28.1) > 1e-3 {
				t.Errorf("[calculate_geometry] expected centroid (77.1, 28.1), got (%v, %v)", cx, cy)
			}
		}
	}

	// 4. intersection
	if j := runExec("intersection", map[string]interface{}{"input_layer_a": sqLayerA.LayerID, "input_layer_b": sqLayerB.LayerID, "preserve_attributes": "all"}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) == 0 {
			t.Errorf("[intersection] expected >=1 intersected polygon, got 0")
		}
	}

	// 5. union
	if j := runExec("union", map[string]interface{}{"input_layer_a": sqLayerA.LayerID, "input_layer_b": sqLayerB.LayerID, "preserve_attributes": "all"}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) == 0 {
			t.Errorf("[union] expected >=1 union feature, got 0")
		}
	}

	// 6. difference
	if j := runExec("difference", map[string]interface{}{"input_layer_a": sqLayerA.LayerID, "input_layer_b": sqLayerB.LayerID}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) == 0 {
			t.Errorf("[difference] expected >=1 difference feature, got 0")
		}
	}

	// 7. clip (3 points clipped by SquareA -> 2 inside)
	if j := runExec("clip", map[string]interface{}{"input_layer_a": ptsLayer.LayerID, "input_layer_b": sqLayerA.LayerID}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) != 2 {
			t.Errorf("[clip] expected 2 clipped points inside SquareA, got %d", len(feats))
		}
	}

	// 8. dissolve
	if j := runExec("dissolve", map[string]interface{}{"input_layer_id": dissolveLayer.LayerID, "dissolve_all": true}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) != 1 {
			t.Errorf("[dissolve] expected 1 dissolved polygon, got %d", len(feats))
		}
	}

	// 9. symmetrical_difference
	if j := runExec("symmetrical_difference", map[string]interface{}{"input_layer_a": sqLayerA.LayerID, "input_layer_b": sqLayerB.LayerID}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) == 0 {
			t.Errorf("[symmetrical_difference] expected >=1 feature, got 0")
		}
	}

	// 10. spatial_join (SquareA joined with Points: 2 points inside, sum weight = 30)
	if j := runExec("spatial_join", map[string]interface{}{
		"target_layer_id":      sqLayerA.LayerID,
		"source_layer_id":      ptsLayer.LayerID,
		"spatial_relationship": "intersects",
		"aggregation_type":     "sum",
	}); j != nil {
		outID, _ := j.OutputConfig["output_layer_id"].(string)
		feats, _ := gisRepo.GetFeatures(ctx, outID, nil)
		if len(feats) != 1 {
			t.Errorf("[spatial_join] expected 1 joined feature, got %d", len(feats))
		} else if cnt, _ := feats[0].Properties["join_count"].(int); cnt != 2 {
			if cntF, _ := feats[0].Properties["join_count"].(float64); cntF != 2 {
				t.Errorf("[spatial_join] expected join_count=2, got %#v", feats[0].Properties["join_count"])
			}
		}
	}

	// 11. proximity
	runExec("proximity", map[string]interface{}{"source_layer_id": ptsLayer.LayerID, "target_layer_id": facLayer.LayerID, "unit": "meters", "nearest_count": 1.0})

	// 12. distance_matrix
	runExec("distance_matrix", map[string]interface{}{"source_layer_id": ptsLayer.LayerID, "target_layer_id": facLayer.LayerID, "unit": "meters", "nearest_count": 2.0})

	// 13. nearest_facility
	runExec("nearest_facility", map[string]interface{}{"source_layer_id": ptsLayer.LayerID, "target_layer_id": facLayer.LayerID, "unit": "meters"})

	// 14. heatmap
	runExec("heatmap", map[string]interface{}{"input_layer_id": ptsLayer.LayerID, "radius": 500.0, "radius_unit": "meters", "kernel_type": "gaussian", "color_ramp": "viridis"})

	// 15. topology
	runExec("topology", map[string]interface{}{"layer_id": sqLayerA.LayerID, "check_self_intersections": true, "check_overlaps": true, "check_duplicates": true, "output_error_layer": true})

	// 16-24. All 9 Raster algorithms
	runExec("raster_statistics", map[string]interface{}{"raster_dataset_id": ds1.ID})
	runExec("raster_calculator", map[string]interface{}{"input_rasters": []string{ds1.ID}, "expression": "A * 1.5"})
	runExec("raster_clip", map[string]interface{}{"raster_dataset_id": ds1.ID, "clipping_layer_id": sqLayerA.LayerID})
	runExec("raster_reproject", map[string]interface{}{"raster_dataset_id": ds1.ID, "target_crs": "EPSG:3857", "resampling": "bilinear"})
	runExec("raster_resample", map[string]interface{}{"raster_dataset_id": ds1.ID, "scale_factor": 0.5, "method": "bilinear"})
	runExec("raster_hillshade", map[string]interface{}{"raster_dataset_id": ds1.ID, "azimuth": 315.0, "altitude": 45.0, "z_factor": 1.0})
	runExec("raster_contours", map[string]interface{}{"raster_dataset_id": ds1.ID, "interval": 40.0})
	runExec("raster_align", map[string]interface{}{"raster_dataset_id": ds2.ID, "reference_dataset_id": ds1.ID})
	runExec("raster_mosaic", map[string]interface{}{"raster_dataset_ids": []string{ds1.ID, ds2.ID}})
}
