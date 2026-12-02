package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
)

const MTMapFormatID = "veracity-mtmap"
const MTMapSchemaVersion = 1

type MTMapExportRequest struct {
	Name        string   `json:"name,omitempty"`
	WorkspaceID string   `json:"workspace_id,omitempty"`
	DatasetID   string   `json:"dataset_id,omitempty"`
	LayerOrder  []string `json:"layer_order,omitempty"`
	MinZoom     int      `json:"min_zoom,omitempty"`
	MaxZoom     int      `json:"max_zoom,omitempty"`
}

type MTMapManifest struct {
	Format        string              `json:"format"`
	SchemaVersion int                 `json:"schema_version"`
	Name          string              `json:"name"`
	CreatedAt     string              `json:"created_at"`
	CRS           string              `json:"crs"`
	Bounds        []float64           `json:"bounds,omitempty"`
	Zoom          map[string]int      `json:"zoom"`
	Rasters       []MTMapRasterEntry  `json:"rasters,omitempty"`
	Overlays      []MTMapOverlayEntry `json:"overlays,omitempty"`
	Buildings     []*models.Building  `json:"buildings,omitempty"`
	IconPoints    []*models.IconPoint `json:"icon_points,omitempty"`
	Resources     []string            `json:"resources"`
}

type MTMapRasterEntry struct {
	DatasetID       string                 `json:"dataset_id"`
	Filename        string                 `json:"filename"`
	ResourcePath    string                 `json:"resource_path"`
	CPPath          string                 `json:"control_points_path,omitempty"`
	TileURLTemplate string                 `json:"tile_url_template,omitempty"`
	Bounds          []float64              `json:"bounds,omitempty"`
	CRS             string                 `json:"crs"`
	GeorefStatus    string                 `json:"georeference_status"`
	Metadata        map[string]interface{} `json:"metadata,omitempty"`
	MapLayer        map[string]interface{} `json:"map_layer,omitempty"`
}

type MTMapOverlayEntry struct {
	LayerID      string                 `json:"layer_id"`
	Name         string                 `json:"name"`
	LayerType    string                 `json:"layer_type"`
	GeometryType string                 `json:"geometry_type"`
	CRS          string                 `json:"crs"`
	Visible      bool                   `json:"visible"`
	Opacity      float64                `json:"opacity"`
	DisplayOrder int                    `json:"display_order"`
	Bounds       []float64              `json:"bounds,omitempty"`
	Style        *models.LayerStyle     `json:"style,omitempty"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
	ResourcePath string                 `json:"resource_path"`
	FeatureCount int                    `json:"feature_count"`
}

type MTMapOpenResult struct {
	WorkspaceID       string   `json:"workspace_id"`
	Name              string   `json:"name"`
	PrimaryDatasetID  string   `json:"primary_dataset_id,omitempty"`
	RestoredRasters   int      `json:"restored_rasters"`
	RestoredOverlays  int      `json:"restored_overlays"`
	RestoredBuildings int      `json:"restored_buildings"`
	RestoredIcons     int      `json:"restored_icons"`
	OverlayLayerIDs   []string `json:"overlay_layer_ids,omitempty"`
}

// ExportMTMapPackage compiles the active temporary workspace into a self-contained,
// validated .mtmap ZIP archive that can be reopened offline without server-side datasets.
func ExportMTMapPackage(
	ctx context.Context,
	repo *repository.SessionRepository,
	gisRepo repository.GISRepo,
	sessionID string,
	req MTMapExportRequest,
) ([]byte, string, error) {
	if repo == nil || strings.TrimSpace(sessionID) == "" {
		return nil, "", fmt.Errorf("active workspace session is required")
	}
	sess, err := repo.GetSession(sessionID)
	if err != nil || sess == nil {
		return nil, "", fmt.Errorf("workspace session not found")
	}

	wsCfg, _ := repo.WorkspaceConfiguration(sessionID)
	mapName := strings.TrimSpace(req.Name)
	if mapName == "" && wsCfg != nil {
		if n, ok := wsCfg["name"].(string); ok {
			mapName = strings.TrimSpace(n)
		}
	}
	if mapName == "" {
		mapName = "Veracity Map"
	}

	minZ := req.MinZoom
	maxZ := req.MaxZoom
	if maxZ <= 0 {
		maxZ = 18
	}

	datasets, _ := repo.ListDatasets(sessionID)
	buildings, _ := repo.ListBuildings(sessionID)
	iconPoints, _ := repo.ListIconPoints(sessionID, "", "")
	var gisLayers []*models.MapLayer
	if gisRepo != nil {
		gisLayers, _ = gisRepo.GetLayers(ctx, sessionID)
	}

	var unionBounds []float64
	expand := func(b []float64) {
		if len(b) != 4 {
			return
		}
		if len(unionBounds) != 4 {
			unionBounds = []float64{b[0], b[1], b[2], b[3]}
			return
		}
		if b[0] < unionBounds[0] {
			unionBounds[0] = b[0]
		}
		if b[1] < unionBounds[1] {
			unionBounds[1] = b[1]
		}
		if b[2] > unionBounds[2] {
			unionBounds[2] = b[2]
		}
		if b[3] > unionBounds[3] {
			unionBounds[3] = b[3]
		}
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	resources := make([]string, 0)
	addJSON := func(zipPath string, v interface{}) error {
		w, wErr := zw.Create(zipPath)
		if wErr != nil {
			return wErr
		}
		b, mErr := json.MarshalIndent(v, "", "  ")
		if mErr != nil {
			return mErr
		}
		if _, wErr = w.Write(b); wErr != nil {
			return wErr
		}
		resources = append(resources, zipPath)
		return nil
	}
	addBytes := func(zipPath string, data []byte) error {
		w, wErr := zw.Create(zipPath)
		if wErr != nil {
			return wErr
		}
		if _, wErr = w.Write(data); wErr != nil {
			return wErr
		}
		resources = append(resources, zipPath)
		return nil
	}

	rasterEntries := make([]MTMapRasterEntry, 0)
	for _, ds := range datasets {
		if ds == nil || ds.StoragePath == "" {
			continue
		}
		srcPath := ds.StoragePath
		if ds.ProcessedPath != "" && fileExists(ds.ProcessedPath) {
			// Preserve original raster; if processed exists and original is missing, fallback
			if !fileExists(srcPath) {
				srcPath = ds.ProcessedPath
			}
		}
		raw, rErr := os.ReadFile(srcPath)
		if rErr != nil {
			continue
		}
		baseName := filepath.Base(ds.Filename)
		if baseName == "" || baseName == "." {
			baseName = ds.ID + ".png"
		}
		resPath := path.Join("resources", "rasters", ds.ID+"_"+baseName)
		if err := addBytes(resPath, raw); err != nil {
			return nil, "", err
		}

		var cpPath string
		if cps, cpErr := repo.ListControlPoints(sessionID, ds.ID); cpErr == nil && len(cps) > 0 {
			cpPath = path.Join("resources", "control_points", ds.ID+".json")
			if err := addJSON(cpPath, cps); err != nil {
				return nil, "", err
			}
		}

		b := extractDatasetBounds(ds)
		expand(b)
		crs := "EPSG:4326"
		if ds.ExtractedMetadata != nil {
			if c, ok := ds.ExtractedMetadata["crs"].(string); ok && c != "" {
				crs = c
			}
		}

		// Bundle pre-rendered XYZ tiles from tiles_xyz/ if present for offline tile viewing
		var tileTmpl string
		tilesDir := filepath.Join(filepath.Dir(srcPath), "tiles_xyz")
		if dirExists(tilesDir) {
			bundledTiles := 0
			_ = filepath.Walk(tilesDir, func(tp string, info os.FileInfo, wErr error) error {
				if wErr != nil || info == nil || info.IsDir() {
					return nil
				}
				ext := strings.ToLower(filepath.Ext(info.Name()))
				if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
					return nil
				}
				rel, rErr := filepath.Rel(tilesDir, tp)
				if rErr != nil {
					return nil
				}
				tb, rErr := os.ReadFile(tp)
				if rErr != nil {
					return nil
				}
				zipTilePath := path.Join("tiles", "raster", ds.ID, filepath.ToSlash(rel))
				if addBytes(zipTilePath, tb) == nil {
					bundledTiles++
				}
				return nil
			})
			if bundledTiles > 0 {
				tileTmpl = path.Join("tiles", "raster", ds.ID, "{z}", "{x}", "{y}.png")
			}
		}

		rasterEntries = append(rasterEntries, MTMapRasterEntry{
			DatasetID:       ds.ID,
			Filename:        ds.Filename,
			ResourcePath:    resPath,
			CPPath:          cpPath,
			TileURLTemplate: tileTmpl,
			Bounds:          b,
			CRS:             crs,
			GeorefStatus:    ds.GeoreferenceStatus,
			Metadata:        ds.ExtractedMetadata,
			MapLayer:        ds.MapLayer,
		})
	}

	overlayEntries := make([]MTMapOverlayEntry, 0)
	for _, lyr := range gisLayers {
		if lyr == nil {
			continue
		}
		var feats []*models.VectorFeature
		if gisRepo != nil {
			feats, _ = gisRepo.GetFeatures(ctx, lyr.LayerID, nil)
		}
		fcFeatures := make([]map[string]interface{}, 0, len(feats))
		for _, f := range feats {
			if f == nil {
				continue
			}
			fcFeatures = append(fcFeatures, map[string]interface{}{
				"type":       "Feature",
				"id":         f.FeatureID,
				"geometry":   f.Geometry,
				"properties": f.Properties,
			})
		}
		fc := map[string]interface{}{
			"type":     "FeatureCollection",
			"features": fcFeatures,
		}
		safeLyr := safeStem(lyr.LayerName)
		if safeLyr == "" {
			safeLyr = lyr.LayerID
		}
		ovPath := path.Join("overlays", fmt.Sprintf("%s_%s.geojson", safeLyr, lyr.LayerID))
		if err := addJSON(ovPath, fc); err != nil {
			return nil, "", err
		}
		expand(lyr.Bounds)
		overlayEntries = append(overlayEntries, MTMapOverlayEntry{
			LayerID:      lyr.LayerID,
			Name:         lyr.LayerName,
			LayerType:    lyr.LayerType,
			GeometryType: lyr.GeometryType,
			CRS:          lyr.CRS,
			Visible:      lyr.IsVisible,
			Opacity:      lyr.Opacity,
			DisplayOrder: lyr.DisplayOrder,
			Bounds:       lyr.Bounds,
			Style:        lyr.Style,
			Metadata:     lyr.Metadata,
			ResourcePath: ovPath,
			FeatureCount: len(fcFeatures),
		})
	}

	if err := addJSON("metadata/map.json", map[string]interface{}{
		"name":       mapName,
		"created_at": time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		return nil, "", err
	}
	if err := addJSON("metadata/bounds.json", map[string]interface{}{
		"bounds": unionBounds,
		"crs":    "EPSG:4326",
	}); err != nil {
		return nil, "", err
	}
	if err := addJSON("metadata/crs.json", map[string]interface{}{
		"crs":        "EPSG:4326",
		"tile_crs":   "EPSG:3857",
		"projection": "WGS84",
	}); err != nil {
		return nil, "", err
	}
	settingsDoc := map[string]interface{}{
		"layer_order": req.LayerOrder,
	}
	if wsCfg != nil {
		if cam, ok := wsCfg["camera"]; ok {
			settingsDoc["camera"] = cam
		}
		if av, ok := wsCfg["active_view"]; ok {
			settingsDoc["active_view"] = av
		}
		if len(req.LayerOrder) == 0 {
			if lo, ok := wsCfg["layer_order"]; ok {
				settingsDoc["layer_order"] = lo
			}
		}
	}
	if err := addJSON("metadata/settings.json", settingsDoc); err != nil {
		return nil, "", err
	}
	if err := addJSON("styles/style.json", map[string]interface{}{
		"version": 8,
		"name":    mapName,
		"sources": map[string]interface{}{},
		"layers":  []interface{}{},
	}); err != nil {
		return nil, "", err
	}
	if len(buildings) > 0 {
		if err := addJSON("buildings/buildings.json", buildings); err != nil {
			return nil, "", err
		}
	}
	if len(iconPoints) > 0 {
		if err := addJSON("icons/icon_points.json", iconPoints); err != nil {
			return nil, "", err
		}
	}

	manifest := MTMapManifest{
		Format:        MTMapFormatID,
		SchemaVersion: MTMapSchemaVersion,
		Name:          mapName,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		CRS:           "EPSG:4326",
		Bounds:        unionBounds,
		Zoom:          map[string]int{"min": minZ, "max": maxZ},
		Rasters:       rasterEntries,
		Overlays:      overlayEntries,
		Buildings:     buildings,
		IconPoints:    iconPoints,
		Resources:     append([]string{}, resources...),
	}
	if err := addJSON("manifest.json", manifest); err != nil {
		return nil, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}

	outBytes := buf.Bytes()
	if err := ValidateMTMapPackage(outBytes); err != nil {
		return nil, "", fmt.Errorf("mtmap verification failed: %w", err)
	}
	filename := safeStem(mapName)
	if filename == "" {
		filename = "veracity_map"
	}
	return outBytes, filename + ".mtmap", nil
}

// ValidateMTMapPackage verifies ZIP integrity, manifest schema, and all referenced resource paths.
func ValidateMTMapPackage(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid zip archive: %w", err)
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		if strings.Contains(f.Name, "..") || strings.HasPrefix(f.Name, "/") || strings.HasPrefix(f.Name, "\\") {
			return fmt.Errorf("unsafe archive entry path: %s", f.Name)
		}
		entries[f.Name] = f
	}
	mf, ok := entries["manifest.json"]
	if !ok {
		return fmt.Errorf("manifest.json missing")
	}
	rc, err := mf.Open()
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(rc, 10<<20))
	_ = rc.Close()
	if err != nil {
		return err
	}
	var manifest MTMapManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("invalid manifest.json: %w", err)
	}
	if manifest.Format != MTMapFormatID {
		return fmt.Errorf("unexpected package format %q", manifest.Format)
	}
	for _, required := range []string{"metadata/map.json", "metadata/bounds.json", "metadata/crs.json"} {
		if _, exists := entries[required]; !exists {
			return fmt.Errorf("required package file %q missing", required)
		}
	}
	for _, rp := range manifest.Resources {
		if _, exists := entries[rp]; !exists {
			return fmt.Errorf("manifest resource %q missing from archive", rp)
		}
	}
	return nil
}

// OpenMTMapPackage restores a .mtmap package into the active temporary workspace without
// requiring any original server-side datasets.
func OpenMTMapPackage(
	ctx context.Context,
	repo *repository.SessionRepository,
	gisRepo repository.GISRepo,
	tempDir string,
	sessionID string,
	data []byte,
) (*MTMapOpenResult, error) {
	if err := ValidateMTMapPackage(data); err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	readEntry := func(p string) ([]byte, error) {
		f, ok := entries[p]
		if !ok {
			return nil, fmt.Errorf("entry %s not found", p)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, 256<<20))
	}

	mBytes, err := readEntry("manifest.json")
	if err != nil {
		return nil, err
	}
	var manifest MTMapManifest
	if err := json.Unmarshal(mBytes, &manifest); err != nil {
		return nil, err
	}

	res := &MTMapOpenResult{
		WorkspaceID: sessionID,
		Name:        manifest.Name,
	}

	// Restore rasters + control points into temporary session directory
	for _, r := range manifest.Rasters {
		rawImg, err := readEntry(r.ResourcePath)
		if err != nil {
			continue
		}
		newDSID := newPublishID("ds")
		dsDir := filepath.Join(tempDir, sessionID, "datasets", newDSID)
		if err := os.MkdirAll(dsDir, 0755); err != nil {
			continue
		}
		fname := filepath.Base(r.Filename)
		if fname == "" || fname == "." {
			fname = newDSID + ".png"
		}
		dstImg := filepath.Join(dsDir, fname)
		if err := os.WriteFile(dstImg, rawImg, 0644); err != nil {
			continue
		}
		ds := &models.Dataset{
			ID:                 newDSID,
			SessionID:          sessionID,
			Filename:           fname,
			FileSize:           int64(len(rawImg)),
			StoragePath:        dstImg,
			GeoreferenceStatus: r.GeorefStatus,
			ExtractedMetadata:  r.Metadata,
			MapLayer:           r.MapLayer,
			CreatedAt:          time.Now().UTC(),
			UpdatedAt:          time.Now().UTC(),
		}
		if err := repo.InsertDataset(sessionID, ds); err != nil {
			continue
		}
		if res.PrimaryDatasetID == "" {
			res.PrimaryDatasetID = newDSID
		}
		if r.CPPath != "" {
			if cpRaw, cpErr := readEntry(r.CPPath); cpErr == nil {
				var cps []models.ControlPoint
				if json.Unmarshal(cpRaw, &cps) == nil {
					for i := range cps {
						cps[i].DatasetID = newDSID
						_ = repo.InsertControlPoint(sessionID, newDSID, &cps[i])
					}
				}
			}
		}
		res.RestoredRasters++
	}

	// Restore GeoJSON overlays + features into temporary GIS repository
	if gisRepo != nil {
		for _, ov := range manifest.Overlays {
			ovRaw, err := readEntry(ov.ResourcePath)
			if err != nil {
				continue
			}
			var fc struct {
				Features []struct {
					ID         string                 `json:"id"`
					Geometry   models.GeoJSONGeometry `json:"geometry"`
					Properties map[string]interface{} `json:"properties"`
				} `json:"features"`
			}
			if err := json.Unmarshal(ovRaw, &fc); err != nil {
				continue
			}
			lyr, err := gisRepo.CreateLayer(ctx, models.CreateLayerRequest{
				MapID:        sessionID,
				LayerName:    ov.Name,
				LayerType:    firstNonEmptyBase(ov.LayerType, "vector"),
				GeometryType: firstNonEmptyBase(ov.GeometryType, "Geometry"),
				CRS:          firstNonEmptyBase(ov.CRS, "EPSG:4326"),
				Bounds:       ov.Bounds,
			})
			if err != nil || lyr == nil {
				continue
			}
			newLyrID := lyr.LayerID
			batch := make([]models.BatchFeatureItem, 0, len(fc.Features))
			for _, f := range fc.Features {
				gBytes, _ := json.Marshal(f.Geometry)
				batch = append(batch, models.BatchFeatureItem{
					Request: models.CreateFeatureRequest{
						LayerID:    newLyrID,
						Geometry:   f.Geometry,
						Properties: f.Properties,
					},
					WKT:  string(gBytes),
					SRID: 4326,
				})
			}
			if len(batch) > 0 {
				_, _ = gisRepo.CreateFeatureBatch(ctx, "", batch)
			}
			if ov.Style != nil {
				_, _ = gisRepo.UpsertLayerStyle(ctx, newLyrID, firstNonEmptyBase(ov.Style.StyleType, "simple"), ov.Style.StyleConfig, ov.Style.MapLibreStyle)
			}
			res.RestoredOverlays++
			res.OverlayLayerIDs = append(res.OverlayLayerIDs, newLyrID)
		}
	}

	// Restore buildings and icon points
	for _, bPtr := range manifest.Buildings {
		if bPtr == nil {
			continue
		}
		b := *bPtr
		b.SessionID = sessionID
		if _, err := repo.CreateBuilding(sessionID, &b); err == nil {
			res.RestoredBuildings++
		}
	}
	for _, ipPtr := range manifest.IconPoints {
		if ipPtr == nil {
			continue
		}
		ip := *ipPtr
		if _, err := repo.CreateIconPoint(sessionID, &ip); err == nil {
			res.RestoredIcons++
		}
	}

	// Restore workspace configuration (name + settings)
	if settingsRaw, err := readEntry("metadata/settings.json"); err == nil {
		var sDoc struct {
			Camera     map[string]interface{} `json:"camera"`
			LayerOrder []string               `json:"layer_order"`
			ActiveView string                 `json:"active_view"`
		}
		if json.Unmarshal(settingsRaw, &sDoc) == nil {
			patch := map[string]interface{}{"name": manifest.Name}
			if res.PrimaryDatasetID != "" {
				patch["primary_dataset_id"] = res.PrimaryDatasetID
			}
			if sDoc.Camera != nil {
				patch["camera"] = sDoc.Camera
			}
			if len(sDoc.LayerOrder) > 0 {
				patch["layer_order"] = sDoc.LayerOrder
			}
			if sDoc.ActiveView != "" {
				patch["active_view"] = sDoc.ActiveView
			}
			_, _ = repo.PatchWorkspaceConfiguration(sessionID, patch)
		}
	}

	return res, nil
}
