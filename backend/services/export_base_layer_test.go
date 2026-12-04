package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

func encodeSolidTilePNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode solid png: %v", err)
	}
	return buf.Bytes()
}

func encodeHalfTransparentTilePNG(t *testing.T, left, right color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			if x < 128 {
				img.SetNRGBA(x, y, left)
			} else {
				img.SetNRGBA(x, y, right)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode half png: %v", err)
	}
	return buf.Bytes()
}

func TestGenerateCustomBaseLayerExport_CompositeAndOfflineValidation(t *testing.T) {
	mapplsBlue := encodeSolidTilePNG(t, color.NRGBA{R: 20, G: 80, B: 200, A: 255})
	wmsOverlay := encodeHalfTransparentTilePNG(
		t,
		color.NRGBA{R: 220, G: 30, B: 30, A: 255}, // Opaque red left half
		color.NRGBA{R: 0, G: 0, B: 0, A: 0},       // Transparent right half
	)

	mockMappls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(mapplsBlue)
	}))
	defer mockMappls.Close()

	mockWMS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("srs") != "EPSG:3857" || r.URL.Query().Get("bbox") == "" {
			http.Error(w, "missing srs or bbox", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(wmsOverlay)
	}))
	defer mockWMS.Close()

	tmpCacheDir, _ := os.MkdirTemp("", "veracity_test_bl_cache_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	origBaseURL := mapplsStillBaseURL
	mapplsStillBaseURL = mockMappls.URL
	defer func() { mapplsStillBaseURL = origBaseURL }()

	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "secret_oauth_token_must_not_leak"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	t.Setenv("MAPPLS_CLIENT_ID", "secret_client_id_must_not_leak")
	t.Setenv("MAPPLS_CLIENT_SECRET", "secret_client_secret_must_not_leak")
	t.Setenv("VITE_UJJAIN_LAYER_URL", mockWMS.URL+"/map/getMap")
	t.Setenv("VITE_UJJAIN_LAYER_ID", "ujjain_cctv")

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	minZ, maxZ := 12, 13
	res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_1", BaseLayerExportRequest{
		ExportID:    "test_composite_export",
		BaseLayerID: models.BaseLayerIDMapplsUjjainCCTV,
		MinZoom:     &minZ,
		MaxZoom:     &maxZ,
		Bounds:      []float64{75.77, 23.16, 75.80, 23.19},
	})
	if err != nil {
		t.Fatalf("GenerateCustomBaseLayerExport failed: %v", err)
	}
	defer os.Remove(res.ZipPath)

	if res.Filename != "Custom_Base_Layer.zip" || res.TotalTiles == 0 || res.CompletedTiles != res.TotalTiles {
		t.Fatalf("unexpected export result: %+v", res)
	}

	zr, err := zip.OpenReader(res.ZipPath)
	if err != nil {
		t.Fatalf("open exported zip: %v", err)
	}
	defer zr.Close()

	var tileCount int
	var sampleTile *zip.File
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", f.Name, err)
		}
		raw, _ := io.ReadAll(rc)
		_ = rc.Close()

		// Ensure no secrets or remote URLs leak into metadata/html
		if strings.HasSuffix(f.Name, ".json") || strings.HasSuffix(f.Name, ".html") || strings.HasSuffix(f.Name, ".xml") {
			txt := string(raw)
			for _, forbidden := range []string{
				"secret_oauth_token_must_not_leak",
				"secret_client_id_must_not_leak",
				"secret_client_secret_must_not_leak",
				"apis.mappls.com",
				"mgis-apiv2.mappls.com",
			} {
				if strings.Contains(txt, forbidden) {
					t.Fatalf("exported file %s leaked forbidden string %q", f.Name, forbidden)
				}
			}
		}

		if f.Name == "metadata.json" {
			var meta map[string]interface{}
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatalf("invalid metadata.json: %v", err)
			}
			if meta["base_layer_id"] != models.BaseLayerIDMapplsUjjainCCTV || meta["tile_scheme"] != "xyz" {
				t.Fatalf("unexpected metadata.json: %+v", meta)
			}
		}

		if strings.HasSuffix(f.Name, ".png") {
			tileCount++
			if sampleTile == nil {
				sampleTile = f
			}
		}
	}

	if int64(tileCount) != res.TotalTiles {
		t.Fatalf("expected %d PNG tiles in ZIP, got %d", res.TotalTiles, tileCount)
	}

	// Verify composited pixel values: left half is WMS red, right half reveals Mappls blue
	rc, err := sampleTile.Open()
	if err != nil {
		t.Fatalf("open sample tile: %v", err)
	}
	img, err := png.Decode(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("decode sample tile: %v", err)
	}
	leftR, leftG, leftB, _ := img.At(32, 128).RGBA()
	rightR, rightG, rightB, _ := img.At(200, 128).RGBA()
	if (leftR>>8) < 200 || (leftB>>8) > 50 {
		t.Fatalf("expected left half to show opaque WMS red, got RGB(%d,%d,%d)", leftR>>8, leftG>>8, leftB>>8)
	}
	if (rightB>>8) < 180 || (rightR>>8) > 50 {
		t.Fatalf("expected right half transparent WMS to reveal Mappls blue, got RGB(%d,%d,%d)", rightR>>8, rightG>>8, rightB>>8)
	}
}

func TestGenerateCustomBaseLayerExport_FailureAndCancellation(t *testing.T) {
	failWMS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream failure", http.StatusBadRequest)
	}))
	defer failWMS.Close()

	mockMappls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(encodeSolidTilePNG(t, color.NRGBA{R: 10, G: 20, B: 30, A: 255}))
	}))
	defer mockMappls.Close()

	tmpCacheDir, _ := os.MkdirTemp("", "veracity_test_bl_cache_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	origBaseURL := mapplsStillBaseURL
	mapplsStillBaseURL = mockMappls.URL
	defer func() { mapplsStillBaseURL = origBaseURL }()

	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "tok"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	t.Setenv("VITE_UJJAIN_LAYER_URL", failWMS.URL+"/map/getMap")
	t.Setenv("VITE_UJJAIN_LAYER_ID", "ujjain_cctv")

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	minZ, maxZ := 12, 12
	_, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_1", BaseLayerExportRequest{
		BaseLayerID: models.BaseLayerIDMapplsUjjainCCTV,
		MinZoom:     &minZ,
		MaxZoom:     &maxZ,
		Bounds:      []float64{75.77, 23.16, 75.80, 23.19},
	})
	if err == nil || !strings.Contains(err.Error(), "z=12") {
		t.Fatalf("expected failed tile coordinate error for z=12, got: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, cErr := svc.GenerateCustomBaseLayerExport(ctx, "user_1", BaseLayerExportRequest{
		BaseLayerID: models.BaseLayerIDMapplsUjjainCCTV,
		MinZoom:     &minZ,
		MaxZoom:     &maxZ,
		Bounds:      []float64{75.77, 23.16, 75.80, 23.19},
	})
	if cErr == nil {
		t.Fatalf("expected cancellation error")
	}
}

func TestSharedTileCacheAndArcGISMapServer(t *testing.T) {
	tmpCacheDir, _ := os.MkdirTemp("", "veracity_test_bl_cache_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	var upstreamHits int
	mockMappls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(encodeSolidTilePNG(t, color.NRGBA{R: 30, G: 120, B: 220, A: 255}))
	}))
	defer mockMappls.Close()

	mockWMS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(encodeHalfTransparentTilePNG(t, color.NRGBA{R: 255, G: 0, B: 0, A: 255}, color.NRGBA{}))
	}))
	defer mockWMS.Close()

	origBaseURL := mapplsStillBaseURL
	mapplsStillBaseURL = mockMappls.URL
	defer func() { mapplsStillBaseURL = origBaseURL }()

	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "tok"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	t.Setenv("VITE_UJJAIN_LAYER_URL", mockWMS.URL+"/map/getMap")
	t.Setenv("VITE_UJJAIN_LAYER_ID", "ujjain_cctv")

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)

	// 1. ArcGIS MapServer metadata
	meta, err := svc.BuildArcGISMapServerMetadata(context.Background(), "user_1", models.BaseLayerIDMapplsUjjainCCTV, "http://localhost:8000")
	if err != nil {
		t.Fatalf("BuildArcGISMapServerMetadata failed: %v", err)
	}
	if meta["tileUrlTemplate"] != "http://localhost:8000/arcgis/rest/services/mappls_ujjain_cctv/MapServer/tile/{0}/{2}/{1}" {
		t.Fatalf("unexpected tileUrlTemplate: %v", meta["tileUrlTemplate"])
	}
	tileInfo := meta["tileInfo"].(map[string]interface{})
	lods := tileInfo["lods"].([]map[string]interface{})
	if len(lods) != 22 {
		t.Fatalf("expected 22 LODs (0..21), got %d", len(lods))
	}

	// 2. First RenderBaseLayerTile hits upstream (cache MISS), second hits shared disk cache (HIT)
	x, y := lonLatToTileXYZ(75.7885, 23.1765, 12)
	b1, hit1, err := svc.RenderBaseLayerTile(context.Background(), "user_1", models.BaseLayerIDMapplsUjjainCCTV, 12, x, y)
	if err != nil || hit1 || !isValidPNGSignature(b1) {
		t.Fatalf("expected cache MISS valid PNG on first render, hit=%v err=%v", hit1, err)
	}
	b2, hit2, err := svc.RenderBaseLayerTile(context.Background(), "user_1", models.BaseLayerIDMapplsUjjainCCTV, 12, x, y)
	if err != nil || !hit2 || !bytes.Equal(b1, b2) {
		t.Fatalf("expected cache HIT with identical bytes on second render, hit=%v err=%v", hit2, err)
	}
	if upstreamHits != 1 {
		t.Fatalf("expected exactly 1 upstream fetch after cache HIT, got %d", upstreamHits)
	}

	// 3. Subsequent ZIP export for that same tile reuses shared cache (0 new upstream hits)
	z12 := 12
	zipRes, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_1", BaseLayerExportRequest{
		BaseLayerID: models.BaseLayerIDMapplsUjjainCCTV,
		MinZoom:     &z12,
		MaxZoom:     &z12,
		Bounds:      []float64{75.788, 23.176, 75.789, 23.177},
	})
	if err != nil {
		t.Fatalf("zip export with cached tile failed: %v", err)
	}
	defer os.Remove(zipRes.ZipPath)
	if zipRes.CachedHits < 1 || upstreamHits != 1 {
		t.Fatalf("expected ZIP export to reuse shared cache (cachedHits=%d, upstreamHits=%d)", zipRes.CachedHits, upstreamHits)
	}
}

func TestUSCLKumbhMelaWMTS_ExportAndCache(t *testing.T) {
	tmpCacheDir, _ := os.MkdirTemp("", "veracity_test_wmts_cache_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	var requestedPaths []string
	mockWMTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPaths = append(requestedPaths, r.URL.Path)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(encodeSolidTilePNG(t, color.NRGBA{R: 50, G: 180, B: 90, A: 255}))
	}))
	defer mockWMTS.Close()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	bl, err := svc.GetBaseLayer(context.Background(), "user_1", models.BaseLayerIDUSCLKumbhMela)
	if err != nil {
		t.Fatalf("GetBaseLayer(uscl_kumbh_mela) failed: %v", err)
	}
	if bl.Name != "USCL Kumbh Mela Basemap" || bl.Provider != "SGI GIS" || bl.SourceType != models.BaseLayerTypeWMTS || bl.TileSize != 256 || bl.TileScheme != "xyz" {
		t.Fatalf("unexpected uscl_kumbh_mela metadata: %+v", bl)
	}

	// Verify zero-padded z=05 formatting for tiles_webmercator
	blCustom := *bl
	blCustom.TileURL = mockWMTS.URL + "/igistile/uscl_kumbh_mela_basemap_ws/wmts/Basemap/tiles_webmercator/{z}/{x}/{y}.png"
	pngBytes, hit, err := svc.renderBaseLayerTileResolved(context.Background(), &blCustom, 5, 22, 13)
	if err != nil || hit || !isValidPNGSignature(pngBytes) {
		t.Fatalf("expected valid PNG on WMTS z=5 render, hit=%v err=%v", hit, err)
	}
	if len(requestedPaths) != 1 || !strings.HasSuffix(requestedPaths[0], "/tiles_webmercator/05/22/13.png") {
		t.Fatalf("expected zero-padded /05/22/13.png WMTS request, got %v", requestedPaths)
	}

	// Verify ZIP export for uscl_kumbh_mela (using mocked TileURL via repo override)
	blCustom.ID = "uscl_kumbh_mela_test"
	blCustom.UserID = "user_1"
	blCustom.Status = models.BaseLayerStatusReady
	_ = svc.repo.CreateBaseLayer(context.Background(), &blCustom)

	z12 := 12
	zipRes, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_1", BaseLayerExportRequest{
		BaseLayerID: blCustom.ID,
		MinZoom:     &z12,
		MaxZoom:     &z12,
		Bounds:      []float64{75.788, 23.176, 75.789, 23.177},
	})
	if err != nil {
		t.Fatalf("WMTS ZIP export failed: %v", err)
	}
	defer os.Remove(zipRes.ZipPath)
	if zipRes.TotalTiles == 0 || zipRes.CompletedTiles != zipRes.TotalTiles {
		t.Fatalf("unexpected WMTS zip stats: %+v", zipRes)
	}
}

func TestAllNineOptimisations_RetryEmptySkipAntimeridianAndResume(t *testing.T) {
	tmpCacheDir, _ := os.MkdirTemp("", "veracity_test_opt9_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	// 1. Antimeridian bounds [179.9, 10, -179.9, 10.2] at z=10 splits cleanly across 180°
	antiTiles, err := CalculateXYZTilesForBounds([]float64{179.9, 10.0, -179.9, 10.2}, 10, 10)
	if err != nil || len(antiTiles) < 2 {
		t.Fatalf("expected antimeridian split tiles, got %d err=%v", len(antiTiles), err)
	}

	// 2. Empty/transparent tile detection preserves dark opaque tiles and skips alpha==0 tiles
	darkOpaque := encodeSolidTilePNG(t, color.NRGBA{R: 2, G: 2, B: 2, A: 255})
	fullyTransparent := encodeSolidTilePNG(t, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	if isEmptyOrTransparentTilePNG(darkOpaque) {
		t.Fatalf("must NOT skip dark opaque map tile")
	}
	if !isEmptyOrTransparentTilePNG(fullyTransparent) {
		t.Fatalf("expected fully transparent PNG to be detected as empty")
	}

	// 3. Retry on transient HTTP 429/503 + skip empty tiles + source cache separation + resume
	var reqCount atomic.Int64
	mockWMTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reqCount.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if strings.Contains(r.URL.Path, "/2910/") {
			_, _ = w.Write(darkOpaque)
		} else {
			_, _ = w.Write(fullyTransparent)
		}
	}))
	defer mockWMTS.Close()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	bl := &models.BaseLayer{
		ID:         "opt9_wmts_layer",
		UserID:     "user_1",
		Name:       "Opt9 WMTS",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    mockWMTS.URL + "/wmts/{z}/{x}/{y}.png",
		Extent:     []float64{75.70, 23.10, 75.85, 23.25},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), bl)

	z12 := 12
	useCache := true
	skipEmpty := true
	res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_1", BaseLayerExportRequest{
		ExportID:       "opt9_job_1",
		BaseLayerID:    bl.ID,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         []float64{75.75, 23.15, 75.82, 23.22},
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
	})
	if err != nil {
		t.Fatalf("GenerateCustomBaseLayerExport failed: %v", err)
	}
	defer os.Remove(res.ZipPath)

	if res.Workers != 8 || res.RetryCount < 1 || res.SkippedTiles == 0 {
		t.Fatalf("expected workers=8, retry>=1, skipped>0, got %+v", res)
	}

	// 4. Subsequent export (or resume) reuses cached tiles with 0 new network requests
	beforeHits := reqCount.Load()
	res2, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_1", BaseLayerExportRequest{
		ExportID:       "opt9_job_2",
		BaseLayerID:    bl.ID,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         []float64{75.75, 23.15, 75.82, 23.22},
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
		Resume:         true,
	})
	if err != nil {
		t.Fatalf("second/resumed export failed: %v", err)
	}
	defer os.Remove(res2.ZipPath)
	if reqCount.Load() != beforeHits || res2.CachedHits != res2.TotalTiles {
		t.Fatalf("expected 0 new network requests on cached resume, before=%d after=%d cached=%d total=%d", beforeHits, reqCount.Load(), res2.CachedHits, res2.TotalTiles)
	}
}

func TestLargeAndSlowBaseLayerExport_NoDeadlockAndProgress(t *testing.T) {
	tmpCacheDir, err := os.MkdirTemp("", "veracity_slow_bl_*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	solidPNG := encodeSolidTilePNG(t, color.NRGBA{R: 40, G: 120, B: 200, A: 255})
	var reqCount atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reqCount.Add(1)
		time.Sleep(15 * time.Millisecond)
		if n%10 == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(solidPNG)
	}))
	defer srv.Close()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	bl := &models.BaseLayer{
		ID:         "slow_wmts_layer",
		UserID:     "user_slow",
		Name:       "Slow Upstream Layer",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    srv.URL + "/{z}/{x}/{y}.png",
		Extent:     []float64{75.6, 23.0, 75.95, 23.35},
		Status:     models.BaseLayerStatusReady,
	}
	if err := svc.repo.CreateBaseLayer(context.Background(), bl); err != nil {
		t.Fatalf("CreateBaseLayer failed: %v", err)
	}

	z11, z13 := 11, 13
	useCache, skipEmpty := true, true
	res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "user_slow", BaseLayerExportRequest{
		ExportID:       "slow_job_1",
		BaseLayerID:    bl.ID,
		MinZoom:        &z11,
		MaxZoom:        &z13,
		Bounds:         []float64{75.6, 23.0, 75.95, 23.35},
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
	})
	if err != nil {
		t.Fatalf("GenerateCustomBaseLayerExport failed: %v", err)
	}
	defer os.Remove(res.ZipPath)

	if res.TotalTiles < 100 {
		t.Fatalf("expected >= 100 tiles for slow-provider test, got %d", res.TotalTiles)
	}
	if res.CompletedTiles != res.TotalTiles {
		t.Fatalf("expected CompletedTiles (%d) == TotalTiles (%d)", res.CompletedTiles, res.TotalTiles)
	}
	if res.RetryCount < 1 {
		t.Fatalf("expected RetryCount >= 1 from transient 503s, got %d", res.RetryCount)
	}

	prog, ok := GetBaseLayerExportProgress("slow_job_1")
	if !ok {
		t.Fatalf("expected progress entry for slow_job_1")
	}
	if prog.Percent != 100 || prog.RemainingTiles != 0 || prog.CompletedTiles != res.TotalTiles {
		t.Fatalf("unexpected final progress: %+v", prog)
	}
	if prog.ZipEntriesWritten+res.SkippedTiles != res.TotalTiles {
		t.Fatalf("expected ZipEntriesWritten (%d) + SkippedTiles (%d) == TotalTiles (%d)", prog.ZipEntriesWritten, res.SkippedTiles, res.TotalTiles)
	}

	zr, err := zip.OpenReader(res.ZipPath)
	if err != nil {
		t.Fatalf("zip.OpenReader failed: %v", err)
	}
	defer zr.Close()
	seen := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		if seen[f.Name] {
			t.Fatalf("duplicate zip entry detected: %s", f.Name)
		}
		seen[f.Name] = true
	}
}

func BenchmarkBaseLayerExport_2WorkersVs8WorkersVsCached(b *testing.B) {
	tmpCacheDir, _ := os.MkdirTemp("", "veracity_bench_bl_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 40, G: 100, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	tileBytes := buf.Bytes()

	mockWMTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(15 * time.Millisecond) // simulate realistic 15ms upstream latency per tile
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(tileBytes)
	}))
	defer mockWMTS.Close()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	bl := &models.BaseLayer{
		ID:         "bench_wmts",
		UserID:     "u1",
		Name:       "Bench WMTS",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    mockWMTS.URL + "/wmts/{z}/{x}/{y}.png",
		Extent:     []float64{75.60, 23.00, 75.95, 23.35},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), bl)

	minZ, maxZ := 13, 14
	noCache := false
	withCache := true

	for _, tc := range []struct {
		name     string
		workers  int
		useCache bool
	}{
		{name: "2_workers_cold", workers: 2, useCache: noCache},
		{name: "8_workers_cold", workers: 8, useCache: noCache},
		{name: "8_workers_cached", workers: 8, useCache: withCache},
	} {
		b.Run(tc.name, func(b *testing.B) {
			if tc.useCache {
				// warm cache once
				res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u1", BaseLayerExportRequest{
					BaseLayerID: bl.ID,
					MinZoom:     &minZ,
					MaxZoom:     &maxZ,
					Workers:     tc.workers,
					UseCache:    &tc.useCache,
				})
				if err != nil {
					b.Fatalf("warmup failed: %v", err)
				}
				_ = os.Remove(res.ZipPath)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u1", BaseLayerExportRequest{
					BaseLayerID: bl.ID,
					MinZoom:     &minZ,
					MaxZoom:     &maxZ,
					Workers:     tc.workers,
					UseCache:    &tc.useCache,
				})
				if err != nil {
					b.Fatalf("export failed: %v", err)
				}
				_ = os.Remove(res.ZipPath)
			}
		})
	}
}

func TestAdaptiveProviderLimiter_AIMD(t *testing.T) {
	lim := newAdaptiveProviderLimiter("test_provider", 6, 2, 12)

	// Permanent errors (403/404/proxy/TLS) must NOT slash concurrency cap
	if err := lim.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	lim.Release(2*time.Millisecond, http.StatusForbidden, nil, true)
	if snap := lim.Snapshot(); snap.Limit != 6 {
		t.Fatalf("expected permanent 403 error NOT to reduce limit=6, got %d", snap.Limit)
	}

	// Genuine throttling (429) must reduce concurrency cap
	if err := lim.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire failed: %v", err)
	}
	lim.Release(20*time.Millisecond, http.StatusTooManyRequests, nil, false)
	snap := lim.Snapshot()
	if snap.Limit >= 6 || snap.Limit < 2 {
		t.Fatalf("expected multiplicative decrease on 429, got limit=%d", snap.Limit)
	}
	if snap.RateLimits != 1 {
		t.Fatalf("expected RateLimits=1, got %d", snap.RateLimits)
	}

	// Fast healthy successes after cooldown should ramp up
	lim.mu.Lock()
	lim.cooldownUntil = time.Now().Add(-time.Second)
	lim.mu.Unlock()
	before := lim.Snapshot().Limit
	for i := 0; i < 6; i++ {
		if err := lim.Acquire(context.Background()); err != nil {
			t.Fatalf("Acquire failed: %v", err)
		}
		lim.Release(15*time.Millisecond, http.StatusOK, nil, false)
	}
	after := lim.Snapshot().Limit
	if after <= before {
		t.Fatalf("expected AIMD ramp up after healthy responses: before=%d after=%d", before, after)
	}

	// Verify context cancellation unblocks Acquire cleanly
	lim.mu.Lock()
	lim.active = lim.limit
	lim.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := lim.Acquire(ctx); err == nil {
		t.Fatalf("expected Acquire to fail on cancelled context")
	}
}

func TestPreFlightSourceValidation_FailsFastAndClassifiesErrors(t *testing.T) {
	if phase, perm := classifyTileFetchError(nil, http.StatusForbidden); phase != "http_403" || !perm {
		t.Fatalf("expected http_403 permanent, got %s %v", phase, perm)
	}
	if phase, perm := classifyTileFetchError(nil, http.StatusTooManyRequests); phase != "http_429" || perm {
		t.Fatalf("expected http_429 recoverable, got %s %v", phase, perm)
	}
	if phase, perm := classifyTileFetchError(errors.New("proxyconnect tcp: Forbidden"), 0); phase != "proxy_forbidden" || !perm {
		t.Fatalf("expected proxy_forbidden permanent, got %s %v", phase, perm)
	}
	if phase, perm := classifyTileFetchError(context.DeadlineExceeded, 0); phase != "timeout" || perm {
		t.Fatalf("expected timeout recoverable, got %s %v", phase, perm)
	}

	tmpCacheDir, err := os.MkdirTemp("", "veracity_preflight_*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	var hits atomic.Int64
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "access denied", http.StatusForbidden)
	}))
	defer badSrv.Close()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	bl := &models.BaseLayer{
		ID:         "uscl_preflight_403",
		UserID:     "u_pre",
		Name:       "Bad WMTS",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    badSrv.URL + "/wmts/{z}/{x}/{y}.png",
		Extent:     []float64{75.6, 23.0, 75.95, 23.35},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), bl)

	z11, z13 := 11, 13
	useCache := false
	_, expErr := svc.GenerateCustomBaseLayerExport(context.Background(), "u_pre", BaseLayerExportRequest{
		ExportID:    "preflight_403_job",
		BaseLayerID: bl.ID,
		MinZoom:     &z11,
		MaxZoom:     &z13,
		Bounds:      bl.Extent,
		Workers:     8,
		UseCache:    &useCache,
	})
	if expErr == nil {
		t.Fatalf("expected pre-flight source validation to fail on HTTP 403")
	}
	if hits.Load() != 1 {
		t.Fatalf("expected fail-fast pre-flight to make exactly 1 HTTP request, got %d", hits.Load())
	}
	prog, ok := GetBaseLayerExportProgress("preflight_403_job")
	if !ok || prog.Status != "failed" || prog.FailureBreakdown["http_403"] != 1 {
		t.Fatalf("expected failed progress with http_403 breakdown, got %+v (ok=%v)", prog, ok)
	}
}

func TestBothBaseLayers_ParallelCompositeAndOriginalWMTSBytes(t *testing.T) {
	tmpCacheDir, err := os.MkdirTemp("", "veracity_both_bl_*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	// 1. Test USCL Kumbh Mela preserves EXACT original PNG bytes (no re-encoding, no Mappls/WMS calls)
	origTile := encodeSolidTilePNG(t, color.NRGBA{R: 12, G: 140, B: 88, A: 255})
	var sgiHits atomic.Int64
	sgiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sgiHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(origTile)
	}))
	defer sgiSrv.Close()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	usclBL := &models.BaseLayer{
		ID:         "uscl_kumbh_mela_both",
		UserID:     "u_both",
		Name:       "USCL Kumbh Mela Basemap",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    sgiSrv.URL + "/wmts/Basemap/tiles_webmercator/{z}/{x}/{y}.png",
		Extent:     []float64{75.75, 23.15, 75.78, 23.18},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), usclBL)

	z12 := 12
	useCache, skipEmpty := true, true
	usclRes, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_both", BaseLayerExportRequest{
		ExportID:       "both_uscl_1",
		BaseLayerID:    usclBL.ID,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         usclBL.Extent,
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
	})
	if err != nil {
		t.Fatalf("USCL export failed: %v", err)
	}
	defer os.Remove(usclRes.ZipPath)

	if usclRes.SourceMode != "wmts" || sgiHits.Load() == 0 {
		t.Fatalf("expected wmts mode and SGI hits > 0, got %+v hits=%d", usclRes, sgiHits.Load())
	}

	zr, err := zip.OpenReader(usclRes.ZipPath)
	if err != nil {
		t.Fatalf("zip.OpenReader failed: %v", err)
	}
	pngVerified := false
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".png") {
			if f.Method != zip.Store {
				zr.Close()
				t.Fatalf("expected zip.Store for PNG entry %s, got method=%d", f.Name, f.Method)
			}
			rc, _ := f.Open()
			gotBytes, _ := io.ReadAll(rc)
			_ = rc.Close()
			if !bytes.Equal(gotBytes, origTile) {
				zr.Close()
				t.Fatalf("USCL PNG bytes were modified/re-encoded for %s (orig=%d got=%d)", f.Name, len(origTile), len(gotBytes))
			}
			pngVerified = true
		}
	}
	_ = zr.Close()
	if !pngVerified {
		t.Fatalf("expected at least one PNG tile in USCL ZIP")
	}

	// 2. Test ujjain_cctv parallel Mappls + WMS fetching & compositing
	mapplsTile := encodeSolidTilePNG(t, color.NRGBA{R: 200, G: 210, B: 220, A: 255})
	wmsTile := encodeSolidTilePNG(t, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
	var mapplsCalls, wmsCalls atomic.Int64

	mockMappls := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "oauth/token") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok_both","expires_in":3600}`))
			return
		}
		if strings.Contains(r.URL.Path, "still_image") {
			mapplsCalls.Add(1)
			time.Sleep(40 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(mapplsTile)
			return
		}
		if strings.Contains(r.URL.Path, "wms") {
			wmsCalls.Add(1)
			time.Sleep(40 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wmsTile)
			return
		}
		http.NotFound(w, r)
	}))
	defer mockMappls.Close()

	origStillURL, origWMSURL := mapplsStillBaseURL, os.Getenv("VITE_UJJAIN_LAYER_URL")
	origID, origSec := os.Getenv("VITE_MAPPLS_CLIENT_ID"), os.Getenv("VITE_MAPPLS_CLIENT_SECRET")
	mapplsStillBaseURL = mockMappls.URL
	_ = os.Setenv("VITE_UJJAIN_LAYER_URL", mockMappls.URL+"/wms")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", "cid")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", "csec")
	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "tok_both"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		mapplsStillBaseURL = origStillURL
		_ = os.Setenv("VITE_UJJAIN_LAYER_URL", origWMSURL)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", origID)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", origSec)
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	compBL := &models.BaseLayer{
		ID:         models.BaseLayerIDMapplsUjjainCCTV,
		UserID:     "u_both",
		Name:       "Mappls India + Ujjain CCTV",
		Provider:   "Mappls",
		SourceType: models.BaseLayerTypeComposite,
		SourceCRS:  "EPSG:3857",
		Extent:     []float64{75.75, 23.15, 75.78, 23.18},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), compBL)

	compRes, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_both", BaseLayerExportRequest{
		ExportID:       "both_comp_1",
		BaseLayerID:    compBL.ID,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         compBL.Extent,
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
	})
	if err != nil {
		t.Fatalf("Composite export failed: %v", err)
	}
	defer os.Remove(compRes.ZipPath)

	if compRes.SourceMode != "composite" || mapplsCalls.Load() == 0 || wmsCalls.Load() == 0 {
		t.Fatalf("expected composite mode with both Mappls & WMS calls, got %+v mappls=%d wms=%d", compRes, mapplsCalls.Load(), wmsCalls.Load())
	}
}

func TestXtraMapCacheExport_BothBaseLayersAndIndexValidation(t *testing.T) {
	ts := DotNetDateTimeToBinary(time.Date(2019, 5, 25, 13, 41, 50, 0, time.Local))
	if ts >= 0 {
		t.Fatalf("expected negative int64 for DateTimeKind.Local DateTime.ToBinary(), got %d", ts)
	}

	tmpCacheDir, err := os.MkdirTemp("", "veracity_xtramap_bl_*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	origTile := encodeSolidTilePNG(t, color.NRGBA{R: 15, G: 130, B: 95, A: 255})
	mapplsTile := encodeSolidTilePNG(t, color.NRGBA{R: 200, G: 205, B: 215, A: 255})
	wmsTile := encodeSolidTilePNG(t, color.NRGBA{R: 240, G: 20, B: 20, A: 140})

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "wmts"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(origTile)
		case strings.Contains(r.URL.Path, "still_image"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(mapplsTile)
		case strings.Contains(r.URL.Path, "wms"):
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wmsTile)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	origStillURL, origWMSURL := mapplsStillBaseURL, os.Getenv("VITE_UJJAIN_LAYER_URL")
	origID, origSec := os.Getenv("VITE_MAPPLS_CLIENT_ID"), os.Getenv("VITE_MAPPLS_CLIENT_SECRET")
	mapplsStillBaseURL = mockSrv.URL
	_ = os.Setenv("VITE_UJJAIN_LAYER_URL", mockSrv.URL+"/wms")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", "cid")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", "csec")
	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "tok_xtramap"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		mapplsStillBaseURL = origStillURL
		_ = os.Setenv("VITE_UJJAIN_LAYER_URL", origWMSURL)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", origID)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", origSec)
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	usclBL := &models.BaseLayer{
		ID:         "uscl_kumbh_mela_xtra",
		UserID:     "u_xtra",
		Name:       "USCL Kumbh Mela Basemap",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    mockSrv.URL + "/wmts/{z}/{x}/{y}.png",
		Extent:     []float64{75.75, 23.15, 75.78, 23.18},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), usclBL)

	z12 := 12
	useCache, skipEmpty := true, true
	usclRes, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_xtra", BaseLayerExportRequest{
		ExportID:       "xtra_uscl_1",
		BaseLayerID:    usclBL.ID,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         usclBL.Extent,
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
		Format:         "xtramapcache",
	})
	if err != nil {
		t.Fatalf("USCL xtramapcache export failed: %v", err)
	}
	defer os.Remove(usclRes.ZipPath)

	usclCount, err := ValidateXtraMapCacheZIP(usclRes.ZipPath, "uscl_kumbh_mela_xtra")
	if err != nil || usclCount == 0 {
		t.Fatalf("ValidateXtraMapCacheZIP failed for USCL: count=%d err=%v", usclCount, err)
	}

	compRes, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_xtra", BaseLayerExportRequest{
		ExportID:       "xtra_comp_1",
		BaseLayerID:    models.BaseLayerIDMapplsUjjainCCTV,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         []float64{75.75, 23.15, 75.78, 23.18},
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
		Format:         "xtramapcache",
	})
	if err != nil {
		t.Fatalf("Composite xtramapcache export failed: %v", err)
	}
	defer os.Remove(compRes.ZipPath)

	if compRes.Filename != "mappls_ujjain_cctv_xtramapcache.zip" {
		t.Fatalf("unexpected filename: %s", compRes.Filename)
	}
	compCount, err := ValidateXtraMapCacheZIP(compRes.ZipPath, "mappls_ujjain_cctv")
	if err != nil || compCount == 0 {
		t.Fatalf("ValidateXtraMapCacheZIP failed for composite: count=%d err=%v", compCount, err)
	}
}

func TestMappls403_FallsBackToOSMRasterPlusUjjainWMSComposite(t *testing.T) {
	tmpCacheDir, err := os.MkdirTemp("", "veracity_osm_fb_*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	osmTile := encodeSolidTilePNG(t, color.NRGBA{R: 180, G: 210, B: 190, A: 255})
	wmsTile := encodeSolidTilePNG(t, color.NRGBA{R: 255, G: 0, B: 0, A: 140})
	var mapplsHits, osmHits, wmsHits atomic.Int64

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "still_image"):
			mapplsHits.Add(1)
			http.Error(w, "forbidden", http.StatusForbidden)
		case strings.Contains(r.URL.Path, "osm"):
			osmHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(osmTile)
		case strings.Contains(r.URL.Path, "wms"):
			wmsHits.Add(1)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wmsTile)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	origStillURL, origOSMURL, origWMSURL := mapplsStillBaseURL, osmFallbackTileURL, os.Getenv("VITE_UJJAIN_LAYER_URL")
	origID, origSec := os.Getenv("VITE_MAPPLS_CLIENT_ID"), os.Getenv("VITE_MAPPLS_CLIENT_SECRET")
	mapplsStillBaseURL = mockSrv.URL
	osmFallbackTileURL = mockSrv.URL + "/osm/{z}/{x}/{y}.png"
	_ = os.Setenv("VITE_UJJAIN_LAYER_URL", mockSrv.URL+"/wms")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", "cid")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", "csec")
	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "tok_osm_fb"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		mapplsStillBaseURL = origStillURL
		osmFallbackTileURL = origOSMURL
		_ = os.Setenv("VITE_UJJAIN_LAYER_URL", origWMSURL)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", origID)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", origSec)
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	z12 := 12
	useCache, skipEmpty := true, true
	res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_osm", BaseLayerExportRequest{
		ExportID:       "osm_fb_1",
		BaseLayerID:    models.BaseLayerIDMapplsUjjainCCTV,
		MinZoom:        &z12,
		MaxZoom:        &z12,
		Bounds:         []float64{75.75, 23.15, 75.82, 23.22},
		Workers:        8,
		UseCache:       &useCache,
		SkipEmptyTiles: &skipEmpty,
		Format:         "xtramapcache",
	})
	if err != nil {
		t.Fatalf("OSM fallback composite export failed: %v", err)
	}
	defer os.Remove(res.ZipPath)

	if mapplsHits.Load() != 1 {
		t.Fatalf("expected exactly 1 Mappls 403 probe before switching to OSM fallback, got %d", mapplsHits.Load())
	}
	if osmHits.Load() == 0 || wmsHits.Load() == 0 {
		t.Fatalf("expected OSM and WMS hits > 0, got osm=%d wms=%d", osmHits.Load(), wmsHits.Load())
	}
	cnt, err := ValidateXtraMapCacheZIP(res.ZipPath, "mappls_ujjain_cctv")
	if err != nil || cnt == 0 {
		t.Fatalf("ValidateXtraMapCacheZIP failed: count=%d err=%v", cnt, err)
	}
}

func BenchmarkBothBaseLayers_Comprehensive(b *testing.B) {
	tmpCacheDir, _ := os.MkdirTemp("", "veracity_bench_both_*")
	origCacheDir := baseLayerCacheDirOverride
	baseLayerCacheDirOverride = tmpCacheDir
	defer func() {
		baseLayerCacheDirOverride = origCacheDir
		_ = storage.SafeRemoveAll(tmpCacheDir)
	}()

	mapplsImg := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	wmsImg := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			mapplsImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 180, A: 255})
			if x%4 == 0 {
				wmsImg.SetNRGBA(x, y, color.NRGBA{R: 220, G: 30, B: 30, A: 140})
			}
		}
	}
	var mapplsBuf, wmsBuf bytes.Buffer
	_ = png.Encode(&mapplsBuf, mapplsImg)
	_ = png.Encode(&wmsBuf, wmsImg)
	mapplsPNG, wmsPNG := mapplsBuf.Bytes(), wmsBuf.Bytes()

	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "oauth/token"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"bench_tok","expires_in":3600}`))
		case strings.Contains(r.URL.Path, "still_image"):
			time.Sleep(8 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(mapplsPNG)
		case strings.Contains(r.URL.Path, "wms"):
			time.Sleep(8 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wmsPNG)
		case strings.Contains(r.URL.Path, "wmts"):
			time.Sleep(8 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(mapplsPNG)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	origStillURL, origWMSURL := mapplsStillBaseURL, os.Getenv("VITE_UJJAIN_LAYER_URL")
	origID, origSec := os.Getenv("VITE_MAPPLS_CLIENT_ID"), os.Getenv("VITE_MAPPLS_CLIENT_SECRET")
	mapplsStillBaseURL = mockSrv.URL
	_ = os.Setenv("VITE_UJJAIN_LAYER_URL", mockSrv.URL+"/wms")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", "bench_id")
	_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", "bench_sec")
	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.accessToken = "bench_tok"
	defaultMapplsAuth.expiresAt = time.Now().Add(time.Hour)
	defaultMapplsAuth.mu.Unlock()
	defer func() {
		mapplsStillBaseURL = origStillURL
		_ = os.Setenv("VITE_UJJAIN_LAYER_URL", origWMSURL)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_ID", origID)
		_ = os.Setenv("VITE_MAPPLS_CLIENT_SECRET", origSec)
		defaultMapplsAuth.mu.Lock()
		defaultMapplsAuth.accessToken = ""
		defaultMapplsAuth.mu.Unlock()
	}()

	svc := NewBaseLayerService(repository.NewMemoryBaseLayerRepository(), nil, nil, nil)
	compBL := &models.BaseLayer{
		ID:         models.BaseLayerIDMapplsUjjainCCTV,
		UserID:     "u_bench",
		Name:       "Mappls + Ujjain CCTV",
		Provider:   "Mappls",
		SourceType: models.BaseLayerTypeComposite,
		SourceCRS:  "EPSG:3857",
		Extent:     []float64{75.65, 23.05, 75.90, 23.30},
		Status:     models.BaseLayerStatusReady,
	}
	usclBL := &models.BaseLayer{
		ID:         "uscl_kumbh_mela_bench",
		UserID:     "u_bench",
		Name:       "USCL Kumbh Mela",
		Provider:   "SGI GIS",
		SourceType: models.BaseLayerTypeWMTS,
		SourceCRS:  "EPSG:3857",
		TileURL:    mockSrv.URL + "/wmts/{z}/{x}/{y}.png",
		Extent:     []float64{75.65, 23.05, 75.90, 23.30},
		Status:     models.BaseLayerStatusReady,
	}
	_ = svc.repo.CreateBaseLayer(context.Background(), compBL)
	_ = svc.repo.CreateBaseLayer(context.Background(), usclBL)

	minZ, maxZ := 11, 13
	cases := []struct {
		name     string
		blID     string
		workers  int
		useCache bool
	}{
		{"ujjain_cctv/empty_cache_2w", compBL.ID, 2, false},
		{"ujjain_cctv/empty_cache_8w", compBL.ID, 8, false},
		{"ujjain_cctv/warm_cache_8w", compBL.ID, 8, true},
		{"uscl_kumbh/empty_cache_2w", usclBL.ID, 2, false},
		{"uscl_kumbh/empty_cache_12w", usclBL.ID, 12, false},
		{"uscl_kumbh/warm_cache_12w", usclBL.ID, 12, true},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			if tc.useCache {
				res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_bench", BaseLayerExportRequest{
					BaseLayerID: tc.blID,
					MinZoom:     &minZ,
					MaxZoom:     &maxZ,
					Workers:     tc.workers,
					UseCache:    &tc.useCache,
				})
				if err != nil {
					b.Fatalf("warmup failed: %v", err)
				}
				_ = os.Remove(res.ZipPath)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				res, err := svc.GenerateCustomBaseLayerExport(context.Background(), "u_bench", BaseLayerExportRequest{
					BaseLayerID: tc.blID,
					MinZoom:     &minZ,
					MaxZoom:     &maxZ,
					Workers:     tc.workers,
					UseCache:    &tc.useCache,
				})
				if err != nil {
					b.Fatalf("export failed: %v", err)
				}
				_ = os.Remove(res.ZipPath)
			}
		})
	}
}
