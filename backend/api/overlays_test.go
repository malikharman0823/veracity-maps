package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
)

const overlayPoints = `{"type":"FeatureCollection","features":[{"type":"Feature","geometry":{"type":"Point","coordinates":[8,47]},"properties":{"name":"Survey"}}]}`

func TestStandaloneOverlayReferenceLifecycle(t *testing.T) {
	server, repo, sm := standaloneServerWithUploadLimit(t, 8<<20)
	sid, other := repo.CreateSession().ID, repo.CreateSession().ID
	request := func(session, method, path, filename, payload string, status int, target any) []byte {
		t.Helper()
		var body bytes.Buffer
		contentType := "application/json"
		if filename != "" {
			form := multipart.NewWriter(&body)
			part, err := form.CreateFormFile("file", filename)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(part, payload); err != nil {
				t.Fatal(err)
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			contentType = form.FormDataContentType()
		} else {
			body.WriteString(payload)
		}
		req, err := http.NewRequest(method, server.URL+path, &body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Session-ID", session)
		req.Header.Set("Content-Type", contentType)
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != status {
			t.Fatalf("%s %s returned %d, want %d: %.512s", method, path, res.StatusCode, status, data)
		}
		if target != nil {
			var envelope struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(data, &envelope); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(envelope.Data, target); err != nil {
				t.Fatalf("%v: %s", err, data)
			}
		}
		return data
	}
	type layerList struct {
		Layers []*models.MapLayer `json:"layers"`
	}
	var initial layerList
	request(sid, "GET", "/api/overlays", "", "", 200, &initial)
	if initial.Layers == nil || len(initial.Layers) != 0 {
		t.Fatalf("invalid empty layers: %+v", initial)
	}
	var imported struct {
		layerList
		DatasetID string `json:"dataset_id"`
	}
	request(sid, "POST", "/api/overlays/import", "points.geojson", overlayPoints, 201, &imported)
	if len(imported.Layers) != 1 || imported.DatasetID == "" {
		t.Fatalf("invalid import: %+v", imported)
	}
	layer := imported.Layers[0]
	if layer.Metadata["overlay_workspace_only"] != true || layer.Metadata["vector_tiles"] != nil {
		t.Fatalf("invalid overlay metadata: %+v", layer.Metadata)
	}
	var mainLayers layerList
	mainPath := "/api/maps/" + sid + "/layers"
	request(sid, "GET", mainPath, "", "", 200, &mainLayers)
	if len(mainLayers.Layers) != 0 {
		t.Fatal("prepared overlay leaked into main map")
	}
	mapPath := "/api/overlays/" + layer.LayerID + "/map"
	request(other, "POST", mapPath, "", "", 404, nil)
	for range 2 {
		request(sid, "POST", mapPath, "", "", 200, nil)
	}
	request(sid, "GET", mainPath, "", "", 200, &mainLayers)
	if len(mainLayers.Layers) != 1 || mainLayers.Layers[0].LayerID != layer.LayerID {
		t.Fatal("main map did not reference original layer")
	}
	layerPath := "/api/layers/" + layer.LayerID
	request(other, "GET", mainPath, "", "", 404, nil)
	request(other, "GET", "/maps/"+sid+"/layers", "", "", 404, nil)
	request(other, "GET", "/api/workspaces/"+sid+"/layers", "", "", 404, nil)
	request(other, "GET", layerPath+"/features", "", "", 404, nil)
	request(other, "PUT", layerPath+"/style", "", `{"style_type":"single","style_config":{"color":"#ffffff"}}`, 404, nil)
	request(sid, "PUT", layerPath+"/style", "", `{"style_type":"single","style_config":{"color":"#123456"}}`, 200, nil)
	var features struct {
		Features []struct {
			ID string `json:"id"`
		} `json:"features"`
	}
	request(sid, "GET", layerPath+"/features", "", "", 200, &features)
	if len(features.Features) != 1 || features.Features[0].ID == "" {
		t.Fatalf("invalid imported features: %+v", features)
	}
	request(other, "PUT", "/api/features/"+features.Features[0].ID, "", `{"geometry":{"type":"Point","coordinates":[0,0]}}`, 404, nil)
	request(sid, "PUT", "/api/features/"+features.Features[0].ID, "", `{"geometry":{"type":"Point","coordinates":[9,48]}}`, 200, nil)
	var updated models.VectorFeature
	request(sid, "GET", "/api/features/"+features.Features[0].ID, "", "", 200, &updated)
	if string(updated.Geometry.Coordinates) != "[9,48]" {
		t.Fatalf("geometry was not updated: %s", updated.Geometry.Coordinates)
	}
	request(sid, "GET", "/api/overlays", "", "", 200, &initial)
	if len(initial.Layers) != 1 || initial.Layers[0].Style.StyleConfig["color"] != "#123456" {
		t.Fatalf("overlays did not observe the updated style: %+v", initial.Layers)
	}
	for range 2 {
		request(sid, "DELETE", mapPath, "", "", 200, nil)
	}
	request(sid, "POST", mapPath, "", "", 200, nil)
	request(sid, "DELETE", "/api/layers/"+layer.LayerID, "", "", 200, nil)
	request(sid, "GET", "/api/overlays", "", "", 200, &initial)
	if len(initial.Layers) != 1 || initial.Layers[0].Metadata["overlay_workspace_only"] != true {
		t.Fatal("main removal deleted the overlay")
	}
	for _, rejected := range []struct{ filename, payload string }{
		{"renamed.kml", overlayPoints}, {"renamed.json", overlayPoints}, {"broken.geojson", "not geojson"},
	} {
		request(sid, "POST", "/api/overlays/import", rejected.filename, rejected.payload, 400, nil)
	}
	if _, err := repo.GetDataset(sid, imported.DatasetID); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(sm.GetDatasetDir(sid, imported.DatasetID)))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != imported.DatasetID {
		t.Fatalf("unexpected source directories: %v", entries)
	}
	exportRequest, _ := json.Marshal(map[string]any{
		"workspace_id": sid, "dataset_id": imported.DatasetID,
		"layer_stack": []map[string]string{{"kind": "vector", "id": imported.DatasetID, "name": "points"}},
	})
	request(sid, "POST", "/api/export/custom-local-tiles", "", string(exportRequest), 400, nil)

	var job models.ProcessingJob
	process, _ := json.Marshal(map[string]any{
		"algorithm_name": "centroid", "map_id": sid, "output_name": "Overlay centroids",
		"input_layer_ids": []string{layer.LayerID}, "output_scope": "overlays",
	})
	foreignProcess, _ := json.Marshal(map[string]any{
		"algorithm_name": "centroid", "map_id": other, "output_name": "Foreign centroids",
		"input_layer_ids": []string{layer.LayerID}, "output_scope": "overlays",
	})
	request(other, "POST", "/api/processing/execute", "", string(foreignProcess), 404, nil)
	request(other, "POST", "/api/processing/execute", "", string(process), 400, nil)
	request(sid, "POST", "/api/processing/execute", "", string(process), 202, &job)
	request(sid, "GET", "/api/overlays", "", "", 200, &initial)
	if len(initial.Layers) != 2 {
		t.Fatalf("processing output missing from overlays: status=%s layers=%+v", job.Status, initial.Layers)
	}
	request(sid, "GET", mainPath, "", "", 200, &mainLayers)
	if len(mainLayers.Layers) != 0 {
		t.Fatal("prepared processing output leaked into main map")
	}
	request(sid, "DELETE", "/api/overlays/"+layer.LayerID, "", "", 200, nil)
	if _, err := repo.GetDataset(sid, imported.DatasetID); err != nil {
		t.Fatal("overlay deletion removed original source")
	}
	request(sid, "DELETE", "/api/datasets/"+imported.DatasetID+"?force=true", "", "", 200, nil)

	var kml layerList
	request(sid, "POST", "/api/overlays/import", "route.kml", `<kml xmlns="http://www.opengis.net/kml/2.2"><Document><Placemark><name>Route</name><LineString><coordinates>8,47 9,48</coordinates></LineString></Placemark></Document></kml>`, 201, &kml)
	if len(kml.Layers) != 1 || kml.Layers[0].FeatureCount != 1 {
		t.Fatalf("KML features missing: %+v", kml)
	}
	kmlID := kml.Layers[0].LayerID
	kmlPath := "/api/layers/" + kmlID
	request(sid, "POST", "/api/overlays/"+kmlID+"/map", "", "", 200, nil)
	request(sid, "GET", kmlPath+"/features", "", "", 200, &features)
	request(sid, "PUT", "/api/features/"+features.Features[0].ID, "", `{"geometry":{"type":"LineString","coordinates":[[10,48],[11,49]]}}`, 200, nil)
	request(sid, "PUT", kmlPath+"/style", "", `{"style_type":"single","style_config":{"color":"#ff0000"}}`, 200, nil)
	activeExport, _ := json.Marshal(map[string]any{
		"workspace_id": sid, "min_zoom": 0, "max_zoom": 1,
		"layer_stack": []map[string]string{{"kind": "vector", "id": kmlID}},
	})
	zipBytes := request(sid, "POST", "/api/export/custom-local-tiles", "", string(activeExport), 200, nil)
	assertOverlayTileExport(t, zipBytes)
	var raster models.MapLayer
	request(sid, "POST", mainPath, "", `{"layer_name":"Raster","layer_type":"raster","geometry_type":"Raster"}`, 201, &raster)

	python := filepath.Join("..", ".venv", "Scripts", "python.exe")
	if _, err := os.Stat(python); err != nil {
		python = "python"
	}
	gpkgPath := filepath.Join(t.TempDir(), "overlays.gpkg")
	coordinatePath := filepath.Join(filepath.Dir(gpkgPath), "coordinate-only.gpkg")
	tablePath := filepath.Join(filepath.Dir(gpkgPath), "nonspatial.gpkg")
	cmd := exec.Command(python, "-c", `
import geopandas as gpd
from shapely.geometry import LineString, Point
import sqlite3, sys
gpd.GeoDataFrame({"route": ["A"]}, geometry=[LineString([(8, 47), (9, 48)])], crs=4326).to_file(sys.argv[1], layer="routes", driver="GPKG")
gpd.GeoDataFrame({"value": range(25001)}, geometry=[Point(8, 47)] * 25001, crs=4326).to_file(sys.argv[1], layer="stations", driver="GPKG")
with sqlite3.connect(sys.argv[1]) as db:
    db.executescript("CREATE TABLE coordinate_table (lon REAL, lat REAL); INSERT INTO coordinate_table VALUES (8, 47), (8, 47);")
    for target, coordinates in [(sys.argv[2], True), (sys.argv[3], False)]:
        with sqlite3.connect(target) as out:
            db.backup(out)
            out.executescript("""DROP TABLE routes; DROP TABLE stations;
                DELETE FROM gpkg_geometry_columns; DELETE FROM gpkg_contents;
                DROP TABLE gpkg_extensions;""")
            if not coordinates:
                out.executescript("DROP TABLE coordinate_table; CREATE TABLE lookup (label TEXT); INSERT INTO lookup VALUES ('x');")
`, gpkgPath, coordinatePath, tablePath)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("write GPKG fixture: %v: %s", err, output)
	}
	gpkgBytes, err := os.ReadFile(gpkgPath)
	if err != nil {
		t.Fatal(err)
	}
	coordinateBytes, err := os.ReadFile(coordinatePath)
	if err != nil {
		t.Fatal(err)
	}
	var coordinates layerList
	request(sid, "POST", "/api/overlays/import", "coordinate-only.gpkg", string(coordinateBytes), 201, &coordinates)
	if len(coordinates.Layers) != 1 || coordinates.Layers[0].FeatureCount != 2 {
		t.Fatalf("coordinates-only GeoPackage was not fully imported: %+v", coordinates.Layers)
	}
	coordinateID := coordinates.Layers[0].LayerID
	reorder, _ := json.Marshal(map[string]any{"layer_ids": []string{coordinateID, kmlID}})
	request(sid, "PUT", mainPath+"/order", "", string(reorder), 200, nil)
	for range 3 {
		request(sid, "GET", mainPath, "", "", 200, &mainLayers)
		if len(mainLayers.Layers) != 2 || mainLayers.Layers[0].LayerID != raster.LayerID ||
			mainLayers.Layers[0].DisplayOrder != raster.DisplayOrder || mainLayers.Layers[1].LayerID != kmlID {
			t.Fatalf("overlay reorder changed unrelated raster position: %+v", mainLayers.Layers)
		}
	}
	reorder, _ = json.Marshal(map[string]any{"layer_ids": []string{kmlID, raster.LayerID}})
	request(sid, "PUT", mainPath+"/order", "", string(reorder), 200, nil)
	request(sid, "GET", "/api/overlays", "", "", 200, &initial)
	for _, overlay := range initial.Layers {
		if overlay.LayerID == coordinateID && overlay.DisplayOrder != raster.DisplayOrder-1 {
			t.Fatalf("main reorder moved a hidden prepared overlay: %+v", overlay)
		}
	}
	tableBytes, err := os.ReadFile(tablePath)
	if err != nil {
		t.Fatal(err)
	}
	request(sid, "POST", "/api/overlays/import", "nonspatial.gpkg", string(tableBytes), 400, nil)
	var retainedFiles struct {
		Files []struct{ Filename string } `json:"files"`
	}
	request(sid, "GET", "/api/overlays", "", "", 200, &retainedFiles)
	if len(retainedFiles.Files) != 2 {
		t.Fatalf("nonspatial import left source registrations: %+v", retainedFiles)
	}
	entries, err = os.ReadDir(filepath.Dir(sm.GetDatasetDir(sid, imported.DatasetID)))
	if err != nil || len(entries) != 2 {
		t.Fatalf("nonspatial import left source files: %v (%v)", entries, err)
	}
	var gpkg struct {
		layerList
		DatasetID string `json:"dataset_id"`
	}
	request(sid, "POST", "/api/overlays/import", "overlays.gpkg", string(gpkgBytes), 201, &gpkg)
	counts := map[string]int{}
	for _, imported := range gpkg.Layers {
		if imported.Metadata["vector_tiles"] != nil {
			t.Fatal("editable GeoPackage layer has MVT metadata")
		}
		counts[imported.LayerName] = imported.FeatureCount
	}
	if len(counts) != 3 || counts["routes"] != 1 || counts["stations"] != 25001 || counts["coordinate_table"] != 2 {
		t.Fatalf("unexpected GeoPackage counts: %+v", counts)
	}
	request(sid, "DELETE", "/api/datasets/"+gpkg.DatasetID, "", "", 409, nil)
	request(sid, "DELETE", "/api/datasets/"+gpkg.DatasetID+"?force=true", "", "", 200, nil)
	for _, imported := range gpkg.Layers {
		request(sid, "GET", "/api/layers/"+imported.LayerID, "", "", 404, nil)
	}
	request(sid, "GET", "/api/layers/"+kml.Layers[0].LayerID, "", "", 200, nil)
}

func assertOverlayTileExport(t *testing.T, raw []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := archive.Open("metadata.json")
	if err != nil {
		t.Fatal(err)
	}
	var extent struct{ Bounds []float64 }
	err = json.NewDecoder(metadata).Decode(&extent)
	metadata.Close()
	if err != nil || !slices.Equal(extent.Bounds, []float64{10, 48, 11, 49}) {
		t.Fatalf("export used pre-edit bounds: %+v (%v)", extent, err)
	}
	for _, entry := range archive.File {
		if !strings.HasSuffix(entry.Name, ".png") {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		image, err := png.Decode(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		for y := image.Bounds().Min.Y; y < image.Bounds().Max.Y; y++ {
			for x := image.Bounds().Min.X; x < image.Bounds().Max.X; x++ {
				red, green, blue, alpha := image.At(x, y).RGBA()
				if alpha > 0 && red > 0 && green == 0 && blue == 0 {
					return
				}
			}
		}
	}
	t.Fatal("export did not render the edited red line")
}
