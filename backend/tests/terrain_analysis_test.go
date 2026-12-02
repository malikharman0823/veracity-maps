package tests

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/gis"
)

func createSyntheticDEMGeoTIFF(t *testing.T, outPath string) {
	t.Helper()
	pyExe := gis.ResolvePythonInterpreter()
	script := fmt.Sprintf(`
import numpy as np
import rasterio
from rasterio.transform import from_origin

w, h = 64, 64
x = np.linspace(-2.0, 2.0, w)
y = np.linspace(-2.0, 2.0, h)
xx, yy = np.meshgrid(x, y)
elev = (120.0 + 85.0 * np.exp(-(xx**2 + yy**2)) + 15.0 * np.sin(xx * 2.5)).astype(np.float32)
# Add NoData corner block to verify NoData masking
elev[:6, :6] = -9999.0

transform = from_origin(77.15, 28.68, 0.001, 0.001)
with rasterio.open(
    r"%s",
    "w",
    driver="GTiff",
    height=h,
    width=w,
    count=1,
    dtype="float32",
    crs="EPSG:4326",
    transform=transform,
    nodata=-9999.0,
) as dst:
    dst.write(elev, 1)
`, outPath)
	cmd := exec.Command(pyExe, "-c", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed creating synthetic DEM GeoTIFF: %v (%s)", err, string(out))
	}
}

func waitForTerrainJob(t *testing.T, client *http.Client, baseURL, token, sessionID string, _ *http.Response, body []byte) (string, string, map[string]interface{}, string) {
	t.Helper()
	var parsed struct {
		Data struct {
			JobID        string                 `json:"job_id"`
			Status       string                 `json:"status"`
			ErrorMessage string                 `json:"error_message"`
			OutputConfig map[string]interface{} `json:"output_config"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &parsed)
	jobID := parsed.Data.JobID
	if jobID == "" {
		return "", parsed.Data.Status, parsed.Data.OutputConfig, string(body)
	}
	if parsed.Data.Status == "completed" || parsed.Data.Status == "failed" {
		return jobID, parsed.Data.Status, parsed.Data.OutputConfig, string(body)
	}
	deadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(deadline) {
		jResp, jBody := doGISRequest(t, client, "GET", baseURL+"/api/jobs/"+jobID, token, sessionID, nil)
		if jResp.StatusCode == http.StatusOK {
			_ = json.Unmarshal(jBody, &parsed)
			if parsed.Data.Status == "completed" || parsed.Data.Status == "failed" {
				return jobID, parsed.Data.Status, parsed.Data.OutputConfig, string(jBody)
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	return jobID, parsed.Data.Status, parsed.Data.OutputConfig, string(body)
}

func TestTerrainAnalysis_HillshadeContoursAIAndEngines(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 45 * time.Second}

	aliceToken, _ := registerAndLoginUser(t, server.URL, "alice-terrain@example.com", "Alice Terrain")
	_, sessBody := doGISRequest(t, client, "POST", server.URL+"/api/sessions", aliceToken, "", nil)
	var sessData struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(sessBody, &sessData)
	sessionID := sessData.Data.SessionID

	_, mapBody := doGISRequest(t, client, "POST", server.URL+"/api/maps", aliceToken, sessionID, map[string]interface{}{
		"name": "Terrain Analysis Test Map",
	})
	var mapData struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mapBody, &mapData)
	mapID := mapData.Data.ID

	// 1. Verify Engine Discovery
	t.Run("EnginesDiscovery", func(t *testing.T) {
		resp, body := doGISRequest(t, client, "GET", server.URL+"/api/terrain/engines", aliceToken, sessionID, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/terrain/engines failed (%d): %s", resp.StatusCode, string(body))
		}
		if !strings.Contains(string(body), `"gdal"`) || !strings.Contains(string(body), `"whitebox"`) {
			t.Fatalf("expected gdal and whitebox in engines response: %s", string(body))
		}
	})

	// 2. Upload ordinary RGB PNG & verify strict rejection on Inspect / Hillshade / Contours
	rgbDsID := uploadTestPNGDataset(t, client, server.URL, aliceToken, sessionID, "satellite_rgb.png")
	t.Run("RejectsOrdinaryRGBImageAsDEM", func(t *testing.T) {
		iResp, iBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/inspect", aliceToken, sessionID, map[string]interface{}{
			"raster_dataset_id": rgbDsID,
		})
		if iResp.StatusCode != http.StatusOK || !strings.Contains(string(iBody), `"valid_dem":false`) {
			t.Fatalf("expected valid_dem=false for RGB PNG (%d): %s", iResp.StatusCode, string(iBody))
		}

		hResp, hBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/hillshade", aliceToken, sessionID, map[string]interface{}{
			"map_id":            mapID,
			"raster_dataset_id": rgbDsID,
			"sync":              true,
		})
		if hResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting RGB PNG for hillshade, got %d: %s", hResp.StatusCode, string(hBody))
		}

		cResp, cBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/contours", aliceToken, sessionID, map[string]interface{}{
			"map_id":            mapID,
			"raster_dataset_id": rgbDsID,
			"interval":          5.0,
			"sync":              true,
		})
		if cResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting RGB PNG for contours, got %d: %s", cResp.StatusCode, string(cBody))
		}
	})

	// 3. Upload valid Float32 GeoTIFF DEM (preserving SHA-256 hash to confirm source immutability)
	demPath := filepath.Join(t.TempDir(), "test_srtm_dem.tif")
	createSyntheticDEMGeoTIFF(t, demPath)
	rawDEM, err := os.ReadFile(demPath)
	if err != nil {
		t.Fatalf("read DEM failed: %v", err)
	}
	demHashBefore := sha256.Sum256(rawDEM)
	demDsID := uploadBinaryFile(t, client, server.URL, aliceToken, sessionID, demPath, "image/tiff")

	t.Run("DEMInspectionAndAIRecommendations", func(t *testing.T) {
		resp, body := doGISRequest(t, client, "POST", server.URL+"/api/terrain/recommend", aliceToken, sessionID, map[string]interface{}{
			"raster_dataset_id": demDsID,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/terrain/recommend failed (%d): %s", resp.StatusCode, string(body))
		}
		sBody := string(body)
		if !strings.Contains(sBody, `"valid_dem":true`) || !strings.Contains(sBody, `"terrain_classification"`) || !strings.Contains(sBody, `"contour_interval"`) && !strings.Contains(sBody, `"interval"`) {
			t.Fatalf("expected valid DEM inspection + AI recommendations, got: %s", sBody)
		}
	})

	// 4. GDAL Hillshade (Horn + GeoTIFF & PNG preview + MapLibre Layer + Download)
	t.Run("GDALHillshadeAndDownload", func(t *testing.T) {
		resp, body := doGISRequest(t, client, "POST", server.URL+"/api/terrain/hillshade", aliceToken, sessionID, map[string]interface{}{
			"map_id":             mapID,
			"raster_dataset_id":  demDsID,
			"engine":             "gdal",
			"algorithm":          "horn",
			"azimuth":            315.0,
			"altitude":           45.0,
			"compute_edges":      true,
			"transparent_nodata": true,
			"output_name":        "GDAL Horn Hillshade",
			"sync":               true,
		})
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
			t.Fatalf("GDAL hillshade failed (%d): %s", resp.StatusCode, string(body))
		}
		var parsed struct {
			Data struct {
				JobID        string                 `json:"job_id"`
				Status       string                 `json:"status"`
				OutputConfig map[string]interface{} `json:"output_config"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &parsed)
		if parsed.Data.Status != "completed" {
			t.Fatalf("expected completed hillshade job, got %s (%s)", parsed.Data.Status, string(body))
		}
		if parsed.Data.OutputConfig["output_layer_id"] == "" {
			t.Fatalf("expected hillshade to register a MapLibre raster layer")
		}

		// Download GeoTIFF output
		dlResp, dlBody := doGISRequest(t, client, "GET", server.URL+"/api/terrain/jobs/"+parsed.Data.JobID+"/download?format=geotiff", aliceToken, sessionID, nil)
		if dlResp.StatusCode != http.StatusOK || len(dlBody) < 100 {
			t.Fatalf("GeoTIFF download failed (%d, bytes=%d)", dlResp.StatusCode, len(dlBody))
		}
	})

	// 5. GDAL Contour Lines Generation (GPKG + GeoJSON + Elevation & Index Attributes)
	t.Run("GDALContoursAndExports", func(t *testing.T) {
		resp, body := doGISRequest(t, client, "POST", server.URL+"/api/terrain/contours", aliceToken, sessionID, map[string]interface{}{
			"map_id":            mapID,
			"raster_dataset_id": demDsID,
			"engine":            "gdal",
			"interval":          5.0,
			"index_interval":    25.0,
			"output_format":     "both",
			"elevation_field":   "elevation",
			"output_name":       "DEM Contours 5m",
			"sync":              true,
		})
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
			t.Fatalf("GDAL contours failed (%d): %s", resp.StatusCode, string(body))
		}
		jobID, status, outCfg, rawJob := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, resp, body)
		if status != "completed" {
			t.Fatalf("expected completed contours job, got %s (%s)", status, rawJob)
		}
		outLayerID, _ := outCfg["output_layer_id"].(string)
		if outLayerID == "" {
			t.Fatalf("expected contour vector layer ID in OutputConfig")
		}

		// Verify vector features have elevation & is_index attributes
		fResp, fBody := doGISRequest(t, client, "GET", server.URL+"/api/layers/"+outLayerID+"/features", aliceToken, sessionID, nil)
		if fResp.StatusCode != http.StatusOK || !strings.Contains(string(fBody), `"elevation"`) || !strings.Contains(string(fBody), `"is_index"`) {
			t.Fatalf("expected contour features with elevation and is_index (%d): %s", fResp.StatusCode, string(fBody))
		}

		// Download GeoPackage (.gpkg) & GeoJSON
		gpkgResp, gpkgBody := doGISRequest(t, client, "GET", server.URL+"/api/terrain/jobs/"+jobID+"/download?format=gpkg", aliceToken, sessionID, nil)
		if gpkgResp.StatusCode != http.StatusOK || !strings.HasPrefix(string(gpkgBody), "SQLite format 3") {
			t.Fatalf("expected valid GeoPackage SQLite binary (%d, len=%d)", gpkgResp.StatusCode, len(gpkgBody))
		}
		gjResp, gjBody := doGISRequest(t, client, "GET", server.URL+"/api/terrain/jobs/"+jobID+"/download?format=geojson", aliceToken, sessionID, nil)
		if gjResp.StatusCode != http.StatusOK || !strings.Contains(string(gjBody), `"FeatureCollection"`) {
			t.Fatalf("expected valid GeoJSON FeatureCollection (%d)", gjResp.StatusCode)
		}
	})

	// 6. WhiteboxTools Hillshade + RichDEM explicit non-fallback error
	t.Run("WhiteboxToolsAndRichDEMContract", func(t *testing.T) {
		wResp, wBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/hillshade", aliceToken, sessionID, map[string]interface{}{
			"map_id":            mapID,
			"raster_dataset_id": demDsID,
			"engine":            "whitebox",
			"azimuth":           315.0,
			"altitude":          45.0,
			"output_name":       "Whitebox Hillshade",
			"sync":              true,
		})
		if wResp.StatusCode != http.StatusOK && wResp.StatusCode != http.StatusAccepted {
			t.Fatalf("WhiteboxTools hillshade failed (%d): %s", wResp.StatusCode, string(wBody))
		}
		_, wStatus, _, wRaw := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, wResp, wBody)
		if wStatus != "completed" {
			t.Fatalf("expected completed WhiteboxTools hillshade job, got: %s", wRaw)
		}

		// Requesting unavailable RichDEM must return an explicit error (not silent fallback)
		rResp, rBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/hillshade", aliceToken, sessionID, map[string]interface{}{
			"map_id":            mapID,
			"raster_dataset_id": demDsID,
			"engine":            "richdem",
			"sync":              true,
		})
		if rResp.StatusCode == http.StatusOK && strings.Contains(string(rBody), `"completed"`) {
			t.Fatalf("expected error when RichDEM is unavailable (no silent fallback): %s", string(rBody))
		}
	})

	// Confirm original DEM file remained untouched
	rawAfter, _ := os.ReadFile(demPath)
	if sha256.Sum256(rawAfter) != demHashBefore {
		t.Fatalf("original DEM file was modified during processing")
	}
}

func TestTerrainAnalysis_PNGAndJPGReconstruction(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 180 * time.Second}

	aliceToken, _ := registerAndLoginUser(t, server.URL, "alice-img-terrain@example.com", "Alice ImgTerrain")
	_, sessBody := doGISRequest(t, client, "POST", server.URL+"/api/sessions", aliceToken, "", nil)
	var sessData struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(sessBody, &sessData)
	sessionID := sessData.Data.SessionID

	_, mapBody := doGISRequest(t, client, "POST", server.URL+"/api/maps", aliceToken, sessionID, map[string]interface{}{
		"name": "PNG JPG Terrain Reconstruction Map",
	})
	var mapData struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mapBody, &mapData)
	mapID := mapData.Data.ID

	// Upload a georeferenced PNG raster layer (natural terrain gradient RGB)
	pngDsID := uploadTestPNGDataset(t, client, server.URL, aliceToken, sessionID, "aerial_valley.png")
	// Add a raster GIS layer entry for this PNG with bounds
	lyrResp, lyrBody := doGISRequest(t, client, "POST", server.URL+"/api/maps/"+mapID+"/layers", aliceToken, sessionID, map[string]interface{}{
		"layer_name": "aerial_valley.png",
		"layer_type": "raster",
		"dataset_id": pngDsID,
		"bounds":     []float64{77.15, 28.58, 77.25, 28.68},
		"crs":        "EPSG:4326",
	})
	if lyrResp.StatusCode != http.StatusCreated {
		t.Fatalf("create raster map layer failed (%d): %s", lyrResp.StatusCode, string(lyrBody))
	}
	var lyrParsed struct {
		Data struct {
			LayerID string `json:"layer_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(lyrBody, &lyrParsed)
	rasterLayerID := lyrParsed.Data.LayerID

	// 1. Inspect Map Layer (PNG) -> must classify as B (Georeferenced without elevation)
	t.Run("InspectMapLayerPNGClassification", func(t *testing.T) {
		resp, body := doGISRequest(t, client, "POST", server.URL+"/api/terrain/inspect-layer", aliceToken, sessionID, map[string]interface{}{
			"map_id":   mapID,
			"layer_id": rasterLayerID,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST /api/terrain/inspect-layer failed (%d): %s", resp.StatusCode, string(body))
		}
		s := string(body)
		if !strings.Contains(s, `"input_class":"B"`) || !strings.Contains(s, `"recommended_mode":"ai_assisted"`) {
			t.Fatalf("expected input_class B and recommended_mode ai_assisted, got: %s", s)
		}
	})

	// 2. Mode B: AI-Assisted Hillshade & Contours via Depth Anything V2
	t.Run("ModeB_AIAssistedDepthAnythingV2_HillshadeAndContours", func(t *testing.T) {
		hResp, hBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/hillshade", aliceToken, sessionID, map[string]interface{}{
			"map_id":      mapID,
			"layer_id":    rasterLayerID,
			"mode":        "ai_assisted",
			"engine":      "gdal",
			"azimuth":     315.0,
			"altitude":    45.0,
			"output_name": "AI Relative Hillshade",
			"sync":        true,
		})
		if hResp.StatusCode != http.StatusOK && hResp.StatusCode != http.StatusAccepted {
			t.Fatalf("Mode B hillshade failed (%d): %s", hResp.StatusCode, string(hBody))
		}
		_, hStatus, _, hsStr := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, hResp, hBody)
		if hStatus != "completed" || !strings.Contains(hsStr, `"APPROXIMATE / RELATIVE ELEVATION"`) || !strings.Contains(hsStr, `"RELATIVE_RELIEF_VISUALIZATION"`) {
			t.Fatalf("expected completed AI hillshade with APPROXIMATE / RELATIVE ELEVATION labels, got: %s", hsStr)
		}

		cResp, cBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/contours", aliceToken, sessionID, map[string]interface{}{
			"map_id":        mapID,
			"layer_id":      rasterLayerID,
			"mode":          "ai_assisted",
			"engine":        "gdal",
			"interval":      10.0,
			"output_format": "both",
			"output_name":   "AI Estimated Contours",
			"sync":          true,
		})
		if cResp.StatusCode != http.StatusOK && cResp.StatusCode != http.StatusAccepted {
			t.Fatalf("Mode B contours failed (%d): %s", cResp.StatusCode, string(cBody))
		}
		_, cStatus, _, csStr := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, cResp, cBody)
		if cStatus != "completed" || !strings.Contains(csStr, `"is_estimated":true`) {
			t.Fatalf("expected completed AI contours with is_estimated=true, got: %s", csStr)
		}
	})

	// 3. Mode A: Accurate Terrain when associated DEM is supplied
	demPath := filepath.Join(t.TempDir(), "associated_dem.tif")
	createSyntheticDEMGeoTIFF(t, demPath)
	demDsID := uploadBinaryFile(t, client, server.URL, aliceToken, sessionID, demPath, "image/tiff")
	t.Run("ModeA_AccurateTerrainWithAssociatedDEM", func(t *testing.T) {
		cResp, cBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/contours", aliceToken, sessionID, map[string]interface{}{
			"map_id":               mapID,
			"layer_id":             rasterLayerID,
			"mode":                 "accurate",
			"elevation_dataset_id": demDsID,
			"engine":               "gdal",
			"interval":             5.0,
			"output_name":          "Accurate Associated Contours",
			"sync":                 true,
		})
		if cResp.StatusCode != http.StatusOK && cResp.StatusCode != http.StatusAccepted {
			t.Fatalf("Mode A contours failed (%d): %s", cResp.StatusCode, string(cBody))
		}
		_, aStatus, _, aRaw := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, cResp, cBody)
		if aStatus != "completed" || !strings.Contains(aRaw, `"ACCURATE_TERRAIN"`) || !strings.Contains(aRaw, `"is_estimated":false`) {
			t.Fatalf("expected ACCURATE_TERRAIN and is_estimated=false, got: %s", aRaw)
		}
	})

	// 4. Mode C: Multi-Image Reconstruction explains limitation cleanly when <2 images or COLMAP missing
	t.Run("ModeC_MultiImageExplainsLimitation", func(t *testing.T) {
		mResp, mBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/hillshade", aliceToken, sessionID, map[string]interface{}{
			"map_id":      mapID,
			"layer_id":    rasterLayerID,
			"mode":        "multi_image",
			"output_name": "COLMAP Hillshade",
			"sync":        true,
		})
		if mResp.StatusCode == http.StatusOK && strings.Contains(string(mBody), `"completed"`) {
			t.Fatalf("expected Mode C without overlapping images/COLMAP to fail with descriptive limitation, got: %s", string(mBody))
		}
	})
}

func TestTerrainSlopeAndAspectOverlays(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 60 * time.Second}

	aliceToken, _ := registerAndLoginUser(t, server.URL, "alice-slope@example.com", "Alice Slope")
	_, sessBytes := doGISRequest(t, client, "POST", server.URL+"/api/sessions", aliceToken, "", nil)
	var sess struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(sessBytes, &sess)
	sessionID := sess.Data.SessionID

	_, mBytes := doGISRequest(t, client, "POST", server.URL+"/api/maps", aliceToken, sessionID, map[string]interface{}{
		"name": "Slope Aspect Map",
	})
	var mData struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mBytes, &mData)
	mapID := mData.Data.ID

	demPath := filepath.Join(t.TempDir(), "slope_dem.tif")
	createSyntheticDEMGeoTIFF(t, demPath)
	demDsID := uploadBinaryFile(t, client, server.URL, aliceToken, sessionID, demPath, "image/tiff")

	rgbDsID := uploadTestPNGDataset(t, client, server.URL, aliceToken, sessionID, "ordinary_rgb.png")

	// 1. Ordinary RGB image rejected for strict DEM slope/aspect
	rejResp, rejBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/slope", aliceToken, sessionID, map[string]interface{}{
		"map_id":            mapID,
		"raster_dataset_id": rgbDsID,
		"sync":              true,
	})
	if rejResp.StatusCode == http.StatusOK || rejResp.StatusCode == http.StatusAccepted {
		t.Fatalf("expected ordinary RGB image to be rejected for slope, got %d (%s)", rejResp.StatusCode, string(rejBody))
	}

	// 2. Valid DEM produces simplified polygonized Slope GeoJSON with required properties
	sResp, sBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/slope", aliceToken, sessionID, map[string]interface{}{
		"map_id":            mapID,
		"raster_dataset_id": demDsID,
		"units":             "degrees",
		"output_name":       "DEM Slope Zones",
		"sync":              true,
	})
	if sResp.StatusCode != http.StatusOK && sResp.StatusCode != http.StatusAccepted {
		t.Fatalf("slope request failed (%d): %s", sResp.StatusCode, string(sBody))
	}
	_, sStatus, _, sRaw := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, sResp, sBody)
	if sStatus != "completed" {
		t.Fatalf("expected completed slope job, got %s (%s)", sStatus, sRaw)
	}
	var sJob struct {
		Data struct {
			OutputConfig map[string]interface{} `json:"output_config"`
		} `json:"data"`
	}
	_ = json.Unmarshal([]byte(sRaw), &sJob)
	sOutLayerID, _ := sJob.Data.OutputConfig["output_layer_id"].(string)
	if sOutLayerID == "" {
		t.Fatalf("expected output_layer_id for slope layer: %s", sRaw)
	}
	_, fBody := doGISRequest(t, client, "GET", server.URL+"/api/layers/"+sOutLayerID+"/features", aliceToken, sessionID, nil)
	fStr := string(fBody)
	if !strings.Contains(fStr, `"slope_class"`) || !strings.Contains(fStr, `"min_slope"`) || !strings.Contains(fStr, `"mean_slope"`) {
		t.Fatalf("expected slope_class, min_slope, mean_slope in slope features, got: %s", fStr)
	}

	// 3. Valid DEM produces simplified polygonized Aspect GeoJSON with required properties
	aResp, aBody := doGISRequest(t, client, "POST", server.URL+"/api/terrain/aspect", aliceToken, sessionID, map[string]interface{}{
		"map_id":            mapID,
		"raster_dataset_id": demDsID,
		"output_name":       "DEM Aspect Zones",
		"sync":              true,
	})
	if aResp.StatusCode != http.StatusOK && aResp.StatusCode != http.StatusAccepted {
		t.Fatalf("aspect request failed (%d): %s", aResp.StatusCode, string(aBody))
	}
	_, aStatus, _, aRaw := waitForTerrainJob(t, client, server.URL, aliceToken, sessionID, aResp, aBody)
	if aStatus != "completed" {
		t.Fatalf("expected completed aspect job, got %s (%s)", aStatus, aRaw)
	}
	var aJob struct {
		Data struct {
			OutputConfig map[string]interface{} `json:"output_config"`
		} `json:"data"`
	}
	_ = json.Unmarshal([]byte(aRaw), &aJob)
	aOutLayerID, _ := aJob.Data.OutputConfig["output_layer_id"].(string)
	if aOutLayerID == "" {
		t.Fatalf("expected output_layer_id for aspect layer: %s", aRaw)
	}
	_, afBody := doGISRequest(t, client, "GET", server.URL+"/api/layers/"+aOutLayerID+"/features", aliceToken, sessionID, nil)
	afStr := string(afBody)
	if !strings.Contains(afStr, `"aspect_direction"`) || !strings.Contains(afStr, `"aspect_degrees"`) || !strings.Contains(afStr, `"aspect_class"`) {
		t.Fatalf("expected aspect_direction, aspect_degrees, aspect_class in aspect features, got: %s", afStr)
	}
}
