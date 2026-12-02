package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/storage"
)

// TileConfigRasterLayer defines one raster layer in tile_config.json
type TileConfigRasterLayer struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Format     string    `json:"format"`
	TileURL    string    `json:"tile_url"`
	Bounds     []float64 `json:"bounds"`
	MinZoom    int       `json:"min_zoom"`
	MaxZoom    int       `json:"max_zoom"`
	Opacity    float64   `json:"opacity"`
	Visible    bool      `json:"visible"`
	BuildingID string    `json:"building_id,omitempty"`
	FloorLevel int       `json:"floor_level,omitempty"`
	FloorLabel string    `json:"floor_label,omitempty"`
}

// TileConfigVectorLayer defines one vector layer in tile_config.json
type TileConfigVectorLayer struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Format       string    `json:"format"`
	TileURL      string    `json:"tile_url"`
	GeoJSONURL   string    `json:"geojson_url,omitempty"`
	Bounds       []float64 `json:"bounds,omitempty"`
	MinZoom      int       `json:"min_zoom"`
	MaxZoom      int       `json:"max_zoom"`
	GeometryType string    `json:"geometry_type,omitempty"`
	FeatureCount int       `json:"feature_count,omitempty"`
	Visible      bool      `json:"visible"`
}

// TileConfigBuilding defines a building with floor associations
type TileConfigBuilding struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Floors []TileConfigFloor `json:"floors"`
}

// TileConfigFloor defines a floor with associated layer IDs
type TileConfigFloor struct {
	Level          int      `json:"level"`
	Name           string   `json:"name"`
	RasterLayerID  string   `json:"raster_layer_id,omitempty"`
	VectorLayerIDs []string `json:"vector_layer_ids,omitempty"`
}

// CustomLocalTilesConfig defines the master schema for tile_config.json
type CustomLocalTilesConfig struct {
	Name             string                  `json:"name"`
	Format           string                  `json:"format"`
	Version          string                  `json:"version"`
	Generator        string                  `json:"generator"`
	CreatedAt        string                  `json:"created_at"`
	Bounds           []float64               `json:"bounds"`
	Center           []float64               `json:"center"`
	InitialZoom      int                     `json:"initial_zoom"`
	MinZoom          int                     `json:"min_zoom"`
	MaxZoom          int                     `json:"max_zoom"`
	TileSize         int                     `json:"tile_size"`
	CRS              string                  `json:"crs"`
	BoundsCRS        string                  `json:"bounds_crs"`
	TileScheme       string                  `json:"tile_scheme"`
	RasterLayers     []TileConfigRasterLayer `json:"raster_layers"`
	VectorLayers     []TileConfigVectorLayer `json:"vector_layers"`
	GeoJSONResources map[string]string       `json:"geojson_resources"`
	Styles           map[string]string       `json:"styles"`
	Assets           map[string]string       `json:"assets"`
	Sources          map[string]string       `json:"sources"`
	Metadata         map[string]string       `json:"metadata"`
	Buildings        []TileConfigBuilding    `json:"buildings,omitempty"`
	Summary          map[string]interface{}  `json:"summary,omitempty"`
}

// GenerateCustomLocalTilesExport packages raster layers, vector layers, GeoJSON metadata,
// custom icons, MapLibre styles, and CRS configurations into Custom_Local_Tiles.zip.
func (s *ExportService) GenerateCustomLocalTilesExport(sessionID, primaryDatasetID string, params SelectiveExportParams) (string, string, error) {
	primaryDs, err := s.repo.GetDataset(sessionID, primaryDatasetID)
	if err != nil || primaryDs == nil || primaryDs.IsOverlaySource() {
		return "", "", fmt.Errorf("DATASET_NOT_FOUND: Primary dataset not found: %w", err)
	}

	exportDir := filepath.Join(s.storage.GetDatasetDir(sessionID, primaryDatasetID), "exports")
	_ = os.MkdirAll(exportDir, 0755)

	opts := params.Options
	if opts == nil {
		opts = DefaultSelectiveExportOptions()
	}

	allBuildings, _ := s.repo.ListBuildings(sessionID)
	allDatasets, _ := s.repo.ListDatasets(sessionID)

	datasetMap := make(map[string]*models.Dataset)
	for _, ds := range allDatasets {
		if ds != nil && !ds.IsOverlaySource() {
			datasetMap[ds.ID] = ds
		}
	}
	if s.repo != nil {
		for _, ds := range s.repo.ListAllDatasets() {
			if ds != nil && !ds.IsOverlaySource() {
				if _, ok := datasetMap[ds.ID]; !ok {
					datasetMap[ds.ID] = ds
				}
			}
		}
	}
	if _, ok := datasetMap[primaryDatasetID]; !ok {
		datasetMap[primaryDatasetID] = primaryDs
	}

	primaryProj, _ := s.repo.GetMapProject(sessionID, primaryDatasetID)

	selectedLayerSet := make(map[string]bool)
	selectedBuildingSet := make(map[string]bool)
	selectedFloorSet := make(map[string]bool)

	for _, bID := range params.BuildingIDs {
		if strings.TrimSpace(bID) != "" {
			selectedBuildingSet[bID] = true
		}
	}
	for _, fID := range params.FloorIDs {
		if strings.TrimSpace(fID) != "" {
			selectedFloorSet[fID] = true
		}
	}
	for _, lID := range params.LayerIDs {
		if strings.TrimSpace(lID) != "" {
			selectedLayerSet[lID] = true
		}
	}

	if len(selectedLayerSet) == 0 {
		if len(selectedBuildingSet) > 0 {
			for _, b := range allBuildings {
				if selectedBuildingSet[b.ID] {
					for _, fl := range b.Floors {
						for _, dID := range fl.DatasetIDs {
							selectedLayerSet[dID] = true
						}
					}
				}
			}
		} else if len(selectedFloorSet) > 0 {
			for _, b := range allBuildings {
				for _, fl := range b.Floors {
					if selectedFloorSet[fl.ID] {
						for _, dID := range fl.DatasetIDs {
							selectedLayerSet[dID] = true
						}
					}
				}
			}
		} else {
			selectedLayerSet[primaryDatasetID] = true
			if primaryProj != nil && primaryProj.Configuration != nil {
				if rawMembers, ok := primaryProj.Configuration["members"].([]interface{}); ok {
					for _, rm := range rawMembers {
						if m, ok := rm.(map[string]interface{}); ok {
							if mID, _ := m["dataset_id"].(string); mID != "" && datasetMap[mID] != nil {
								selectedLayerSet[mID] = true
							}
						}
					}
				}
			}
			for _, ds := range allDatasets {
				if ds != nil && !ds.IsOverlaySource() {
					selectedLayerSet[ds.ID] = true
				}
			}
		}
	}

	projectName := strings.TrimSpace(params.ProjectName)
	if projectName == "" {
		if primaryProj != nil && primaryProj.Name != "" {
			projectName = primaryProj.Name
		} else {
			projectName = strings.TrimSuffix(primaryDs.Filename, filepath.Ext(primaryDs.Filename))
		}
	}

	filename := "Custom_Local_Tiles.zip"
	zipPath := filepath.Join(exportDir, filename)

	tmpDir, err := os.MkdirTemp("", "veracity_custom_local_tiles_*")
	if err != nil {
		return "", "", fmt.Errorf("STORAGE_ERROR: Failed creating temporary export workspace: %w", err)
	}
	defer func() { _ = storage.SafeRemoveAll(tmpDir) }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ProgressManager().StartExport(primaryDatasetID, sessionID, cancel)
	s.ProgressManager().UpdateStage(primaryDatasetID, 1, "Inspecting selected layers", primaryDs.Filename)

	var unionBounds []float64
	expandUnionBounds := func(b []float64) {
		if len(b) != 4 {
			return
		}
		if len(unionBounds) != 4 {
			unionBounds = []float64{b[0], b[1], b[2], b[3]}
		} else {
			unionBounds[0] = math.Min(unionBounds[0], b[0])
			unionBounds[1] = math.Min(unionBounds[1], b[1])
			unionBounds[2] = math.Max(unionBounds[2], b[2])
			unionBounds[3] = math.Max(unionBounds[3], b[3])
		}
	}

	rasterSpecs := make([]map[string]interface{}, 0)
	vectorSpecs := make([]map[string]interface{}, 0)

	orderedIDs := make([]string, 0, len(selectedLayerSet))
	if selectedLayerSet[primaryDatasetID] {
		orderedIDs = append(orderedIDs, primaryDatasetID)
	}
	for id := range selectedLayerSet {
		if id != primaryDatasetID {
			orderedIDs = append(orderedIDs, id)
		}
	}
	if len(orderedIDs) > 1 {
		sort.Strings(orderedIDs[1:])
	}

	vectorPalette := []string{"#2563eb", "#16a34a", "#dc2626", "#9333ea", "#ea580c", "#0891b2"}
	for idx, dsID := range orderedIDs {
		ds := datasetMap[dsID]
		if ds == nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(ds.Filename))
		if ext == "" && ds.StoragePath != "" {
			ext = strings.ToLower(filepath.Ext(ds.StoragePath))
		}
		isVector := ext == ".gpkg" || ext == ".shp" || ext == ".kml" || ext == ".kmz" || ext == ".geojson" || ext == ".osm" || ext == ".pbf"
		if !isVector && ds.ExtractedMetadata != nil {
			if docType, ok := ds.ExtractedMetadata["document_type"].(string); ok && strings.EqualFold(docType, "vector") {
				isVector = true
			} else if comp, ok := ds.ExtractedMetadata["content"].(*models.ContentComposition); ok && comp != nil && comp.HasVector && !comp.HasRaster {
				isVector = true
			}
		}

		dsBounds := extractDatasetBounds(ds)
		if len(dsBounds) == 4 {
			expandUnionBounds(dsBounds)
		}

		if isVector {
			if ds.StoragePath != "" && fileExists(ds.StoragePath) {
				vectorSpecs = append(vectorSpecs, map[string]interface{}{
					"layer_id":     ds.ID,
					"source_file":  ds.StoragePath,
					"source_layer": firstNonEmptyBase(ds.Filename, ds.ID),
					"color":        vectorPalette[idx%len(vectorPalette)],
					"opacity":      1.0,
					"visible":      true,
				})
			}
			continue
		}

		if len(dsBounds) != 4 {
			continue
		}
		renderPath := s.resolveExportRasterPath(ds)
		if renderPath == "" || !fileExists(renderPath) {
			renderPath = ds.StoragePath
		}
		rlSpec := map[string]interface{}{
			"layer_id":   ds.ID,
			"tile_dir":   "",
			"image_path": renderPath,
			"bounds":     dsBounds,
			"opacity":    1.0,
			"visible":    true,
		}
		if ds.ExtractedMetadata != nil {
			if corners, ok := ds.ExtractedMetadata["corners"]; ok && corners != nil {
				rlSpec["corners"] = corners
			}
		}
		rasterSpecs = append(rasterSpecs, rlSpec)
	}

	if len(unionBounds) != 4 {
		bErr := fmt.Errorf("NO_GEOREFERENCED_BOUNDS: Selected layers do not have valid WGS84 geographic bounds")
		s.ProgressManager().FailExport(primaryDatasetID, bErr)
		return "", "", bErr
	}

	var reqMin, reqMax *int
	if opts.ZoomConfig != nil {
		reqMin = opts.ZoomConfig.MinZoom
		reqMax = opts.ZoomConfig.MaxZoom
	}
	minZoom, maxZoom := determineLocalWebTilesZoomRange(unionBounds, reqMin, reqMax)

	s.ProgressManager().UpdateStage(primaryDatasetID, 2, "Rendering Custom Local Tiles", filename)

	specDoc := map[string]interface{}{
		"name":          projectName,
		"bounds":        unionBounds,
		"min_zoom":      minZoom,
		"max_zoom":      maxZoom,
		"layer_order":   []string{"vector", "raster", "base"},
		"raster_layers": rasterSpecs,
		"vector_layers": vectorSpecs,
	}
	specPath := filepath.Join(tmpDir, "spec.json")
	specBytes, err := json.MarshalIndent(specDoc, "", "  ")
	if err != nil {
		s.ProgressManager().FailExport(primaryDatasetID, err)
		return "", "", fmt.Errorf("EXPORT_SPEC_ERROR: %w", err)
	}
	if err := os.WriteFile(specPath, specBytes, 0644); err != nil {
		s.ProgressManager().FailExport(primaryDatasetID, err)
		return "", "", fmt.Errorf("STORAGE_ERROR: Failed writing tile render spec: %w", err)
	}

	pythonExe := "python"
	for _, c := range []string{
		"backend/.venv/Scripts/python.exe",
		".venv/Scripts/python.exe",
		"../.venv/Scripts/python.exe",
		"../backend/.venv/Scripts/python.exe",
		"backend/.venv/bin/python",
		".venv/bin/python",
	} {
		if fileExists(c) {
			pythonExe = c
			break
		}
	}
	scriptPath := "backend/scripts/render_local_webtiles_zip.py"
	if !fileExists(scriptPath) {
		for _, cs := range []string{
			"scripts/render_local_webtiles_zip.py",
			"../scripts/render_local_webtiles_zip.py",
			"../backend/scripts/render_local_webtiles_zip.py",
		} {
			if fileExists(cs) {
				scriptPath = cs
				break
			}
		}
	}

	_ = os.Remove(zipPath)
	cmd := exec.CommandContext(ctx, pythonExe, scriptPath, specPath, zipPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(zipPath)
		if ctx.Err() != nil {
			s.ProgressManager().FailExport(primaryDatasetID, ctx.Err())
			return "", "", fmt.Errorf("EXPORT_CANCELLED: %w", ctx.Err())
		}
		rErr := fmt.Errorf("CUSTOM_LOCAL_TILES_RENDER_FAILED: %v: %s", err, strings.TrimSpace(stderr.String()))
		s.ProgressManager().FailExport(primaryDatasetID, rErr)
		return "", "", rErr
	}

	s.ProgressManager().UpdateStage(primaryDatasetID, 8, "Validating export", filename)
	if _, valErr := ValidateExport(zipPath, "custom_local_tiles", primaryDatasetID); valErr != nil {
		_ = os.Remove(zipPath)
		s.ProgressManager().FailExport(primaryDatasetID, valErr)
		return "", "", fmt.Errorf("EXPORT_VALIDATION_FAILED: %w", valErr)
	}

	fi, _ := os.Stat(zipPath)
	var finalSize int64
	if fi != nil {
		finalSize = fi.Size()
	}
	s.ProgressManager().CompleteExport(primaryDatasetID, finalSize)

	return zipPath, filename, nil
}

type tileCacheManifest struct {
	Hash       string   `json:"hash"`
	Format     string   `json:"format"`
	MinZoom    int      `json:"min_zoom"`
	MaxZoom    int      `json:"max_zoom"`
	TileCount  int      `json:"tile_count"`
	TilePaths  []string `json:"tile_paths"`
	GeoJSONRel string   `json:"geojson_rel,omitempty"`
}

func computeRasterContentHash(filePath string, bounds []float64, minZ, maxZ int, format string, quality int) string {
	fi, err := os.Stat(filePath)
	if err != nil {
		return ""
	}
	keyStr := fmt.Sprintf("%s:%d:%d:%.6f,%.6f,%.6f,%.6f:%d:%d:%s:%d",
		filepath.Base(filePath),
		fi.Size(),
		fi.ModTime().UnixNano(),
		bounds[0], bounds[1], bounds[2], bounds[3],
		minZ, maxZ, format, quality,
	)
	h := sha256.Sum256([]byte(keyStr))
	return hex.EncodeToString(h[:12])
}

func (s *ExportService) getTileCacheDir(layerSlug, contentHash string) string {
	base := ""
	if s.storage != nil {
		base = s.storage.ProcessedDir
	}
	if base == "" {
		base = filepath.Join("storage", "processed")
	}
	dir := filepath.Join(base, "tile_cache", layerSlug+"_"+contentHash)
	_ = os.MkdirAll(dir, 0755)
	return dir
}

func isTileEmptyOrTransparent(img *image.RGBA) bool {
	pix := img.Pix
	for i := 3; i < len(pix); i += 4 {
		if pix[i] > 0 {
			return false
		}
	}
	return true
}

func (s *ExportService) getOrCreateCachedRasterTiles(ctx context.Context, renderPath string, dsBounds []float64, minZ, maxZ int, format string, quality int, layerTileDir string) (int, int, int) {
	cacheKey := computeRasterContentHash(renderPath, dsBounds, minZ, maxZ, format, quality)
	cacheDir := s.getTileCacheDir(filepath.Base(layerTileDir), cacheKey)

	manifestPath := filepath.Join(cacheDir, "cache_manifest.json")
	if fileExists(manifestPath) {
		raw, mErr := os.ReadFile(manifestPath)
		if mErr == nil {
			var mDoc tileCacheManifest
			if json.Unmarshal(raw, &mDoc) == nil && mDoc.TileCount > 0 {
				valid := true
				for _, p := range mDoc.TilePaths {
					if !fileExists(filepath.Join(cacheDir, filepath.FromSlash(p))) {
						valid = false
						break
					}
				}
				if valid {
					for _, p := range mDoc.TilePaths {
						src := filepath.Join(cacheDir, filepath.FromSlash(p))
						dst := filepath.Join(layerTileDir, filepath.FromSlash(p))
						_ = os.MkdirAll(filepath.Dir(dst), 0755)
						_ = storage.CopyFile(src, dst)
					}
					return 0, 0, mDoc.TileCount
				}
			}
		}
	}

	completed, skipped := s.renderRasterXYZTiles(ctx, renderPath, dsBounds, minZ, maxZ, format, quality, layerTileDir)

	if completed > 0 {
		var cachedPaths []string
		_ = filepath.Walk(layerTileDir, func(p string, info os.FileInfo, wErr error) error {
			if wErr != nil || info.IsDir() {
				return nil
			}
			rel, rErr := filepath.Rel(layerTileDir, p)
			if rErr == nil {
				cleanRel := filepath.ToSlash(rel)
				cachedPaths = append(cachedPaths, cleanRel)
				dst := filepath.Join(cacheDir, filepath.FromSlash(rel))
				_ = os.MkdirAll(filepath.Dir(dst), 0755)
				_ = storage.CopyFile(p, dst)
			}
			return nil
		})
		mDoc := tileCacheManifest{
			Hash:      cacheKey,
			Format:    format,
			MinZoom:   minZ,
			MaxZoom:   maxZ,
			TileCount: completed,
			TilePaths: cachedPaths,
		}
		mData, _ := json.Marshal(mDoc)
		_ = os.WriteFile(manifestPath, mData, 0644)
	}

	return completed, skipped, 0
}

// renderRasterXYZTiles generates 256x256 XYZ PNG or JPG tiles with a controlled worker pool,
// smart bounding box filtering, and transparent/empty tile detection.
func (s *ExportService) renderRasterXYZTiles(ctx context.Context, imagePath string, bounds []float64, minZoom, maxZoom int, format string, quality int, targetDir string) (int, int) {
	if len(bounds) < 4 || !fileExists(imagePath) {
		return 0, 0
	}

	f, err := os.Open(imagePath)
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	srcImg, _, err := image.Decode(f)
	if err != nil {
		return 0, 0
	}

	srcBounds := srcImg.Bounds()
	imgW := srcBounds.Dx()
	imgH := srcBounds.Dy()
	if imgW <= 0 || imgH <= 0 {
		return 0, 0
	}

	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	if west > east {
		west, east = east, west
	}
	if south > north {
		south, north = north, south
	}

	clampMinZ, clampMaxZ := gis.DetermineTileZooms(bounds, imgW, imgH)
	if minZoom > clampMinZ {
		clampMinZ = minZoom
	}
	if maxZoom < clampMaxZ {
		clampMaxZ = maxZoom
	}
	if clampMinZ > clampMaxZ {
		clampMinZ = clampMaxZ
	}

	type tileJob struct {
		x, y, z  int
		tPixelX0 int
		tPixelY0 int
		tPixelX1 int
		tPixelY1 int
		sPixelX0 int
		sPixelY0 int
		sPixelX1 int
		sPixelY1 int
	}

	var jobs []tileJob
	for z := clampMinZ; z <= clampMaxZ; z++ {
		minX, maxY := gis.LatLngToTile(south, west, z)
		maxX, minY := gis.LatLngToTile(north, east, z)

		if minX > maxX {
			minX, maxX = maxX, minX
		}
		if minY > maxY {
			minY, maxY = maxY, minY
		}

		for x := minX; x <= maxX; x++ {
			for y := minY; y <= maxY; y++ {
				tileBbox := gis.TileToLatLngBounds(x, y, z)
				tWest, tSouth, tEast, tNorth := tileBbox[0], tileBbox[1], tileBbox[2], tileBbox[3]

				interWest := math.Max(west, tWest)
				interEast := math.Min(east, tEast)
				interSouth := math.Max(south, tSouth)
				interNorth := math.Min(north, tNorth)

				if interWest >= interEast || interSouth >= interNorth {
					continue
				}

				tilePixelX0 := int(math.Floor((interWest - tWest) / (tEast - tWest) * 256.0))
				tilePixelX1 := int(math.Ceil((interEast - tWest) / (tEast - tWest) * 256.0))
				tilePixelY0 := int(math.Floor((tNorth - interNorth) / (tNorth - tSouth) * 256.0))
				tilePixelY1 := int(math.Ceil((tNorth - interSouth) / (tNorth - tSouth) * 256.0))

				tilePixelX0 = clampInt(tilePixelX0, 0, 255)
				tilePixelX1 = clampInt(tilePixelX1, 1, 256)
				tilePixelY0 = clampInt(tilePixelY0, 0, 255)
				tilePixelY1 = clampInt(tilePixelY1, 1, 256)

				srcPixelX0 := int(math.Floor((interWest - west) / (east - west) * float64(imgW)))
				srcPixelX1 := int(math.Ceil((interEast - west) / (east - west) * float64(imgW)))
				srcPixelY0 := int(math.Floor((north - interNorth) / (north - south) * float64(imgH)))
				srcPixelY1 := int(math.Ceil((north - interSouth) / (north - south) * float64(imgH)))

				srcPixelX0 = clampInt(srcPixelX0, 0, imgW-1)
				srcPixelX1 = clampInt(srcPixelX1, 1, imgW)
				srcPixelY0 = clampInt(srcPixelY0, 0, imgH-1)
				srcPixelY1 = clampInt(srcPixelY1, 1, imgH)

				if srcPixelX1 <= srcPixelX0 || srcPixelY1 <= srcPixelY0 || tilePixelX1 <= tilePixelX0 || tilePixelY1 <= tilePixelY0 {
					continue
				}

				jobs = append(jobs, tileJob{
					x: x, y: y, z: z,
					tPixelX0: tilePixelX0, tPixelY0: tilePixelY0,
					tPixelX1: tilePixelX1, tPixelY1: tilePixelY1,
					sPixelX0: srcPixelX0, sPixelY0: srcPixelY0,
					sPixelX1: srcPixelX1, sPixelY1: srcPixelY1,
				})
			}
		}
	}

	if len(jobs) == 0 {
		return 0, 0
	}

	numWorkers := runtime.NumCPU()
	if numWorkers > 8 {
		numWorkers = 8
	}
	if numWorkers < 2 {
		numWorkers = 2
	}
	if numWorkers > len(jobs) {
		numWorkers = len(jobs)
	}

	jobChan := make(chan tileJob, len(jobs))
	for _, j := range jobs {
		jobChan <- j
	}
	close(jobChan)

	var completedCount int64
	var emptySkippedCount int64
	var wg sync.WaitGroup

	if quality <= 0 || quality > 100 {
		quality = 85
	}

	for w := 0; w < numWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tileImg := image.NewRGBA(image.Rect(0, 0, 256, 256))

			for j := range jobChan {
				if ctx != nil && ctx.Err() != nil {
					return
				}

				for i := range tileImg.Pix {
					tileImg.Pix[i] = 0
				}

				rescaleSubImageFast(tileImg, j.tPixelX0, j.tPixelY0, j.tPixelX1, j.tPixelY1,
					srcImg, j.sPixelX0, j.sPixelY0, j.sPixelX1, j.sPixelY1)

				if isTileEmptyOrTransparent(tileImg) {
					atomic.AddInt64(&emptySkippedCount, 1)
					continue
				}

				tileOutDir := filepath.Join(targetDir, fmt.Sprintf("%d", j.z), fmt.Sprintf("%d", j.x))
				_ = os.MkdirAll(tileOutDir, 0755)
				tileOutPath := filepath.Join(tileOutDir, fmt.Sprintf("%d.%s", j.y, format))

				outFile, oErr := os.Create(tileOutPath)
				if oErr == nil {
					if format == "jpg" {
						_ = jpeg.Encode(outFile, tileImg, &jpeg.Options{Quality: quality})
					} else {
						_ = png.Encode(outFile, tileImg)
					}
					_ = outFile.Close()
					atomic.AddInt64(&completedCount, 1)
				}
			}
		}()
	}

	wg.Wait()
	return int(completedCount), int(emptySkippedCount)
}

type pythonVectorTileResult struct {
	Success      bool   `json:"success"`
	LayerName    string `json:"layer_name"`
	FeatureCount int    `json:"feature_count"`
	TileCount    int    `json:"tile_count"`
	GeometryType string `json:"geometry_type,omitempty"`
	GeoJSONFile  string `json:"geojson_file,omitempty"`
	MinZoom      int    `json:"min_zoom"`
	MaxZoom      int    `json:"max_zoom"`
	OutDir       string `json:"out_dir"`
	Error        string `json:"error,omitempty"`
}

func clampInt(val, min, max int) int {
	if val < min {
		return min
	}
	if val > max {
		return max
	}
	return val
}

func rescaleSubImageFast(dst *image.RGBA, dx0, dy0, dx1, dy1 int, src image.Image, sx0, sy0, sx1, sy1 int) {
	dw := dx1 - dx0
	dh := dy1 - dy0
	sw := sx1 - sx0
	sh := sy1 - sy0
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return
	}

	for y := 0; y < dh; y++ {
		srcY := sy0 + (y*sh)/dh
		for x := 0; x < dw; x++ {
			srcX := sx0 + (x*sw)/dw
			dst.Set(dx0+x, dy0+y, src.At(srcX, srcY))
		}
	}
}

func buildGeoreferencingMetadataDoc(rasters []*models.Dataset, cps []*models.ControlPoint) map[string]interface{} {
	type georefEntry struct {
		DatasetID string    `json:"dataset_id"`
		Filename  string    `json:"filename"`
		CRS       string    `json:"crs"`
		Bounds    []float64 `json:"bounds"`
		Transform []float64 `json:"transform,omitempty"`
		RMSE      float64   `json:"rmse,omitempty"`
		Points    int       `json:"control_points_count"`
	}

	var entries []georefEntry
	for _, ds := range rasters {
		if ds == nil {
			continue
		}
		tCount := 0
		for _, cp := range cps {
			if cp != nil && cp.DatasetID == ds.ID {
				tCount++
			}
		}
		entries = append(entries, georefEntry{
			DatasetID: ds.ID,
			Filename:  ds.Filename,
			CRS:       "EPSG:4326",
			Bounds:    extractDatasetBounds(ds),
			Points:    tCount,
		})
	}

	return map[string]interface{}{
		"georeferenced_layers": entries,
		"crs_reference":        "WGS 84 / Pseudo-Mercator",
		"units":                "degrees_wgs84",
	}
}

type vectorGeoJSONItem struct {
	Name string
	JSON string
}

func generateTileKML(z, x, y int) string {
	bbox := gis.TileToLatLngBounds(x, y, z) // [west, south, east, north]
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2" xmlns:gx="http://www.google.com/kml/ext/2.2">
<Document>
<Style>
<ListStyle id="hideChildren">
<listItemType>checkHideChildren</listItemType>
</ListStyle>
</Style>
<GroundOverlay>
<drawOrder>%d</drawOrder>
<Icon>
<href>%d</href>
</Icon>
<LatLonBox>
<west>%.8f</west>
<north>%.8f</north>
<east>%.8f</east>
<south>%.8f</south>
</LatLonBox>
</GroundOverlay>
</Document>
</kml>`, z, y, bbox[0], bbox[3], bbox[2], bbox[1])
}

func generateDocKML(name string, bounds []float64, minZoom int) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	centerLon := (west + east) / 2.0
	centerLat := (south + north) / 2.0
	minX, minY := gis.LatLngToTile(north, west, minZoom)
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2" xmlns:gx="http://www.google.com/kml/ext/2.2">
<Document>
<Style>
<ListStyle id="hideChildren">
<listItemType>checkHideChildren</listItemType>
</ListStyle>
</Style>
<name>%s</name>
<NetworkLink>
<name>%d/%d/%d</name>
<Region>
<Lod>
<minLodPixels>-1</minLodPixels>
<maxLodPixels>-1</maxLodPixels>
</Lod>
<LatLonAltBox>
<west>%.8f</west>
<north>%.8f</north>
<east>%.8f</east>
<south>%.8f</south>
</LatLonAltBox>
</Region>
<Link>
<href>%d/%d/%d.kml</href>
<viewRefreshMode>onRegion</viewRefreshMode>
</Link>
</NetworkLink>
<LookAt>
<longitude>%.8f</longitude>
<latitude>%.8f</latitude>
<altitude>0</altitude>
<range>50000</range>
<tilt>0</tilt>
<heading>0</heading>
</LookAt>
</Document>
</kml>`, name, minZoom, minX, minY, west, north, east, south, minZoom, minX, minY, centerLon, centerLat)
}

func generateIndexHTML(name string, bounds []float64, minZoom, maxZoom int) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	return fmt.Sprintf(`<!DOCTYPE html>
<html>
  <head>
    <title>%s</title>
    <meta charset="utf-8"/>
    <link rel="stylesheet" href="https://cdn.maptiler.com/tileviewer/v1/index.css" type="text/css"/>
    <script src="https://cdn.maptiler.com/tileviewer/v1/index.js"></script>
  </head>
  <body>
    <script type="text/javascript">
      // var GOOGLEMAPS_KEY = 'YOUR-API-KEY';
      var data = {
        "name": %q,
        "version": "1.0.0",
        "description": "",
        "type": "overlay",
        "format": "hybrid",
        "minzoom": "%d",
        "maxzoom": "%d",
        "bounds": "%.8f,%.8f,%.8f,%.8f",
        "scale": "1.000000",
        "profile": "mercator"
      };
      tileserver(data);
    </script>
  </body>
</html>`, name, name, minZoom, maxZoom, west, south, east, north)
}

func generateLeafletHTML(name string, bounds []float64, minZoom, maxZoom int, vectorItems []vectorGeoJSONItem) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	var vectorJS strings.Builder
	for i, item := range vectorItems {
		cleanJSON := strings.TrimSpace(item.JSON)
		if cleanJSON == "" {
			continue
		}
		varName := fmt.Sprintf("vecData_%d", i)
		vectorJS.WriteString(fmt.Sprintf("    var %s = %s;\n", varName, cleanJSON))
		vectorJS.WriteString(fmt.Sprintf("    renderGeoJSON(%q, %s, vectorColors[colorIdx++ %%%% vectorColors.length]);\n\n", item.Name, varName))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html>
  <head>
    <title>%s</title>
    <meta http-equiv="imagetoolbar" content="no">
    <meta name="viewport" content="width=device-width, initial-scale=1.0, maximum-scale=1.0, user-scalable=no">
    <meta name="apple-mobile-web-app-capable" content="yes">
    <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/leaflet/1.7.1/leaflet.css">
    <link rel="stylesheet" href="https://cdn.rawgit.com/ardhi/Leaflet.MousePosition/master/src/L.Control.MousePosition.css">
    <script src="https://cdnjs.cloudflare.com/ajax/libs/leaflet/1.7.1/leaflet.js" type="text/javascript"></script>
    <script src="https://cdn.rawgit.com/ardhi/Leaflet.MousePosition/master/src/L.Control.MousePosition.js" type="text/javascript"></script>
    <style>
      body { margin:0; padding:0; width:100%%%%; height:100%%%%; background: #ffffff; font-family: sans-serif; }
      #map { position:absolute; top:0; bottom:0; width:100%%%%; z-index: 1; }
      #slider{ position: absolute; top: 10px; right: 10px; z-index: 1000; }
    </style>
  </head>
<body>
  <div id="map"></div>
  <input id="slider" type="range" min="0" max="1" step="0.1" value="1" oninput="if(layer) layer.setOpacity(this.value)">
  <script type="text/javascript">
    var mapExtent = [%.8f, %.8f, %.8f, %.8f];
    var crs = L.CRS.EPSG3857;
    var mapMinZoom = %d;
    var mapMaxZoom = %d;
    var bounds = new L.LatLngBounds(
      new L.LatLng(mapExtent[1], mapExtent[0]),
      new L.LatLng(mapExtent[3], mapExtent[2]));
    var map = L.map('map').fitBounds(bounds);
    var osm = L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
      maxZoom: 19,
      attribution: '&copy; <a href="https://openstreetmap.org">OpenStreetMap</a> contributors'
    }).addTo(map);

    var layer;
    var options = {
      minZoom: mapMinZoom,
      maxZoom: mapMaxZoom,
      opacity: 1.0,
      attribution: '<a href="https://www.maptiler.com/engine/">Rendered with MapTiler Engine</a>',
      tms: false,
    };
    layer = L.tileLayer('{z}/{x}/{y}', options).addTo(map);

    var overlays = { "Raster Tiles": layer };
    var vectorColors = ["#2563eb", "#dc2626", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#4f46e5"];
    var colorIdx = 0;

    function renderGeoJSON(name, data, color) {
      if (!data || !data.features || data.features.length === 0) return;
      var lyr = L.geoJSON(data, {
        style: function(feat) {
          return { color: color, weight: 2.5, opacity: 0.9, fillOpacity: 0.35 };
        },
        pointToLayer: function(feat, latlng) {
          return L.circleMarker(latlng, {
            radius: 6,
            fillColor: color,
            color: "#ffffff",
            weight: 2,
            opacity: 1,
            fillOpacity: 0.85
          });
        },
        onEachFeature: function(feat, l) {
          if (feat.properties) {
            var html = '<div style="font-size:12px;max-height:180px;overflow-y:auto;">';
            html += '<b>' + (feat.properties.name || name) + '</b><br/>';
            for (var k in feat.properties) {
              if (k !== 'name') html += '<b>' + k + ':</b> ' + feat.properties[k] + '<br/>';
            }
            html += '</div>';
            l.bindPopup(html);
          }
        }
      }).addTo(map);
      overlays[name] = lyr;
    }

%s
    L.control.layers(null, overlays, { collapsed: false, position: 'topright' }).addTo(map);
  </script>
</body>
</html>`, name, west, south, east, north, minZoom, maxZoom, vectorJS.String())
}

func generateOpenLayersHTML(name string, bounds []float64, minZoom, maxZoom int, vectorItems []vectorGeoJSONItem) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	centerLon := (west + east) / 2.0
	centerLat := (south + north) / 2.0
	initZoom := (minZoom + maxZoom) / 2

	var vectorJS strings.Builder
	for i, item := range vectorItems {
		cleanJSON := strings.TrimSpace(item.JSON)
		if cleanJSON == "" {
			continue
		}
		varName := fmt.Sprintf("vecData_%d", i)
		vectorJS.WriteString(fmt.Sprintf("var %s = %s;\n", varName, cleanJSON))
		vectorJS.WriteString(fmt.Sprintf(`layers.push(new ol.layer.Vector({
  source: new ol.source.Vector({
    features: new ol.format.GeoJSON().readFeatures(%s, { featureProjection: 'EPSG:3857' })
  }),
  style: new ol.style.Style({
    stroke: new ol.style.Stroke({ color: '#2563eb', width: 2 }),
    fill: new ol.style.Fill({ color: 'rgba(37, 99, 235, 0.25)' }),
    image: new ol.style.Circle({ radius: 6, fill: new ol.style.Fill({ color: '#2563eb' }), stroke: new ol.style.Stroke({ color: '#ffffff', width: 2 }) })
  })
}));
`, varName))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<title>%s</title>
<meta http-equiv="imagetoolbar" content="no"/>
<meta name="viewport" content="width=device-width, initial-scale=1.0, maximum-scale=1.0, user-scalable=0">
<meta name="apple-mobile-web-app-capable" content="yes">
<style type="text/css">
html, body { margin:0; padding: 0; height: 100%%%%; width: 100%%%%; font-family: sans-serif; }
body { width:100%%%%; height:100%%%%; background: #ffffff; }
#map { position: absolute; height: 100%%%%; width: 100%%%%; }
#slider { position: absolute; top: 10px; right: 10px; z-index: 1000; }
</style>
<link rel="stylesheet" href="https://cdn.maptiler.com/ol/v6.12.0/ol.css" type="text/css">
<script src="https://cdnjs.cloudflare.com/polyfill/v2/polyfill.min.js?features=requestAnimationFrame,Element.prototype.classList,URL,fetch,Function.prototype.bind,es5&flags=always,gated&unknown=polyfill" type="text/javascript"></script>
<script src="https://cdn.maptiler.com/ol/v6.12.0/ol.js" type="text/javascript"></script>
</head>
<body>
<div id="map"></div>
<input id="slider" type="range" min="0" max="1" step="0.1" value="1" oninput="layer.setOpacity(parseFloat(this.value))">
<script type="text/javascript">
var mapExtent = ol.proj.transformExtent([%.8f, %.8f, %.8f, %.8f], 'EPSG:4326', 'EPSG:3857');
var mapMinZoom = %d;
var mapMaxZoom = %d;
var layer = new ol.layer.Tile({
  extent: mapExtent,
  source: new ol.source.XYZ({
    attributions: '<a href="https://www.maptiler.com/engine/">Rendered with MapTiler Engine</a>',
    url: "{z}/{x}/{y}",
    tilePixelRatio: 1.00000000,
    minZoom: mapMinZoom,
    maxZoom: mapMaxZoom,
  })
});
var mapLayer = new ol.layer.Tile({
  source: new ol.source.OSM(),
});

var layers = [mapLayer, layer];

%s
var map = new ol.Map({
  target: 'map',
  layers: layers,
  view: new ol.View({
    center: ol.proj.fromLonLat([%.8f, %.8f]),
    zoom: %d
  })
});
</script>
</body>
</html>`, name, west, south, east, north, minZoom, maxZoom, vectorJS.String(), centerLon, centerLat, initZoom)
}

func generateGoogleMapsHTML(name string, bounds []float64, minZoom, maxZoom int) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	centerLon := (west + east) / 2.0
	centerLat := (south + north) / 2.0
	initZoom := (minZoom + maxZoom) / 2

	return fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
<title>%s</title>
<meta name="viewport" content="initial-scale=1.0, user-scalable=no" />
<style type="text/css">
html, body { overflow: hidden; padding: 0; margin: 0; width: 100%%%%; height: 100%%%%; font-family: sans-serif; }
#map { position: absolute; top: 0; left: 0; right: 0; bottom: 0; }
</style>
<script type="text/javascript" src="https://maps.google.com/maps/api/js?sensor=false"></script>
<script type="text/javascript">
var map;
var mapBounds = new google.maps.LatLngBounds(
    new google.maps.LatLng(%.8f, %.8f),
    new google.maps.LatLng(%.8f, %.8f));
var mapMinZoom = %d;
var mapMaxZoom = %d;
var maptiler = new google.maps.ImageMapType({
    getTileUrl: function(coord, zoom) { 
        var proj = map.getProjection();
        var z2 = Math.pow(2, zoom);
        var tileXSize = 256 / z2;
        var tileYSize = 256 / z2;
        var tileBounds = new google.maps.LatLngBounds(
            proj.fromPointToLatLng(new google.maps.Point(coord.x * tileXSize, (coord.y + 1) * tileYSize)),
            proj.fromPointToLatLng(new google.maps.Point((coord.x + 1) * tileXSize, coord.y * tileYSize))
        );
        var x = coord.x >= 0 ? coord.x : z2 + coord.x;
        var y = coord.y;
        if (mapBounds.intersects(tileBounds) && (mapMinZoom <= zoom) && (zoom <= mapMaxZoom))
            return zoom + "/" + x + "/" + y;
        else
            return "https://www.maptiler.com/img/none.png";
    },
    tileSize: new google.maps.Size(256, 256),
    isPng: false,
    name: "Rendered with MapTiler Engine",
    alt: "Rendered with MapTiler Engine",
    opacity: 1.0
});
function init() {
    var opts = {
        tilt: 0,
        streetViewControl: false,
        center: new google.maps.LatLng(%.8f, %.8f),
        zoom: %d
    };
    map = new google.maps.Map(document.getElementById("map"), opts);
    map.setMapTypeId('satellite');
    map.overlayMapTypes.insertAt(0, maptiler);
}
</script>
</head>
<body onload="init()">
<div id="map"></div>
</body>
</html>`, name, south, west, north, east, minZoom, maxZoom, centerLat, centerLon, initZoom)
}
