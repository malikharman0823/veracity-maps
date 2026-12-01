package tests

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
)

func TestWorkspaceRecords_AllSectionsConnectedEndToEnd(t *testing.T) {
	server, _, _, _ := setupPersonalMapTestServer(t)
	client := &http.Client{Timeout: 30 * time.Second}

	aliceToken, _ := registerAndLoginUser(t, server.URL, "alice-records-e2e@example.com", "Alice Records")

	// 1. Session + Map Workspace
	_, sessBody := doGISRequest(t, client, "POST", server.URL+"/api/sessions", aliceToken, "", nil)
	var sessData struct {
		Data struct {
			SessionID string `json:"session_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(sessBody, &sessData); err != nil || sessData.Data.SessionID == "" {
		t.Fatalf("failed creating session: %s", string(sessBody))
	}
	sessionID := sessData.Data.SessionID

	mResp, mapBody := doGISRequest(t, client, "POST", server.URL+"/api/maps", aliceToken, sessionID, map[string]interface{}{
		"name":        "Attribute Connections E2E Workspace",
		"description": "Verifies Vectors, Rasters, Analysis Results, Control Points, and User Icons connections",
	})
	if mResp.StatusCode != http.StatusOK && mResp.StatusCode != http.StatusCreated {
		t.Fatalf("create map failed (%d): %s", mResp.StatusCode, string(mapBody))
	}
	var mapData struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(mapBody, &mapData)
	workspaceID := mapData.Data.ID
	if workspaceID == "" {
		t.Fatalf("expected non-empty workspaceID")
	}

	// 2. Upload Raster PNG + attach as map revision member (simulates opening a raster in workspace without creating workspace_rasters manually)
	rasterDsID := uploadTestPNGDataset(t, client, server.URL, aliceToken, sessionID, "images.png")

	// Set georeference bounds + save map config with member reference
	_, _ = doGISRequest(t, client, "POST", server.URL+"/api/datasets/"+rasterDsID+"/control-points", aliceToken, sessionID, map[string]interface{}{
		"image_x": 0.0, "image_y": 0.0, "longitude": 77.15, "latitude": 28.68, "label": "CP Northwest",
	})
	_, _ = doGISRequest(t, client, "POST", server.URL+"/api/datasets/"+rasterDsID+"/control-points", aliceToken, sessionID, map[string]interface{}{
		"image_x": 64.0, "image_y": 64.0, "longitude": 77.25, "latitude": 28.58, "label": "CP Southeast",
	})
	_, _ = doGISRequest(t, client, "POST", server.URL+"/api/datasets/"+rasterDsID+"/icon-points", aliceToken, sessionID, map[string]interface{}{
		"name": "Gate Entrance", "icon_id": "cinema", "longitude": 77.20, "latitude": 28.63,
	})

	cfgResp, cfgBody := doGISRequest(t, client, "POST", server.URL+"/api/maps/"+workspaceID+"/save", aliceToken, sessionID, map[string]interface{}{
		"description": "Attach images.png raster member",
		"configuration": map[string]interface{}{
			"primary_dataset_id": rasterDsID,
			"members": []map[string]interface{}{
				{
					"dataset_id": rasterDsID,
					"name":       "images.png",
					"visible":    true,
					"opacity":    1.0,
					"bounds":     []float64{77.15, 28.58, 77.25, 28.68},
				},
			},
		},
	})
	if cfgResp.StatusCode != http.StatusOK && cfgResp.StatusCode != http.StatusCreated {
		t.Fatalf("save map config failed (%d): %s", cfgResp.StatusCode, string(cfgBody))
	}

	// 3. Create Vector Layer "abc" + dynamic field + Polygon feature
	lyrResp, lyrBody := doGISRequest(t, client, "POST", server.URL+"/api/maps/"+workspaceID+"/layers", aliceToken, sessionID, map[string]interface{}{
		"layer_name":    "abc",
		"layer_type":    "vector",
		"geometry_type": "Polygon",
		"crs":           "EPSG:4326",
	})
	if lyrResp.StatusCode != http.StatusCreated {
		t.Fatalf("create vector layer failed (%d): %s", lyrResp.StatusCode, string(lyrBody))
	}
	var lyrParsed struct {
		Data struct {
			LayerID string `json:"layer_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(lyrBody, &lyrParsed)
	vectorLayerID := lyrParsed.Data.LayerID

	_, _ = doGISRequest(t, client, "POST", server.URL+"/api/layers/"+vectorLayerID+"/fields", aliceToken, sessionID, map[string]interface{}{
		"field_name": "zone_code",
		"field_type": "string",
	})

	featResp, featBody := doGISRequest(t, client, "POST", server.URL+"/api/layers/"+vectorLayerID+"/features", aliceToken, sessionID, map[string]interface{}{
		"geometry": map[string]interface{}{
			"type": "Polygon",
			"coordinates": [][][]float64{
				{{77.16, 28.59}, {77.24, 28.59}, {77.24, 28.67}, {77.16, 28.67}, {77.16, 28.59}},
			},
		},
		"properties": map[string]interface{}{
			"name":      "Zone A Parcel",
			"zone_code": "Z-101",
		},
	})
	if featResp.StatusCode != http.StatusCreated {
		t.Fatalf("create vector feature failed (%d): %s", featResp.StatusCode, string(featBody))
	}

	// 4. Execute Processing Toolbox jobs:
	//    (a) Calculate Geometry (vector numeric -> Analysis Results + vector output layer)
	//    (b) Raster Calculator (Band Math -> Raster layer in GIS + Analysis Result)
	//    (c) Raster Statistics (raster stats -> Analysis Result with min/max/mean)
	execProc := func(alg string, params map[string]interface{}, outName string) {
		pResp, pBody := doGISRequest(t, client, "POST", server.URL+"/api/processing/execute", aliceToken, sessionID, map[string]interface{}{
			"map_id":         workspaceID,
			"algorithm_name": alg,
			"output_name":    outName,
			"sync":           true,
			"parameters":     params,
		})
		if pResp.StatusCode != http.StatusAccepted && pResp.StatusCode != http.StatusOK {
			t.Fatalf("processing %s failed (%d): %s", alg, pResp.StatusCode, string(pBody))
		}
		var jobParsed struct {
			Data struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"data"`
		}
		_ = json.Unmarshal(pBody, &jobParsed)
		if jobParsed.Data.ID != "" && jobParsed.Data.Status != "completed" {
			deadline := time.Now().Add(8 * time.Second)
			for time.Now().Before(deadline) {
				jResp, jBody := doGISRequest(t, client, "GET", server.URL+"/api/jobs/"+jobParsed.Data.ID, aliceToken, sessionID, nil)
				if jResp.StatusCode == http.StatusOK {
					var jr struct {
						Data struct {
							Status string `json:"status"`
							Error  string `json:"error"`
						} `json:"data"`
					}
					_ = json.Unmarshal(jBody, &jr)
					if jr.Data.Status == "completed" {
						return
					}
					if jr.Data.Status == "failed" {
						t.Fatalf("processing %s failed asynchronously: %s", alg, jr.Data.Error)
					}
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Fatalf("processing %s job %s did not complete within 8s", alg, jobParsed.Data.ID)
		}
	}

	execProc("calculate_geometry", map[string]interface{}{
		"input_layer_id": vectorLayerID,
		"metrics":        "area,length,perimeter,centroid",
		"area_unit":      "km2",
		"length_unit":    "km",
	}, "Calculate Area and Length Output")

	execProc("raster_calculator", map[string]interface{}{
		"input_rasters": []string{rasterDsID},
		"expression":    "A * 1.25",
	}, "Raster Calculator (Band Math) Output")

	execProc("raster_statistics", map[string]interface{}{
		"raster_dataset_id": rasterDsID,
	}, "")

	// Helper to fetch /api/workspaces/:id/records
	fetchRecords := func(query string) (models.WorkspaceRecordCounts, []*models.WorkspaceRecord, int) {
		u := server.URL + "/api/workspaces/" + workspaceID + "/records"
		if query != "" {
			u += "?" + query
		}
		resp, body := doGISRequest(t, client, "GET", u, aliceToken, sessionID, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s failed (%d): %s", u, resp.StatusCode, string(body))
		}
		var parsed struct {
			Data struct {
				Records []*models.WorkspaceRecord    `json:"records"`
				Total   int                          `json:"total"`
				Counts  models.WorkspaceRecordCounts `json:"counts"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			t.Fatalf("decode records failed: %v (%s)", err, string(body))
		}
		return parsed.Data.Counts, parsed.Data.Records, parsed.Data.Total
	}

	// 5. Verify All Counts & Sections
	counts, allRecs, total := fetchRecords("page_size=100")
	if total == 0 || counts.All == 0 {
		t.Fatalf("expected non-zero records in workspace, got total=%d counts=%+v", total, counts)
	}
	if counts.Rasters < 2 {
		t.Fatalf("expected >= 2 rasters (member images.png + Raster Calculator Output), got %d (counts=%+v)", counts.Rasters, counts)
	}
	if counts.Vectors < 2 {
		t.Fatalf("expected >= 2 vectors (abc + Calculate Geometry output), got %d (counts=%+v)", counts.Vectors, counts)
	}
	if counts.Analysis < 3 {
		t.Fatalf("expected >= 3 analysis results (calculate_geometry, raster_calculator, raster_statistics), got %d (counts=%+v)", counts.Analysis, counts)
	}
	if counts.ControlPoints != 2 {
		t.Fatalf("expected 2 control points, got %d (counts=%+v)", counts.ControlPoints, counts)
	}
	if counts.UserIcons != 1 {
		t.Fatalf("expected 1 user icon, got %d (counts=%+v)", counts.UserIcons, counts)
	}

	// Check parent layer linking on Rasters, Control Points, User Icons, and Analysis Results
	var imagesRasterLayerID, calcRasterLayerID string
	for _, r := range allRecs {
		if r.RecordType == models.RecordTypeRaster {
			if strings.Contains(strings.ToLower(r.DisplayName), "images") || strings.Contains(strings.ToLower(r.LayerName), "images") {
				imagesRasterLayerID = r.WorkspaceLayerID
				if len(r.Bounds) != 4 || r.Width <= 0 || r.Height <= 0 {
					t.Errorf("expected images.png raster record to expose bounds and dimensions, got bounds=%v %dx%d", r.Bounds, r.Width, r.Height)
				}
			}
			if strings.Contains(r.LayerName, "Raster Calculator") || strings.Contains(r.DisplayName, "Raster Calculator") {
				calcRasterLayerID = r.WorkspaceLayerID
			}
		}
	}
	if imagesRasterLayerID == "" || calcRasterLayerID == "" {
		t.Fatalf("expected both images.png (%q) and Raster Calculator (%q) raster layer IDs", imagesRasterLayerID, calcRasterLayerID)
	}

	// Control points and User icons must refer to their parent raster layer
	_, cpRecs, _ := fetchRecords("record_type=control_point")
	for _, cp := range cpRecs {
		if cp.WorkspaceLayerID != imagesRasterLayerID {
			t.Errorf("control point %q expected parent WorkspaceLayerID=%q, got %q", cp.DisplayName, imagesRasterLayerID, cp.WorkspaceLayerID)
		}
		if cp.LayerName == "" {
			t.Errorf("control point %q expected non-empty parent LayerName", cp.DisplayName)
		}
	}
	_, iconRecs, _ := fetchRecords("record_type=user_icon")
	for _, ic := range iconRecs {
		if ic.WorkspaceLayerID != imagesRasterLayerID {
			t.Errorf("user icon %q expected parent WorkspaceLayerID=%q, got %q", ic.DisplayName, imagesRasterLayerID, ic.WorkspaceLayerID)
		}
	}

	// Analysis results must contain real result_summary values including km2 / km and raster statistics
	_, analysisRecs, _ := fetchRecords("record_type=analysis")
	foundGeomUnits := false
	foundRasterStats := false
	for _, ar := range analysisRecs {
		if strings.TrimSpace(ar.ResultSummary) == "" {
			t.Errorf("analysis record %q has empty ResultSummary", ar.DisplayName)
		}
		if strings.Contains(ar.ResultSummary, "km²") && strings.Contains(ar.ResultSummary, "km") {
			foundGeomUnits = true
		}
		if strings.Contains(ar.ResultSummary, "Mean:") && strings.Contains(ar.ResultSummary, "Min:") && strings.Contains(ar.ResultSummary, "Max:") {
			foundRasterStats = true
		}
	}
	if !foundGeomUnits {
		t.Errorf("expected calculate_geometry analysis record to include km² and km units")
	}
	if !foundRasterStats {
		t.Errorf("expected raster analysis record to include statistics summary")
	}

	// 6. Layer filtering by layer_id works for vector ID, raster GIS layer ID, and member dataset_id
	_, vecFiltered, vecCount := fetchRecords("layer_id=" + vectorLayerID)
	if vecCount != 1 || len(vecFiltered) != 1 || vecFiltered[0].Attributes["zone_code"] != "Z-101" {
		t.Errorf("vector layer filter failed: count=%d recs=%+v", vecCount, vecFiltered)
	}

	// Filtering by raster dataset_id must return raster + its 2 control points + its 1 user icon (+ raster analysis jobs)
	_, dsFiltered, _ := fetchRecords("layer_id=" + rasterDsID)
	hasRasterInFilter, hasCPInFilter, hasIconInFilter := false, false, false
	for _, r := range dsFiltered {
		switch r.RecordType {
		case models.RecordTypeRaster:
			hasRasterInFilter = true
		case models.RecordTypeControlPoint:
			hasCPInFilter = true
		case models.RecordTypeUserIcon:
			hasIconInFilter = true
		}
	}
	if !hasRasterInFilter || !hasCPInFilter || !hasIconInFilter {
		t.Errorf("expected dataset filter %s to include raster (%v), control points (%v), and icons (%v)", rasterDsID, hasRasterInFilter, hasCPInFilter, hasIconInFilter)
	}

	// 7. Dynamic Schema for filtered vector layer includes custom attribute zone_code
	sResp, sBody := doGISRequest(t, client, "GET", server.URL+"/api/workspaces/"+workspaceID+"/records/schema?record_type=vector&layer_id="+vectorLayerID, aliceToken, sessionID, nil)
	if sResp.StatusCode != http.StatusOK || !strings.Contains(string(sBody), "attr:zone_code") {
		t.Errorf("expected attr:zone_code in vector schema (%d): %s", sResp.StatusCode, string(sBody))
	}

	// 8. Toggle visibility via PATCH /api/workspaces/:id/layers/:layerId on a GIS raster layer (lyr_...)
	vResp, vBody := doGISRequest(t, client, "PATCH", server.URL+"/api/workspaces/"+workspaceID+"/layers/"+calcRasterLayerID, aliceToken, sessionID, map[string]interface{}{
		"visibility": false,
	})
	if vResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH visibility on raster GIS layer %s failed (%d): %s", calcRasterLayerID, vResp.StatusCode, string(vBody))
	}
	_, toggledRecs, _ := fetchRecords("record_type=raster&layer_id=" + calcRasterLayerID)
	if len(toggledRecs) == 0 || toggledRecs[0].Visibility {
		t.Errorf("expected raster GIS layer %s visibility=false after PATCH, got %+v", calcRasterLayerID, toggledRecs)
	}

	// 9. Export CSV and GeoJSON include result_summary
	expCSVResp, expCSVBody := doGISRequest(t, client, "POST", server.URL+"/api/workspaces/"+workspaceID+"/records/export", aliceToken, sessionID, map[string]interface{}{
		"format":      "csv",
		"record_type": "analysis",
	})
	if expCSVResp.StatusCode != http.StatusOK || !strings.Contains(string(expCSVBody), "result_summary") {
		t.Errorf("expected CSV export to succeed and include result_summary (%d)", expCSVResp.StatusCode)
	}

	expGJResp, expGJBody := doGISRequest(t, client, "POST", server.URL+"/api/workspaces/"+workspaceID+"/records/export", aliceToken, sessionID, map[string]interface{}{
		"format":      "geojson",
		"record_type": "all",
	})
	if expGJResp.StatusCode != http.StatusOK || !strings.Contains(string(expGJBody), "result_summary") {
		t.Errorf("expected GeoJSON export to succeed and include result_summary (%d)", expGJResp.StatusCode)
	}
}
