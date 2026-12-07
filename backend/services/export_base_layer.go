package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"log"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/storage"
)

const (
	baseLayerExportTileSize   = 256
	baseLayerExportOrigin     = 20037508.342789244
	baseLayerExportInitRes    = 156543.03392804097
	baseLayerExportDefWorkers = 8
	baseLayerExportMinWorkers = 2
	baseLayerExportMaxWorkers = 16
	baseLayerExportMaxRetries = 3
)

// BaseLayerExportRequest defines the input for exporting a custom base layer as XYZ PNG tiles.
type BaseLayerExportRequest struct {
	ExportID       string    `json:"export_id,omitempty"`
	BaseLayerID    string    `json:"base_layer_id"`
	MinZoom        *int      `json:"min_zoom,omitempty"`
	MaxZoom        *int      `json:"max_zoom,omitempty"`
	Bounds         []float64 `json:"bounds,omitempty"`
	Workers        int       `json:"workers,omitempty"`
	UseCache       *bool     `json:"use_cache,omitempty"`
	SkipEmptyTiles *bool     `json:"skip_empty_tiles,omitempty"`
	Format         string    `json:"format,omitempty"`
	OutputName     string    `json:"output_name,omitempty"`
	Resume         bool      `json:"resume,omitempty"`
}

// BaseLayerExportProgress tracks live progress and performance metrics for a running export.
type BaseLayerExportProgress struct {
	ExportID              string           `json:"export_id"`
	Status                string           `json:"status"`                // "preparing" | "exporting" | "waiting" | "packaging" | "completed" | "cancelled" | "failed"
	SourceMode            string           `json:"source_mode,omitempty"` // "composite" | "wmts"
	CurrentZoom           int              `json:"current_zoom"`
	CompletedTiles        int64            `json:"completed_tiles"`
	RemainingTiles        int64            `json:"remaining_tiles"`
	CachedHits            int64            `json:"cached_hits"`
	DownloadedTiles       int64            `json:"downloaded_tiles"`
	DownloadedBytes       int64            `json:"downloaded_bytes"`
	SkippedTiles          int64            `json:"skipped_tiles"`
	FailedTiles           int64            `json:"failed_tiles"`
	RetryCount            int64            `json:"retry_count"`
	ActiveRequests        int64            `json:"active_requests"`
	ActiveWorkers         int64            `json:"active_workers"`
	RetryingRequests      int64            `json:"retrying_requests"`
	ZipEntriesWritten     int64            `json:"zip_entries_written"`
	ZipBytesWritten       int64            `json:"zip_bytes_written"`
	TotalTiles            int64            `json:"total_tiles"`
	Percent               int              `json:"percent"`
	TilesPerSecond        float64          `json:"tiles_per_second"`
	BytesPerSecond        float64          `json:"bytes_per_second"`
	AvgLatencyMs          float64          `json:"avg_latency_ms"`
	MapplsLatencyMs       float64          `json:"mappls_latency_ms,omitempty"`
	MapplsConcurrency     int              `json:"mappls_concurrency,omitempty"`
	WMSLatencyMs          float64          `json:"wms_latency_ms,omitempty"`
	WMSConcurrency        int              `json:"wms_concurrency,omitempty"`
	SGILatencyMs          float64          `json:"sgi_latency_ms,omitempty"`
	SGIConcurrency        int              `json:"sgi_concurrency,omitempty"`
	EstimatedRemainingSec int64            `json:"estimated_remaining_sec"`
	Stalled               bool             `json:"stalled"`
	StallMessage          string           `json:"stall_message,omitempty"`
	FailureBreakdown      map[string]int64 `json:"failure_breakdown,omitempty"`
	Error                 string           `json:"error,omitempty"`
}

type rollingByteSample struct {
	ts    time.Time
	bytes int64
	tiles int64
}

type rollingSpeedTracker struct {
	mu      sync.Mutex
	window  time.Duration
	samples []rollingByteSample
}

func newRollingSpeedTracker(window time.Duration) *rollingSpeedTracker {
	return &rollingSpeedTracker{window: window}
}

func (r *rollingSpeedTracker) add(bytesCount, tilesCount int64) {
	now := time.Now()
	cutoff := now.Add(-r.window)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples = append(r.samples, rollingByteSample{ts: now, bytes: bytesCount, tiles: tilesCount})
	pruneIdx := 0
	for pruneIdx < len(r.samples) && r.samples[pruneIdx].ts.Before(cutoff) {
		pruneIdx++
	}
	if pruneIdx > 0 {
		r.samples = append([]rollingByteSample(nil), r.samples[pruneIdx:]...)
	}
}

func (r *rollingSpeedTracker) rates() (bytesPerSec, tilesPerSec float64) {
	now := time.Now()
	cutoff := now.Add(-r.window)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.samples) == 0 {
		return 0, 0
	}
	var sumB, sumT int64
	var oldest time.Time
	for _, s := range r.samples {
		if s.ts.Before(cutoff) {
			continue
		}
		if oldest.IsZero() || s.ts.Before(oldest) {
			oldest = s.ts
		}
		sumB += s.bytes
		sumT += s.tiles
	}
	if oldest.IsZero() {
		return 0, 0
	}
	span := now.Sub(oldest).Seconds()
	if span < 0.5 {
		span = 0.5
	}
	return float64(sumB) / span, float64(sumT) / span
}

// BaseLayerExportResult holds the generated temporary ZIP path and measured export statistics.
type BaseLayerExportResult struct {
	ZipPath            string    `json:"-"`
	Filename           string    `json:"filename"`
	BaseLayerID        string    `json:"base_layer_id"`
	BaseLayerName      string    `json:"base_layer_name"`
	Provider           string    `json:"provider"`
	SourceMode         string    `json:"source_mode,omitempty"`
	MinZoom            int       `json:"min_zoom"`
	MaxZoom            int       `json:"max_zoom"`
	Bounds             []float64 `json:"bounds"`
	Workers            int       `json:"workers"`
	TotalTiles         int64     `json:"total_tiles"`
	CompletedTiles     int64     `json:"completed_tiles"`
	CachedHits         int64     `json:"cached_hits"`
	DownloadedTiles    int64     `json:"downloaded_tiles"`
	SkippedTiles       int64     `json:"skipped_tiles"`
	FailedTiles        int64     `json:"failed_tiles"`
	RetryCount         int64     `json:"retry_count"`
	ZipEntriesWritten  int64     `json:"zip_entries_written"`
	AvgLatencyMs       float64   `json:"avg_latency_ms"`
	MapplsLatencyMs    float64   `json:"mappls_latency_ms,omitempty"`
	WMSLatencyMs       float64   `json:"wms_latency_ms,omitempty"`
	SGILatencyMs       float64   `json:"sgi_latency_ms,omitempty"`
	DownloadDurationMs int64     `json:"download_duration_ms"`
	ZipDurationMs      int64     `json:"zip_duration_ms"`
	ZipSizeBytes       int64     `json:"zip_size_bytes"`
	PeakAllocBytes     uint64    `json:"peak_alloc_bytes"`
	ElapsedMs          int64     `json:"elapsed_ms"`
}

type exportSourceProfile struct {
	mode           string
	mapplsLimiter  *adaptiveProviderLimiter
	wmsLimiter     *adaptiveProviderLimiter
	sgiLimiter     *adaptiveProviderLimiter
	retryingReqs   *atomic.Int64
	failures       *exportFailureTracker
	useOSMFallback atomic.Bool
}

func newExportSourceProfile(workers int, isWMTS bool, retryingReqs *atomic.Int64) *exportSourceProfile {
	if isWMTS {
		initSGI := workers
		if initSGI < 4 {
			initSGI = 4
		}
		if initSGI > 16 {
			initSGI = 16
		}
		return &exportSourceProfile{
			mode:         "wmts",
			sgiLimiter:   newAdaptiveProviderLimiter("sgi_wmts", initSGI, 2, 16),
			retryingReqs: retryingReqs,
			failures:     newExportFailureTracker(),
		}
	}
	initComp := workers
	if initComp > 12 {
		initComp = 12
	}
	return &exportSourceProfile{
		mode:          "composite",
		mapplsLimiter: newAdaptiveProviderLimiter("mappls", initComp, 2, 12),
		wmsLimiter:    newAdaptiveProviderLimiter("ujjain_wms", initComp, 2, 12),
		retryingReqs:  retryingReqs,
		failures:      newExportFailureTracker(),
	}
}

type exportFailureTracker struct {
	mu        sync.Mutex
	logged    int64
	counts    map[string]int64
	lastError string
}

func newExportFailureTracker() *exportFailureTracker {
	return &exportFailureTracker{counts: make(map[string]int64)}
}

func (f *exportFailureTracker) record(tc xyzTileCoord, reqURL, phase string, status int, dur time.Duration, headers http.Header, body []byte, err error) {
	if f == nil {
		return
	}
	errStr := ""
	if err != nil {
		errStr = err.Error()
	}
	f.mu.Lock()
	f.counts[phase]++
	if errStr != "" {
		f.lastError = errStr
	}
	f.logged++
	n := f.logged
	f.mu.Unlock()

	if n <= 10 {
		bodySnippet := strings.TrimSpace(string(body))
		if len(bodySnippet) > 300 {
			bodySnippet = bodySnippet[:300] + "..."
		}
		ct := ""
		if headers != nil {
			ct = headers.Get("Content-Type")
		}
		log.Printf(
			"[BASE_LAYER_TILE_FAIL] n=%d z=%d x=%d y=%d phase=%s status=%d duration_ms=%d content_type=%q url=%s err=%q body=%q",
			n, tc.z, tc.x, tc.y, phase, status, dur.Milliseconds(), ct, reqURL, errStr, bodySnippet,
		)
	}
}

func (f *exportFailureTracker) snapshot() (map[string]int64, string) {
	if f == nil {
		return nil, ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.counts) == 0 {
		return nil, f.lastError
	}
	cp := make(map[string]int64, len(f.counts))
	for k, v := range f.counts {
		cp[k] = v
	}
	return cp, f.lastError
}

// classifyTileFetchError distinguishes permanent configuration/proxy/TLS/DNS/4xx errors from recoverable network/5xx/429 errors.
func classifyTileFetchError(err error, statusCode int) (phase string, permanent bool) {
	if statusCode > 0 {
		switch {
		case statusCode == http.StatusBadRequest:
			return "http_400", true
		case statusCode == http.StatusUnauthorized:
			return "http_401", true
		case statusCode == http.StatusForbidden:
			return "http_403", true
		case statusCode == http.StatusNotFound || statusCode == http.StatusGone:
			return "http_404", true
		case statusCode == http.StatusTooManyRequests:
			return "http_429", false
		case statusCode >= 500:
			return "http_5xx", false
		default:
			return fmt.Sprintf("http_%d", statusCode), statusCode >= 400 && statusCode < 500
		}
	}
	if err == nil {
		return "unknown", false
	}
	var uErr *url.Error
	if errors.As(err, &uErr) && uErr.Err != nil {
		err = uErr.Err
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns", dnsErr.IsNotFound || !dnsErr.Temporary()
	}
	var certErr x509.CertificateInvalidError
	var hostErr x509.HostnameError
	var authErr x509.UnknownAuthorityError
	if errors.As(err, &certErr) || errors.As(err, &hostErr) || errors.As(err, &authErr) {
		return "tls", true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "forbidden") || strings.Contains(msg, "proxyconnect") || strings.Contains(msg, "407") {
		return "proxy_forbidden", true
	}
	if strings.Contains(msg, "x509") || strings.Contains(msg, "tls:") {
		return "tls", true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout", false
	}
	return "network", false
}

type exportJobState struct {
	BaseLayerID    string    `json:"base_layer_id"`
	MinZoom        int       `json:"min_zoom"`
	MaxZoom        int       `json:"max_zoom"`
	Bounds         []float64 `json:"bounds"`
	TotalTiles     int64     `json:"total_tiles"`
	CompletedTiles int64     `json:"completed_tiles"`
	SkippedTiles   int64     `json:"skipped_tiles"`
	Status         string    `json:"status"`
	UpdatedAt      string    `json:"updated_at"`
}

type permanentTileError struct {
	err error
}

func (e permanentTileError) Error() string { return e.err.Error() }
func (e permanentTileError) Unwrap() error { return e.err }

var (
	baseLayerCacheDirOverride = ""
	mapplsStillBaseURL        = "https://apis.mappls.com"
	osmFallbackTileURL        = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	errMapplsAccessDenied     = errors.New("mappls still_image access denied")

	baseLayerExportProgressMu sync.RWMutex
	baseLayerExportProgress   = map[string]BaseLayerExportProgress{}

	tileFlightMu sync.Mutex
	tileFlights  = map[string]*tileFlightCall{}

	cacheSigMu sync.Mutex
)

type tileFlightCall struct {
	done  chan struct{}
	bytes []byte
	err   error
}

func baseLayerCacheRoot() string {
	if strings.TrimSpace(baseLayerCacheDirOverride) != "" {
		return filepath.Clean(baseLayerCacheDirOverride)
	}
	return "tile-cache"
}

func sourceCacheSlug(baseLayerID string) string {
	switch strings.TrimSpace(baseLayerID) {
	case models.BaseLayerIDMapplsUjjainCCTV:
		return "mappls-ujjain"
	case models.BaseLayerIDUSCLKumbhMela:
		return "uscl-kumbh"
	case models.BaseLayerIDMappls:
		return "mappls-basemap"
	default:
		safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(strings.TrimSpace(baseLayerID))
		if safe == "" {
			return "unknown"
		}
		return safe
	}
}

func baseLayerCachedTilePath(sourceSlug string, z, x, y int) string {
	return filepath.Join(baseLayerCacheRoot(), sourceSlug, strconv.Itoa(z), strconv.Itoa(x), strconv.Itoa(y)+".png")
}

// ensureSourceCacheSignature invalidates a source's cache directory if its URL/layer/style signature changed.
func ensureSourceCacheSignature(sourceSlug, signature string) {
	if strings.TrimSpace(sourceSlug) == "" || strings.TrimSpace(signature) == "" {
		return
	}
	dir := filepath.Join(baseLayerCacheRoot(), sourceSlug)
	sigPath := filepath.Join(dir, ".source_sig")

	cacheSigMu.Lock()
	defer cacheSigMu.Unlock()

	if raw, err := os.ReadFile(sigPath); err == nil {
		if strings.TrimSpace(string(raw)) == signature {
			return
		}
		// Configuration changed — invalidate stale cache cleanly
		_ = storage.SafeRemoveAll(dir)
	}
	_ = os.MkdirAll(dir, 0755)
	_ = os.WriteFile(sigPath, []byte(signature), 0644)
}

func computeSourceSignature(bl *models.BaseLayer, includeMappls, includeUjjainWMS bool, wmtsTileURL string) string {
	h := sha256.New()
	fmt.Fprintf(h, "id=%s|provider=%s|type=%s|crs=%s|", bl.ID, bl.Provider, bl.SourceType, bl.SourceCRS)
	if wmtsTileURL != "" {
		fmt.Fprintf(h, "wmts=%s|", wmtsTileURL)
	}
	if includeMappls {
		fmt.Fprintf(h, "mappls=%s|basemap_type=%s|", mapplsStillBaseURL, envOrDefault("VITE_MAPPLS_BASEMAP_TYPE", "vector"))
	}
	if includeUjjainWMS {
		fmt.Fprintf(h, "wms=%s|layer=%s|", ujjainWMSBaseEndpoint(), ujjainWMSLayerID())
	}
	return hex.EncodeToString(h.Sum(nil))
}

// InvalidateBaseLayerCache removes all cached tiles for a specific base layer.
func InvalidateBaseLayerCache(baseLayerID string) error {
	slug := sourceCacheSlug(baseLayerID)
	if slug == "" {
		return nil
	}
	return storage.SafeRemoveAll(filepath.Join(baseLayerCacheRoot(), slug))
}

func exportJobStatePath(blID string, minZ, maxZ int, bounds []float64) string {
	h := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|%.5f,%.5f,%.5f,%.5f", blID, minZ, maxZ, bounds[0], bounds[1], bounds[2], bounds[3]))
	return filepath.Join(baseLayerCacheRoot(), ".jobs", hex.EncodeToString(h[:8])+".json")
}

func saveExportJobState(path string, st exportJobState) {
	if raw, err := json.MarshalIndent(st, "", "  "); err == nil {
		_ = writeFileAtomic(path, raw)
	}
}

func setBaseLayerExportProgress(p BaseLayerExportProgress) {
	if strings.TrimSpace(p.ExportID) == "" {
		return
	}
	baseLayerExportProgressMu.Lock()
	baseLayerExportProgress[p.ExportID] = p
	baseLayerExportProgressMu.Unlock()
}

// GetBaseLayerExportProgress returns the latest progress snapshot for an export_id.
func GetBaseLayerExportProgress(exportID string) (BaseLayerExportProgress, bool) {
	baseLayerExportProgressMu.RLock()
	defer baseLayerExportProgressMu.RUnlock()
	p, ok := baseLayerExportProgress[strings.TrimSpace(exportID)]
	return p, ok
}

type xyzTileCoord struct {
	z, x, y int
}

func lonLatToTileXYZ(lon, lat float64, z int) (int, int) {
	latC := math.Max(-85.05112878, math.Min(85.05112878, lat))
	n := math.Pow(2, float64(z))
	x := int(math.Floor((lon + 180.0) / 360.0 * n))
	latRad := latC * math.Pi / 180.0
	y := int(math.Floor((1.0 - math.Asinh(math.Tan(latRad))/math.Pi) / 2.0 * n))
	maxCoord := (1 << uint(z)) - 1
	if x < 0 {
		x = 0
	} else if x > maxCoord {
		x = maxCoord
	}
	if y < 0 {
		y = 0
	} else if y > maxCoord {
		y = maxCoord
	}
	return x, y
}

func lonLatTo3857(lon, lat float64) (float64, float64) {
	latC := math.Max(-85.05112878, math.Min(85.05112878, lat))
	x := lon * baseLayerExportOrigin / 180.0
	y := math.Log(math.Tan((90.0+latC)*math.Pi/360.0)) / (math.Pi / 180.0)
	y = y * baseLayerExportOrigin / 180.0
	return x, y
}

func tileXYZCenterLonLat(z, x, y int) (float64, float64) {
	n := math.Pow(2, float64(z))
	lon := ((float64(x)+0.5)/n)*360.0 - 180.0
	latRad := math.Atan(math.Sinh(math.Pi * (1.0 - 2.0*(float64(y)+0.5)/n)))
	lat := latRad * 180.0 / math.Pi
	return lon, lat
}

func tileXYZBounds3857(z, x, y int) (float64, float64, float64, float64) {
	n := math.Pow(2, float64(z))
	span := (2.0 * baseLayerExportOrigin) / n
	minX := -baseLayerExportOrigin + float64(x)*span
	maxX := minX + span
	maxY := baseLayerExportOrigin - float64(y)*span
	minY := maxY - span
	return minX, minY, maxX, maxY
}

// DefaultSampleTileForBaseLayer returns a representative (z, x, y) tile inside the base layer's extent.
func DefaultSampleTileForBaseLayer(bl *models.BaseLayer, zoom int) (int, int, int) {
	if zoom < 0 {
		zoom = 0
	}
	if zoom > 21 {
		zoom = 21
	}
	cLon, cLat := 75.7885, 23.1765
	if bl != nil && len(bl.Extent) == 4 {
		cLon = (bl.Extent[0] + bl.Extent[2]) / 2.0
		cLat = (bl.Extent[1] + bl.Extent[3]) / 2.0
	}
	x, y := lonLatToTileXYZ(cLon, cLat, zoom)
	return zoom, x, y
}

// CalculateXYZTilesForBounds returns unique Web Mercator XYZ tile coordinates intersecting bounds [west, south, east, north]
// across zoom levels minZoom..maxZoom inclusive, handling antimeridian-crossing bounds (west > east).
func CalculateXYZTilesForBounds(bounds []float64, minZoom, maxZoom int) ([]xyzTileCoord, error) {
	if len(bounds) != 4 {
		return nil, fmt.Errorf("%w: bounds must contain [west, south, east, north]", models.ErrInvalidBaseLayerRequest)
	}
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	if south > north {
		south, north = north, south
	}
	if minZoom < 0 || maxZoom > 21 || minZoom > maxZoom {
		return nil, fmt.Errorf("%w: zoom range must satisfy 0 <= min_zoom <= max_zoom <= 21", models.ErrInvalidBaseLayerRequest)
	}

	var spans [][2]float64
	if west > east {
		// Antimeridian crossing: split into [west, 180] and [-180, east]
		spans = [][2]float64{{west, 180.0}, {-180.0, east}}
	} else {
		spans = [][2]float64{{west, east}}
	}

	seen := make(map[xyzTileCoord]struct{})
	var tiles []xyzTileCoord
	for z := minZoom; z <= maxZoom; z++ {
		for _, sp := range spans {
			minX, maxY := lonLatToTileXYZ(sp[0], south, z)
			maxX, minY := lonLatToTileXYZ(sp[1], north, z)
			if minX > maxX {
				minX, maxX = maxX, minX
			}
			if minY > maxY {
				minY, maxY = maxY, minY
			}
			for x := minX; x <= maxX; x++ {
				for y := minY; y <= maxY; y++ {
					tc := xyzTileCoord{z: z, x: x, y: y}
					if _, dup := seen[tc]; !dup {
						seen[tc] = struct{}{}
						tiles = append(tiles, tc)
					}
				}
			}
		}
	}
	return tiles, nil
}

func clampBoundsToCoverage(reqBounds, providerBounds []float64) []float64 {
	if len(reqBounds) != 4 {
		return providerBounds
	}
	if len(providerBounds) != 4 {
		return reqBounds
	}
	// Do not clamp antimeridian-crossing spans naively
	if reqBounds[0] > reqBounds[2] || providerBounds[0] > providerBounds[2] {
		return reqBounds
	}
	w := math.Max(reqBounds[0], providerBounds[0])
	s := math.Max(reqBounds[1], providerBounds[1])
	e := math.Min(reqBounds[2], providerBounds[2])
	n := math.Min(reqBounds[3], providerBounds[3])
	if w >= e || s >= n {
		// Disjoint: return empty-area clamped bounds or fallback to requested bounds for caller validation
		return []float64{w, s, e, n}
	}
	return []float64{w, s, e, n}
}

func resolveBaseLayerSources(bl *models.BaseLayer) (includeMappls, includeUjjainWMS bool, wmtsTileURL string, err error) {
	if bl == nil || bl.IsDefault || bl.ID == models.BaseLayerTypeWorldMap {
		return false, false, "", fmt.Errorf("%w: select a custom base layer before exporting", models.ErrInvalidBaseLayerRequest)
	}
	if strings.EqualFold(bl.SourceType, models.BaseLayerTypeWMTS) || bl.ID == models.BaseLayerIDUSCLKumbhMela {
		wmtsTileURL = strings.TrimSpace(bl.TileURL)
		if wmtsTileURL == "" && bl.RenderingSource != nil {
			if raw, ok := bl.RenderingSource["tile_url"].(string); ok {
				wmtsTileURL = strings.TrimSpace(raw)
			}
		}
		if wmtsTileURL == "" {
			return false, false, "", fmt.Errorf("%w: WMTS base layer has no tile_url configured", models.ErrInvalidBaseLayerRequest)
		}
		return false, false, wmtsTileURL, nil
	}
	// Support custom HTTP(S) XYZ/tile URLs regardless of SourceType label ("xyz", "custom", "raster", etc.).
	candidateURL := strings.TrimSpace(bl.TileURL)
	if candidateURL == "" && bl.RenderingSource != nil {
		for _, k := range []string{"tile_url", "tile_url_template"} {
			if raw, ok := bl.RenderingSource[k].(string); ok && strings.TrimSpace(raw) != "" {
				candidateURL = strings.TrimSpace(raw)
				break
			}
		}
	}
	lowerURL := strings.ToLower(candidateURL)
	if strings.HasPrefix(lowerURL, "http://") || strings.HasPrefix(lowerURL, "https://") {
		return false, false, candidateURL, nil
	}

	includeMappls = bl.ID == models.BaseLayerIDMappls ||
		bl.ID == models.BaseLayerIDMapplsUjjainCCTV ||
		strings.EqualFold(bl.Provider, "mappls") ||
		strings.EqualFold(bl.SourceType, models.BaseLayerTypeComposite)
	includeUjjainWMS = bl.ID == models.BaseLayerIDMapplsUjjainCCTV ||
		strings.EqualFold(bl.SourceType, models.BaseLayerTypeComposite) ||
		strings.EqualFold(bl.SourceType, "wms")

	if !includeMappls && !includeUjjainWMS {
		if strings.TrimSpace(bl.DatasetID) != "" {
			return false, false, "", nil
		}
		return false, false, "", fmt.Errorf("%w: base layer source_type %q is not supported for tile export", models.ErrInvalidBaseLayerRequest, bl.SourceType)
	}
	return includeMappls, includeUjjainWMS, "", nil
}

func (s *BaseLayerService) resolveBaseLayerDatasetSource(bl *models.BaseLayer) (xyzDir, mbtilesPath string) {
	if s == nil || bl == nil || strings.TrimSpace(bl.DatasetID) == "" {
		return "", ""
	}
	ds := s.findDataset(bl.DatasetID)
	if ds == nil {
		return "", ""
	}
	if tp := strings.TrimSpace(ds.TilePath); tp != "" {
		if info, err := os.Stat(tp); err == nil {
			if info.IsDir() {
				xyzDir = tp
			} else if strings.HasSuffix(strings.ToLower(tp), ".mbtiles") {
				mbtilesPath = tp
			}
		}
	}
	if xyzDir == "" {
		var cands []string
		if sp := strings.TrimSpace(ds.StoragePath); sp != "" {
			cands = append(cands, filepath.Join(filepath.Dir(sp), "tiles_xyz"))
		}
		if s.cfg != nil && strings.TrimSpace(s.cfg.SessionStorageDir) != "" && strings.TrimSpace(ds.SessionID) != "" {
			cands = append(cands, filepath.Join(s.cfg.SessionStorageDir, ds.SessionID, "datasets", ds.ID, "tiles_xyz"))
		}
		for _, cand := range cands {
			if info, err := os.Stat(cand); err == nil && info.IsDir() {
				xyzDir = cand
				break
			}
		}
	}
	if mbtilesPath == "" && strings.HasSuffix(strings.ToLower(strings.TrimSpace(ds.StoragePath)), ".mbtiles") {
		if info, err := os.Stat(ds.StoragePath); err == nil && !info.IsDir() {
			mbtilesPath = ds.StoragePath
		}
	}
	return xyzDir, mbtilesPath
}

func readLocalDatasetTile(xyzDir, mbtilesPath string, z, x, y int) ([]byte, error) {
	if xyzDir != "" {
		tilePath := filepath.Join(xyzDir, strconv.Itoa(z), strconv.Itoa(x), fmt.Sprintf("%d.png", y))
		data, err := os.ReadFile(tilePath)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		return data, nil
	}
	if mbtilesPath != "" {
		data, _, _, err := gis.ReadMBTilesTile(mbtilesPath, xyzDir, "tms", "png", z, x, y)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, nil
			}
			return nil, err
		}
		return data, nil
	}
	return nil, fmt.Errorf("%w: base layer dataset has no XYZ tile cache or MBTiles source for export", models.ErrInvalidBaseLayerRequest)
}

func xyzRangeForBounds(bounds []float64, z int) (minX, minY, maxX, maxY int) {
	if len(bounds) != 4 {
		maxCoord := (1 << uint(z)) - 1
		return 0, 0, maxCoord, maxCoord
	}
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	if south > north {
		south, north = north, south
	}
	if west > east {
		maxCoord := (1 << uint(z)) - 1
		_, yMax := lonLatToTileXYZ(west, south, z)
		_, yMin := lonLatToTileXYZ(east, north, z)
		if yMin > yMax {
			yMin, yMax = yMax, yMin
		}
		return 0, yMin, maxCoord, yMax
	}
	minX, maxY = lonLatToTileXYZ(west, south, z)
	maxX, minY = lonLatToTileXYZ(east, north, z)
	if minX > maxX {
		minX, maxX = maxX, minX
	}
	if minY > maxY {
		minY, maxY = maxY, minY
	}
	return minX, minY, maxX, maxY
}

func scanXYZDirTilesForBounds(xyzDir string, bounds []float64, minZoom, maxZoom int) ([]xyzTileCoord, error) {
	var coords []xyzTileCoord
	for z := minZoom; z <= maxZoom; z++ {
		zDir := filepath.Join(xyzDir, strconv.Itoa(z))
		xEntries, err := os.ReadDir(zDir)
		if err != nil {
			continue
		}
		minX, minY, maxX, maxY := xyzRangeForBounds(bounds, z)
		for _, xe := range xEntries {
			if !xe.IsDir() {
				continue
			}
			x, err := strconv.Atoi(xe.Name())
			if err != nil || x < minX || x > maxX {
				continue
			}
			yEntries, err := os.ReadDir(filepath.Join(zDir, xe.Name()))
			if err != nil {
				continue
			}
			for _, ye := range yEntries {
				if ye.IsDir() || !strings.HasSuffix(strings.ToLower(ye.Name()), ".png") {
					continue
				}
				yStr := strings.TrimSuffix(ye.Name(), filepath.Ext(ye.Name()))
				y, err := strconv.Atoi(yStr)
				if err != nil || y < minY || y > maxY {
					continue
				}
				coords = append(coords, xyzTileCoord{z: z, x: x, y: y})
			}
		}
	}
	return coords, nil
}

// RenderBaseLayerTile is the shared tile engine used by BOTH Local ZIP Export and ArcGIS REST Tile URL Export.
func (s *BaseLayerService) RenderBaseLayerTile(
	ctx context.Context,
	userID string,
	baseLayerID string,
	z, x, y int,
) (pngBytes []byte, cacheHit bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if z < 0 || z > 21 {
		return nil, false, fmt.Errorf("%w: zoom %d out of supported range 0..21", models.ErrInvalidBaseLayerRequest, z)
	}
	maxCoord := 1 << uint(z)
	if x < 0 || x >= maxCoord || y < 0 || y >= maxCoord {
		return nil, false, fmt.Errorf("%w: tile (%d,%d,%d) out of range", models.ErrInvalidBaseLayerRequest, z, x, y)
	}

	bl, err := s.GetBaseLayer(ctx, userID, baseLayerID)
	if err != nil {
		return nil, false, err
	}
	pngBytes, cacheHit, _, err = s.renderBaseLayerTileWithOptions(ctx, bl, z, x, y, true, nil)
	return pngBytes, cacheHit, err
}

func (s *BaseLayerService) renderBaseLayerTileResolved(
	ctx context.Context,
	bl *models.BaseLayer,
	z, x, y int,
) (pngBytes []byte, cacheHit bool, err error) {
	pngBytes, cacheHit, _, err = s.renderBaseLayerTileWithOptions(ctx, bl, z, x, y, true, nil)
	return pngBytes, cacheHit, err
}

func (s *BaseLayerService) renderBaseLayerTileWithOptions(
	ctx context.Context,
	bl *models.BaseLayer,
	z, x, y int,
	useCache bool,
	profile *exportSourceProfile,
) (pngBytes []byte, cacheHit bool, retries int64, err error) {
	includeMappls, includeUjjainWMS, wmtsTileURL, err := resolveBaseLayerSources(bl)
	if err != nil {
		return nil, false, 0, err
	}
	if !includeMappls && !includeUjjainWMS && wmtsTileURL == "" {
		xyzDir, mbtilesPath := s.resolveBaseLayerDatasetSource(bl)
		if xyzDir != "" || mbtilesPath != "" {
			data, readErr := readLocalDatasetTile(xyzDir, mbtilesPath, z, x, y)
			if readErr != nil {
				return nil, false, 0, readErr
			}
			return data, true, 0, nil
		}
		return nil, false, 0, fmt.Errorf("%w: base layer dataset has no generated tiles yet", models.ErrInvalidBaseLayerRequest)
	}

	slug := sourceCacheSlug(bl.ID)
	ensureSourceCacheSignature(slug, computeSourceSignature(bl, includeMappls, includeUjjainWMS, wmtsTileURL))
	cachePath := baseLayerCachedTilePath(slug, z, x, y)

	if useCache {
		if raw, rErr := os.ReadFile(cachePath); rErr == nil && isValidPNGSignature(raw) {
			return raw, true, 0, nil
		}
	}

	flightKey := fmt.Sprintf("%s/%d/%d/%d", slug, z, x, y)
	tileFlightMu.Lock()
	if existing, ok := tileFlights[flightKey]; ok {
		tileFlightMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, false, 0, ctx.Err()
		case <-existing.done:
			return existing.bytes, false, 0, existing.err
		}
	}
	call := &tileFlightCall{done: make(chan struct{})}
	tileFlights[flightKey] = call
	tileFlightMu.Unlock()

	defer func() {
		call.bytes = pngBytes
		call.err = err
		close(call.done)
		tileFlightMu.Lock()
		delete(tileFlights, flightKey)
		tileFlightMu.Unlock()
	}()

	if useCache {
		if raw, rErr := os.ReadFile(cachePath); rErr == nil && isValidPNGSignature(raw) {
			return raw, true, 0, nil
		}
	}

	tc := xyzTileCoord{z: z, x: x, y: y}
	if wmtsTileURL != "" {
		var sgiLim *adaptiveProviderLimiter
		var retCounter *atomic.Int64
		var failTracker *exportFailureTracker
		if profile != nil {
			sgiLim = profile.sgiLimiter
			retCounter = profile.retryingReqs
			failTracker = profile.failures
		}
		pngBytes, retries, err = fetchWMTSTileWithRetry(ctx, wmtsTileURL, tc, sgiLim, retCounter, failTracker)
	} else {
		pngBytes, retries, err = renderCompositeBaseLayerTile(ctx, tc, includeMappls, includeUjjainWMS, useCache, profile)
	}
	if err != nil {
		return nil, false, retries, err
	}

	if len(pngBytes) > 0 {
		_ = writeFileAtomic(cachePath, pngBytes)
	}
	return pngBytes, false, retries, nil
}

func isValidPNGSignature(data []byte) bool {
	return len(data) > 8 &&
		data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 &&
		data[4] == 0x0D && data[5] == 0x0A && data[6] == 0x1A && data[7] == 0x0A
}

// isImageTransparent returns true if every pixel in an already-decoded image has alpha == 0.
func isImageTransparent(img image.Image) bool {
	b := img.Bounds()
	if b.Empty() {
		return true
	}
	switch typed := img.(type) {
	case *image.NRGBA:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			rowOff := (y - typed.Rect.Min.Y) * typed.Stride
			for x := b.Min.X; x < b.Max.X; x++ {
				if typed.Pix[rowOff+(x-typed.Rect.Min.X)*4+3] != 0 {
					return false
				}
			}
		}
		return true
	case *image.RGBA:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			rowOff := (y - typed.Rect.Min.Y) * typed.Stride
			for x := b.Min.X; x < b.Max.X; x++ {
				if typed.Pix[rowOff+(x-typed.Rect.Min.X)*4+3] != 0 {
					return false
				}
			}
		}
		return true
	default:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				_, _, _, a := img.At(x, y).RGBA()
				if a != 0 {
					return false
				}
			}
		}
		return true
	}
}

// isEmptyOrTransparentTilePNG returns true when raw PNG bytes are invalid/empty or all pixels have alpha == 0.
// Valid dark, white, or low-contrast opaque tiles (A > 0) are preserved.
func isEmptyOrTransparentTilePNG(raw []byte) bool {
	if !isValidPNGSignature(raw) {
		return true
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return true
	}
	return isImageTransparent(img)
}

func writeFileAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tile_*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// BuildArcGISMapServerMetadata builds ArcGIS REST-compatible MapServer JSON metadata for a base layer.
func (s *BaseLayerService) BuildArcGISMapServerMetadata(ctx context.Context, userID, serviceName, baseURL string) (map[string]interface{}, error) {
	bl, err := s.GetBaseLayer(ctx, userID, serviceName)
	if err != nil {
		return nil, err
	}
	if _, _, _, srcErr := resolveBaseLayerSources(bl); srcErr != nil {
		return nil, srcErr
	}

	bounds := bl.Extent
	if len(bounds) != 4 {
		bounds = []float64{-180, -85.05112878, 180, 85.05112878}
	}
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	minX, minY := lonLatTo3857(west, south)
	maxX, maxY := lonLatTo3857(east, north)

	lods := make([]map[string]interface{}, 0, 22)
	for z := 0; z <= 21; z++ {
		res := baseLayerExportInitRes / math.Pow(2, float64(z))
		scale := res * 96.0 / 0.0254
		lods = append(lods, map[string]interface{}{
			"level":      z,
			"resolution": res,
			"scale":      scale,
		})
	}

	sr := map[string]interface{}{
		"wkid":       102100,
		"latestWkid": 3857,
	}
	extentObj := map[string]interface{}{
		"xmin":             minX,
		"ymin":             minY,
		"xmax":             maxX,
		"ymax":             maxY,
		"spatialReference": sr,
	}

	attribution := "© Veracity Maps"
	if strings.EqualFold(bl.Provider, "mappls") || bl.ID == models.BaseLayerIDMappls || bl.ID == models.BaseLayerIDMapplsUjjainCCTV {
		attribution = "© Mappls (MapmyIndia)"
		if bl.ID == models.BaseLayerIDMapplsUjjainCCTV {
			attribution = "© Mappls (MapmyIndia) • Ujjain CCTV GIS"
		}
	}

	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	tileTemplate := fmt.Sprintf("%s/arcgis/rest/services/%s/MapServer/tile/{0}/{2}/{1}", cleanBase, bl.ID)

	return map[string]interface{}{
		"currentVersion":            10.91,
		"serviceDescription":        bl.Description,
		"mapName":                   bl.Name,
		"description":               bl.Description,
		"copyrightText":             attribution,
		"supportsDynamicLayers":     false,
		"singleFusedMapCache":       true,
		"minZoom":                   0,
		"maxZoom":                   21,
		"minScale":                  lods[0]["scale"],
		"maxScale":                  lods[len(lods)-1]["scale"],
		"units":                     "esriMeters",
		"supportedImageFormatTypes": "PNG",
		"capabilities":              "Map,Tilemap",
		"spatialReference":          sr,
		"initialExtent":             extentObj,
		"fullExtent":                extentObj,
		"geographicExtent":          bounds,
		"tileInfo": map[string]interface{}{
			"rows":               baseLayerExportTileSize,
			"cols":               baseLayerExportTileSize,
			"dpi":                96,
			"format":             "PNG",
			"compressionQuality": 0,
			"origin": map[string]interface{}{
				"x": -baseLayerExportOrigin,
				"y": baseLayerExportOrigin,
			},
			"spatialReference": sr,
			"lods":             lods,
		},
		"layers":          bl.Layers,
		"tileUrlTemplate": tileTemplate,
	}, nil
}

// GenerateCustomBaseLayerExport exports the selected custom base layer into an offline-ready
// Custom Local Tiles ZIP (Custom_Base_Layer.zip) using parallel workers, persistent source+composite
// tile caches, empty-tile skipping, retry pass, and streaming archive/zip output.
func (s *BaseLayerService) GenerateCustomBaseLayerExport(
	ctx context.Context,
	userID string,
	req BaseLayerExportRequest,
) (*BaseLayerExportResult, error) {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}

	blID := strings.TrimSpace(req.BaseLayerID)
	bl, err := s.GetBaseLayer(ctx, userID, blID)
	if err != nil {
		return nil, err
	}
	includeMappls, includeUjjainWMS, wmtsTileURL, err := resolveBaseLayerSources(bl)
	if err != nil {
		return nil, err
	}
	var datasetXYZDir, datasetMBTiles string
	if !includeMappls && !includeUjjainWMS && wmtsTileURL == "" {
		datasetXYZDir, datasetMBTiles = s.resolveBaseLayerDatasetSource(bl)
		if datasetXYZDir == "" && datasetMBTiles == "" {
			return nil, fmt.Errorf("%w: base layer dataset has no XYZ tile cache or MBTiles source for export", models.ErrInvalidBaseLayerRequest)
		}
	}

	minZoom := 0
	maxZoom := 21
	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}
	if minZoom < 0 || maxZoom > 21 || minZoom > maxZoom {
		return nil, fmt.Errorf("%w: zoom range must satisfy 0 <= min_zoom <= max_zoom <= 21", models.ErrInvalidBaseLayerRequest)
	}

	workers := req.Workers
	if workers <= 0 {
		workers = baseLayerExportDefWorkers
	}
	if workers < baseLayerExportMinWorkers {
		workers = baseLayerExportMinWorkers
	}
	if workers > baseLayerExportMaxWorkers {
		workers = baseLayerExportMaxWorkers
	}

	useCache := true
	if req.UseCache != nil {
		useCache = *req.UseCache
	}
	skipEmpty := true
	if req.SkipEmptyTiles != nil {
		skipEmpty = *req.SkipEmptyTiles
	}

	bounds := req.Bounds
	if len(bounds) != 4 {
		bounds = bl.Extent
	} else if len(bl.Extent) == 4 {
		bounds = clampBoundsToCoverage(bounds, bl.Extent)
	}
	if len(bounds) != 4 || (bounds[0] <= bounds[2] && bounds[0] == bounds[2]) || bounds[1] >= bounds[3] {
		return nil, fmt.Errorf("%w: selected bounds do not intersect the base layer coverage", models.ErrInvalidBaseLayerRequest)
	}

	var tiles []xyzTileCoord
	if datasetXYZDir != "" {
		tiles, err = scanXYZDirTilesForBounds(datasetXYZDir, bounds, minZoom, maxZoom)
	} else {
		tiles, err = CalculateXYZTilesForBounds(bounds, minZoom, maxZoom)
	}
	if err != nil {
		return nil, err
	}
	if len(tiles) == 0 {
		return nil, fmt.Errorf("%w: no XYZ tiles intersect the selected base layer extent", models.ErrInvalidBaseLayerRequest)
	}

	totalTiles := int64(len(tiles))
	jobPath := exportJobStatePath(bl.ID, minZoom, maxZoom, bounds)

	// Pre-flight source validation: test one representative tile inside coverage before queuing bulk jobs.
	probeProfile := newExportSourceProfile(workers, wmtsTileURL != "", nil)
	var probeRetries int64
	if datasetXYZDir != "" || datasetMBTiles != "" {
		var sampleBytes []byte
		for _, cand := range tiles {
			b, rErr := readLocalDatasetTile(datasetXYZDir, datasetMBTiles, cand.z, cand.x, cand.y)
			if rErr == nil && len(b) > 0 {
				sampleBytes = b
				break
			}
		}
		if len(sampleBytes) == 0 {
			return nil, fmt.Errorf("%w: no valid PNG tiles found in dataset for zoom range %d-%d", models.ErrInvalidBaseLayerRequest, minZoom, maxZoom)
		}
		if cfg, cfgErr := png.DecodeConfig(bytes.NewReader(sampleBytes)); cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return nil, permanentTileError{err: fmt.Errorf("dataset tile validation failed: invalid PNG")}
		}
	} else {
		// Pick a sample tile near the center of the requested bounds at minZoom (or zoom 12 if in range).
		sampleZ := minZoom
		if minZoom <= 12 && maxZoom >= 12 {
			sampleZ = 12
		}
		cLon := (bounds[0] + bounds[2]) / 2.0
		if bounds[0] > bounds[2] {
			cLon = bounds[0]
		}
		cLat := (bounds[1] + bounds[3]) / 2.0
		sx, sy := lonLatToTileXYZ(cLon, cLat, sampleZ)
		probeCtx, probeCancel := context.WithTimeout(ctx, 20*time.Second)
		probeBytes, _, pRetries, probeErr := s.renderBaseLayerTileWithOptions(probeCtx, bl, sampleZ, sx, sy, useCache, probeProfile)
		probeCancel()
		probeRetries = pRetries
		if probeErr != nil {
			failMap, _ := probeProfile.failures.snapshot()
			errStr := fmt.Sprintf("source validation failed at z=%d x=%d y=%d: %v", sampleZ, sx, sy, probeErr)
			setBaseLayerExportProgress(BaseLayerExportProgress{
				ExportID:         req.ExportID,
				Status:           "failed",
				SourceMode:       probeProfile.mode,
				CurrentZoom:      sampleZ,
				TotalTiles:       totalTiles,
				RemainingTiles:   totalTiles,
				FailedTiles:      1,
				FailureBreakdown: failMap,
				Error:            errStr,
			})
			return nil, fmt.Errorf("%s: %w", fmt.Sprintf("source validation failed at z=%d x=%d y=%d", sampleZ, sx, sy), probeErr)
		}
		if cfg, cfgErr := png.DecodeConfig(bytes.NewReader(probeBytes)); cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			errMsg := fmt.Sprintf("source validation returned invalid PNG image at z=%d x=%d y=%d", sampleZ, sx, sy)
			if cfgErr != nil {
				errMsg = fmt.Sprintf("%s: %v", errMsg, cfgErr)
			}
			setBaseLayerExportProgress(BaseLayerExportProgress{
				ExportID:       req.ExportID,
				Status:         "failed",
				SourceMode:     probeProfile.mode,
				CurrentZoom:    sampleZ,
				TotalTiles:     totalTiles,
				RemainingTiles: totalTiles,
				FailedTiles:    1,
				Error:          errMsg,
			})
			return nil, permanentTileError{err: errors.New(errMsg)}
		}
	}

	outZipFile, err := os.CreateTemp("", "veracity_baselayer_export_*.zip")
	if err != nil {
		return nil, err
	}
	outZipPath := outZipFile.Name()
	cleanupZip := func() {
		_ = outZipFile.Close()
		_ = os.Remove(outZipPath)
	}

	zw := zip.NewWriter(outZipFile)
	var zipMu sync.Mutex
	writtenSet := make(map[xyzTileCoord]struct{}, len(tiles))
	isXtraMap := strings.EqualFold(strings.TrimSpace(req.Format), xtraMapCacheFormatName)
	xtraPrefix := XtraMapLayerPrefix(bl)
	var xtraIndexEntries []xtraMapIndexEntry
	xtraWrittenSizes := make(map[string]int64, len(tiles))

	setBaseLayerExportProgress(BaseLayerExportProgress{
		ExportID:       req.ExportID,
		Status:         "preparing",
		CurrentZoom:    minZoom,
		RemainingTiles: totalTiles,
		TotalTiles:     totalTiles,
		Percent:        0,
	})

	var (
		completed       atomic.Int64
		cachedHits      atomic.Int64
		downloadedTiles atomic.Int64
		downloadedBytes atomic.Int64
		skippedTiles    atomic.Int64
		retryCount      atomic.Int64
		writtenTiles    atomic.Int64
		zipBytesWritten atomic.Int64
		activeRequests  atomic.Int64
		retryingReqs    atomic.Int64
		currZoom        atomic.Int64
		peakAlloc       atomic.Uint64
		lastTileNano    atomic.Int64
		lastProgNano    atomic.Int64
		stalledFlag     atomic.Bool
		failedMu        sync.Mutex
		failedQueue     []xyzTileCoord
		permErr         error
	)
	profile := newExportSourceProfile(workers, wmtsTileURL != "", &retryingReqs)
	if probeProfile.useOSMFallback.Load() {
		profile.useOSMFallback.Store(true)
	}
	if probeRetries > 0 {
		retryCount.Add(probeRetries)
	}
	currZoom.Store(int64(minZoom))
	nowNano := time.Now().UnixNano()
	lastTileNano.Store(nowNano)
	speedTracker := newRollingSpeedTracker(10 * time.Second)

	ctxCancel, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()

	downloadStart := time.Now()
	jobs := make(chan xyzTileCoord, workers*4)
	var wg sync.WaitGroup

	collectProfileMetrics := func() (avgLat, mLat float64, mConc int, wLat float64, wConc int, sLat float64, sConc int) {
		if profile.mode == "wmts" && profile.sgiLimiter != nil {
			s := profile.sgiLimiter.Snapshot()
			return s.AvgLatencyMs, 0, 0, 0, 0, s.AvgLatencyMs, s.Limit
		}
		var sum float64
		var count float64
		if profile.mapplsLimiter != nil {
			ms := profile.mapplsLimiter.Snapshot()
			mLat = ms.AvgLatencyMs
			mConc = ms.Limit
			if ms.AvgLatencyMs > 0 {
				sum += ms.AvgLatencyMs
				count++
			}
		}
		if profile.wmsLimiter != nil {
			ws := profile.wmsLimiter.Snapshot()
			wLat = ws.AvgLatencyMs
			wConc = ws.Limit
			if ws.AvgLatencyMs > 0 {
				sum += ws.AvgLatencyMs
				count++
			}
		}
		if count > 0 {
			avgLat = mathRound1(sum / count)
		}
		return avgLat, mLat, mConc, wLat, wConc, 0, 0
	}

	updateProgress := func(status string, force bool) {
		now := time.Now().UnixNano()
		if !force {
			prev := lastProgNano.Load()
			if now-prev < int64(150*time.Millisecond) {
				return
			}
			lastProgNano.Store(now)
		} else {
			lastProgNano.Store(now)
		}

		done := completed.Load()
		rem := totalTiles - done
		if rem < 0 {
			rem = 0
		}
		bytesPerSec, tilesPerSec := speedTracker.rates()
		var eta int64
		if tilesPerSec > 0.05 && done >= 4 && rem > 0 {
			eta = int64(math.Ceil(float64(rem) / tilesPerSec))
		}
		pct := int((done * 95) / totalTiles)
		if pct > 95 {
			pct = 95
		}
		failedMu.Lock()
		failedCount := int64(len(failedQueue))
		failedMu.Unlock()

		act := activeRequests.Load()
		ret := retryingReqs.Load()
		isStalled := stalledFlag.Load()
		stallMsg := ""
		if isStalled {
			stallMsg = fmt.Sprintf("No tile completed for %ds (%d active, %d retrying, %d pending)",
				int(time.Since(time.Unix(0, lastTileNano.Load())).Seconds()), act, ret, rem)
		} else if bytesPerSec == 0 && (act > 0 || ret > 0) && status == "exporting" {
			stallMsg = "Waiting for responses"
		}

		avgLat, mLat, mConc, wLat, wConc, sLat, sConc := collectProfileMetrics()
		failMap, lastErrMsg := profile.failures.snapshot()

		setBaseLayerExportProgress(BaseLayerExportProgress{
			ExportID:              req.ExportID,
			Status:                status,
			SourceMode:            profile.mode,
			CurrentZoom:           int(currZoom.Load()),
			CompletedTiles:        done,
			RemainingTiles:        rem,
			CachedHits:            cachedHits.Load(),
			DownloadedTiles:       downloadedTiles.Load(),
			DownloadedBytes:       downloadedBytes.Load(),
			SkippedTiles:          skippedTiles.Load(),
			FailedTiles:           failedCount,
			RetryCount:            retryCount.Load(),
			ActiveRequests:        act,
			ActiveWorkers:         act,
			RetryingRequests:      ret,
			ZipEntriesWritten:     writtenTiles.Load(),
			ZipBytesWritten:       zipBytesWritten.Load(),
			TotalTiles:            totalTiles,
			Percent:               pct,
			TilesPerSecond:        math.Round(tilesPerSec*10) / 10,
			BytesPerSecond:        math.Round(bytesPerSec),
			AvgLatencyMs:          avgLat,
			MapplsLatencyMs:       mLat,
			MapplsConcurrency:     mConc,
			WMSLatencyMs:          wLat,
			WMSConcurrency:        wConc,
			SGILatencyMs:          sLat,
			SGIConcurrency:        sConc,
			EstimatedRemainingSec: eta,
			Stalled:               isStalled,
			StallMessage:          stallMsg,
			FailureBreakdown:      failMap,
			Error:                 lastErrMsg,
		})
	}

	// Stall detector: monitors last completion timestamp without terminating slow exports
	stallDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stallDone:
				return
			case <-ctxCancel.Done():
				return
			case <-ticker.C:
				sinceLast := time.Since(time.Unix(0, lastTileNano.Load()))
				act := activeRequests.Load()
				ret := retryingReqs.Load()
				if sinceLast > 15*time.Second && (act > 0 || ret > 0) {
					stalledFlag.Store(true)
					rem := totalTiles - completed.Load()
					log.Printf("[BASE_LAYER_EXPORT_STALL] id=%s idle_sec=%.1f active=%d retrying=%d pending=%d queue_len=%d",
						bl.ID, sinceLast.Seconds(), act, ret, rem, len(jobs))
				}
				updateProgress("exporting", true)
			}
		}
	}()
	defer close(stallDone)

	processTile := func(tc xyzTileCoord, allowDeferFailure bool) error {
		currZoom.Store(int64(tc.z))

		activeRequests.Add(1)
		tileCtx, tileCancel := context.WithTimeout(ctxCancel, 45*time.Second)
		pngBytes, hit, retries, fetchErr := s.renderBaseLayerTileWithOptions(tileCtx, bl, tc.z, tc.x, tc.y, useCache, profile)
		tileCancel()
		activeRequests.Add(-1)

		if retries > 0 {
			retryCount.Add(retries)
		}
		if fetchErr != nil {
			var pErr permanentTileError
			if errors.As(fetchErr, &pErr) || !allowDeferFailure {
				return fmt.Errorf("failed at tile z=%d x=%d y=%d: %w", tc.z, tc.x, tc.y, fetchErr)
			}
			failedMu.Lock()
			failedQueue = append(failedQueue, tc)
			failedMu.Unlock()
			updateProgress("exporting", false)
			return nil
		}

		if hit {
			cachedHits.Add(1)
			speedTracker.add(0, 1)
		} else {
			downloadedTiles.Add(1)
			nBytes := int64(len(pngBytes))
			downloadedBytes.Add(nBytes)
			speedTracker.add(nBytes, 1)
		}

		if len(pngBytes) == 0 || (skipEmpty && isEmptyOrTransparentTilePNG(pngBytes)) {
			skippedTiles.Add(1)
		} else {
			entryBytes := pngBytes
			entryName := fmt.Sprintf("%d/%d/%d.png", tc.z, tc.x, tc.y)
			tileFileName := ""
			if isXtraMap {
				var encErr error
				entryBytes, encErr = EncodeXtraMapTilePayload(pngBytes)
				if encErr != nil {
					return encErr
				}
				tileFileName = XtraMapTileFilename(xtraPrefix, tc.x, tc.y, tc.z)
				entryName = xtraPrefix + "/" + tileFileName
			}

			zipMu.Lock()
			_, alreadyWritten := writtenSet[tc]
			var wErr error
			if !alreadyWritten {
				var w io.Writer
				nowUTC := time.Now().UTC()
				w, wErr = zw.CreateHeader(&zip.FileHeader{
					Name:     entryName,
					Method:   zip.Store,
					Modified: nowUTC,
				})
				if wErr == nil {
					_, wErr = w.Write(entryBytes)
				}
				if wErr == nil {
					writtenSet[tc] = struct{}{}
					writtenTiles.Add(1)
					sz := int64(len(entryBytes))
					zipBytesWritten.Add(sz)
					if isXtraMap {
						xtraIndexEntries = append(xtraIndexEntries, xtraMapIndexEntry{
							Filename:  tileFileName,
							Timestamp: DotNetDateTimeToBinary(nowUTC),
							SizeBytes: sz,
						})
						xtraWrittenSizes[tileFileName] = sz
					}
				}
			}
			zipMu.Unlock()
			if wErr != nil {
				return wErr
			}
		}

		lastTileNano.Store(time.Now().UnixNano())
		stalledFlag.Store(false)

		done := completed.Add(1)
		if done%500 == 0 || done == totalTiles {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			for {
				cur := peakAlloc.Load()
				if ms.HeapAlloc <= cur || peakAlloc.CompareAndSwap(cur, ms.HeapAlloc) {
					break
				}
			}
		}

		updateProgress("exporting", done == totalTiles)
		if done%100 == 0 {
			saveExportJobState(jobPath, exportJobState{
				BaseLayerID:    bl.ID,
				MinZoom:        minZoom,
				MaxZoom:        maxZoom,
				Bounds:         bounds,
				TotalTiles:     totalTiles,
				CompletedTiles: done,
				SkippedTiles:   skippedTiles.Load(),
				Status:         "exporting",
				UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
			})
		}
		return nil
	}

	worker := func() {
		defer wg.Done()
		for tc := range jobs {
			if ctxCancel.Err() != nil {
				return
			}
			if err := processTile(tc, true); err != nil {
				failedMu.Lock()
				if permErr == nil {
					permErr = err
				}
				failedMu.Unlock()
				cancelWorkers()
				return
			}
		}
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go worker()
	}

	go func() {
		defer close(jobs)
		for _, tc := range tiles {
			select {
			case <-ctxCancel.Done():
				return
			case jobs <- tc:
			}
		}
	}()

	wg.Wait()

	if permErr != nil {
		_ = zw.Close()
		cleanupZip()
		setBaseLayerExportProgress(BaseLayerExportProgress{
			ExportID:          req.ExportID,
			Status:            "failed",
			CurrentZoom:       int(currZoom.Load()),
			CompletedTiles:    completed.Load(),
			RemainingTiles:    totalTiles - completed.Load(),
			CachedHits:        cachedHits.Load(),
			DownloadedTiles:   downloadedTiles.Load(),
			DownloadedBytes:   downloadedBytes.Load(),
			SkippedTiles:      skippedTiles.Load(),
			FailedTiles:       1,
			RetryCount:        retryCount.Load(),
			ZipEntriesWritten: writtenTiles.Load(),
			TotalTiles:        totalTiles,
			Error:             permErr.Error(),
		})
		return nil, permErr
	}

	if ctx.Err() != nil {
		_ = zw.Close()
		cleanupZip()
		saveExportJobState(jobPath, exportJobState{
			BaseLayerID:    bl.ID,
			MinZoom:        minZoom,
			MaxZoom:        maxZoom,
			Bounds:         bounds,
			TotalTiles:     totalTiles,
			CompletedTiles: completed.Load(),
			SkippedTiles:   skippedTiles.Load(),
			Status:         "cancelled",
			UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
		})
		setBaseLayerExportProgress(BaseLayerExportProgress{
			ExportID:          req.ExportID,
			Status:            "cancelled",
			CurrentZoom:       int(currZoom.Load()),
			CompletedTiles:    completed.Load(),
			RemainingTiles:    totalTiles - completed.Load(),
			CachedHits:        cachedHits.Load(),
			DownloadedTiles:   downloadedTiles.Load(),
			DownloadedBytes:   downloadedBytes.Load(),
			SkippedTiles:      skippedTiles.Load(),
			ZipEntriesWritten: writtenTiles.Load(),
			TotalTiles:        totalTiles,
			Error:             ctx.Err().Error(),
		})
		return nil, ctx.Err()
	}

	// Targeted second pass for any transient failed tiles
	if len(failedQueue) > 0 {
		for _, tc := range failedQueue {
			if ctx.Err() != nil {
				_ = zw.Close()
				cleanupZip()
				return nil, ctx.Err()
			}
			if rErr := processTile(tc, false); rErr != nil {
				_ = zw.Close()
				cleanupZip()
				setBaseLayerExportProgress(BaseLayerExportProgress{
					ExportID:          req.ExportID,
					Status:            "failed",
					CurrentZoom:       tc.z,
					CompletedTiles:    completed.Load(),
					RemainingTiles:    totalTiles - completed.Load(),
					CachedHits:        cachedHits.Load(),
					DownloadedTiles:   downloadedTiles.Load(),
					DownloadedBytes:   downloadedBytes.Load(),
					SkippedTiles:      skippedTiles.Load(),
					FailedTiles:       int64(len(failedQueue)),
					RetryCount:        retryCount.Load(),
					ZipEntriesWritten: writtenTiles.Load(),
					TotalTiles:        totalTiles,
					Error:             rErr.Error(),
				})
				return nil, rErr
			}
		}
	}

	if writtenTiles.Load() == 0 {
		_ = zw.Close()
		cleanupZip()
		return nil, fmt.Errorf("%w: all %d tiles in the selected bounds were empty or transparent", models.ErrInvalidBaseLayerRequest, totalTiles)
	}

	downloadDuration := time.Since(downloadStart)
	zipStart := time.Now()

	avgLat, mLat, mConc, wLat, wConc, sLat, sConc := collectProfileMetrics()

	setBaseLayerExportProgress(BaseLayerExportProgress{
		ExportID:          req.ExportID,
		Status:            "packaging",
		SourceMode:        profile.mode,
		CurrentZoom:       maxZoom,
		CompletedTiles:    totalTiles,
		RemainingTiles:    0,
		CachedHits:        cachedHits.Load(),
		DownloadedTiles:   downloadedTiles.Load(),
		DownloadedBytes:   downloadedBytes.Load(),
		SkippedTiles:      skippedTiles.Load(),
		RetryCount:        retryCount.Load(),
		ZipEntriesWritten: writtenTiles.Load(),
		ZipBytesWritten:   zipBytesWritten.Load(),
		AvgLatencyMs:      avgLat,
		MapplsLatencyMs:   mLat,
		MapplsConcurrency: mConc,
		WMSLatencyMs:      wLat,
		WMSConcurrency:    wConc,
		SGILatencyMs:      sLat,
		SGIConcurrency:    sConc,
		TotalTiles:        totalTiles,
		Percent:           97,
	})

	stats := map[string]interface{}{
		"total_tiles":          totalTiles,
		"written_tiles":        writtenTiles.Load(),
		"cached_hits":          cachedHits.Load(),
		"downloaded_tiles":     downloadedTiles.Load(),
		"skipped_empty_tiles":  skippedTiles.Load(),
		"retry_count":          retryCount.Load(),
		"workers":              workers,
		"zoom_range":           fmt.Sprintf("%d-%d", minZoom, maxZoom),
		"download_duration_ms": downloadDuration.Milliseconds(),
		"elapsed_ms":           time.Since(start).Milliseconds(),
	}
	if isXtraMap {
		idxBytes, idxErr := BuildDXCacheIndex(xtraIndexEntries, xtraWrittenSizes)
		if idxErr != nil {
			_ = zw.Close()
			cleanupZip()
			return nil, idxErr
		}
		iw, iwErr := zw.CreateHeader(&zip.FileHeader{
			Name:     xtraPrefix + "/" + xtraMapIndexFilename,
			Method:   zip.Deflate,
			Modified: time.Now().UTC(),
		})
		if iwErr == nil {
			_, iwErr = iw.Write(idxBytes)
		}
		if iwErr != nil {
			_ = zw.Close()
			cleanupZip()
			return nil, iwErr
		}
	} else {
		if err := writeBaseLayerPackageFiles(zw, bl, bounds, minZoom, maxZoom, stats); err != nil {
			_ = zw.Close()
			cleanupZip()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		cleanupZip()
		return nil, err
	}
	if err := outZipFile.Close(); err != nil {
		_ = os.Remove(outZipPath)
		return nil, err
	}
	zipDuration := time.Since(zipStart)

	if isXtraMap {
		if _, valErr := ValidateXtraMapCacheZIP(outZipPath, xtraPrefix); valErr != nil {
			_ = os.Remove(outZipPath)
			return nil, fmt.Errorf("xtramapcache export validation failed: %w", valErr)
		}
	} else if _, valErr := ValidateExport(outZipPath, "custom_local_tiles", ""); valErr != nil {
		_ = os.Remove(outZipPath)
		return nil, fmt.Errorf("base layer export validation failed: %w", valErr)
	}

	var zipSize int64
	if st, sErr := os.Stat(outZipPath); sErr == nil {
		zipSize = st.Size()
	}

	filename := strings.TrimSpace(req.OutputName)
	if filename == "" {
		if isXtraMap {
			filename = xtraPrefix + "_xtramapcache.zip"
		} else {
			filename = "Custom_Base_Layer.zip"
		}
	}

	saveExportJobState(jobPath, exportJobState{
		BaseLayerID:    bl.ID,
		MinZoom:        minZoom,
		MaxZoom:        maxZoom,
		Bounds:         bounds,
		TotalTiles:     totalTiles,
		CompletedTiles: completed.Load(),
		SkippedTiles:   skippedTiles.Load(),
		Status:         "completed",
		UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
	})

	setBaseLayerExportProgress(BaseLayerExportProgress{
		ExportID:          req.ExportID,
		Status:            "completed",
		SourceMode:        profile.mode,
		CurrentZoom:       maxZoom,
		CompletedTiles:    totalTiles,
		RemainingTiles:    0,
		CachedHits:        cachedHits.Load(),
		DownloadedTiles:   downloadedTiles.Load(),
		DownloadedBytes:   downloadedBytes.Load(),
		SkippedTiles:      skippedTiles.Load(),
		RetryCount:        retryCount.Load(),
		ZipEntriesWritten: writtenTiles.Load(),
		ZipBytesWritten:   zipSize,
		AvgLatencyMs:      avgLat,
		MapplsLatencyMs:   mLat,
		MapplsConcurrency: mConc,
		WMSLatencyMs:      wLat,
		WMSConcurrency:    wConc,
		SGILatencyMs:      sLat,
		SGIConcurrency:    sConc,
		TotalTiles:        totalTiles,
		Percent:           100,
	})

	log.Printf(
		"[BASE_LAYER_EXPORT] id=%s mode=%s workers=%d total=%d cached=%d downloaded=%d skipped=%d retries=%d avg_lat_ms=%.1f download_ms=%d zip_ms=%d zip_bytes=%d peak_heap_bytes=%d",
		bl.ID, profile.mode, workers, totalTiles, cachedHits.Load(), downloadedTiles.Load(), skippedTiles.Load(),
		retryCount.Load(), avgLat, downloadDuration.Milliseconds(), zipDuration.Milliseconds(), zipSize, peakAlloc.Load(),
	)

	return &BaseLayerExportResult{
		ZipPath:            outZipPath,
		Filename:           filename,
		BaseLayerID:        bl.ID,
		BaseLayerName:      bl.Name,
		Provider:           bl.Provider,
		SourceMode:         profile.mode,
		MinZoom:            minZoom,
		MaxZoom:            maxZoom,
		Bounds:             bounds,
		Workers:            workers,
		TotalTiles:         totalTiles,
		CompletedTiles:     completed.Load(),
		CachedHits:         cachedHits.Load(),
		DownloadedTiles:    downloadedTiles.Load(),
		SkippedTiles:       skippedTiles.Load(),
		RetryCount:         retryCount.Load(),
		ZipEntriesWritten:  writtenTiles.Load(),
		AvgLatencyMs:       avgLat,
		MapplsLatencyMs:    mLat,
		WMSLatencyMs:       wLat,
		SGILatencyMs:       sLat,
		DownloadDurationMs: downloadDuration.Milliseconds(),
		ZipDurationMs:      zipDuration.Milliseconds(),
		ZipSizeBytes:       zipSize,
		PeakAllocBytes:     peakAlloc.Load(),
		ElapsedMs:          time.Since(start).Milliseconds(),
	}, nil
}

func parseRetryAfterHeader(val string, attempt int) time.Duration {
	trimmed := strings.TrimSpace(val)
	if secs, err := strconv.Atoi(trimmed); err == nil && secs > 0 {
		if secs > 15 {
			secs = 15
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(trimmed); err == nil {
		d := time.Until(t)
		if d > 0 && d <= 15*time.Second {
			return d
		}
	}
	return backoffWithJitter(attempt)
}

func backoffWithJitter(attempt int) time.Duration {
	base := 150 * time.Millisecond * time.Duration(1<<uint(attempt))
	jitter := time.Duration(rand.Intn(120)) * time.Millisecond
	return base + jitter
}

func fetchWMTSTileWithRetry(ctx context.Context, tileTemplate string, tc xyzTileCoord, limiter *adaptiveProviderLimiter, retryingReqs *atomic.Int64, failures *exportFailureTracker) ([]byte, int64, error) {
	zStr := strconv.Itoa(tc.z)
	if tc.z < 10 && strings.Contains(tileTemplate, "tiles_webmercator") {
		zStr = fmt.Sprintf("%02d", tc.z)
	}
	reqURL := strings.NewReplacer(
		"{z}", zStr,
		"{x}", strconv.Itoa(tc.x),
		"{y}", strconv.Itoa(tc.y),
	).Replace(tileTemplate)

	var lastErr error
	var retries int64
	for attempt := 0; attempt < baseLayerExportMaxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, retries, ctx.Err()
		}
		if attempt > 0 {
			retries++
		}
		if limiter != nil {
			if err := limiter.Acquire(ctx); err != nil {
				return nil, retries, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			if limiter != nil {
				limiter.Release(0, 0, err, true)
			}
			failures.record(tc, reqURL, "url", 0, 0, nil, nil, err)
			return nil, retries, permanentTileError{err: err}
		}
		t0 := time.Now()
		resp, err := sgiWMTSHTTPClient.Do(req)
		lat := time.Since(t0)
		if err != nil {
			phase, permanent := classifyTileFetchError(err, 0)
			if limiter != nil {
				limiter.Release(lat, 0, err, permanent)
			}
			failures.record(tc, reqURL, phase, 0, lat, nil, nil, err)
			if permanent {
				return nil, retries, permanentTileError{err: fmt.Errorf("%s error: %w", phase, err)}
			}
			lastErr = err
			if retryingReqs != nil {
				retryingReqs.Add(1)
			}
			select {
			case <-ctx.Done():
				if retryingReqs != nil {
					retryingReqs.Add(-1)
				}
				return nil, retries, ctx.Err()
			case <-time.After(backoffWithJitter(attempt)):
			}
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			phase, _ := classifyTileFetchError(nil, resp.StatusCode)
			if limiter != nil {
				limiter.Release(lat, resp.StatusCode, nil, false)
			}
			lastErr = fmt.Errorf("wmts returned HTTP %d", resp.StatusCode)
			failures.record(tc, reqURL, phase, resp.StatusCode, lat, resp.Header, body, lastErr)
			wait := parseRetryAfterHeader(resp.Header.Get("Retry-After"), attempt)
			if retryingReqs != nil {
				retryingReqs.Add(1)
			}
			select {
			case <-ctx.Done():
				if retryingReqs != nil {
					retryingReqs.Add(-1)
				}
				return nil, retries, ctx.Err()
			case <-time.After(wait):
			}
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			continue
		}
		if resp.StatusCode == http.StatusNoContent {
			if limiter != nil {
				limiter.Release(lat, resp.StatusCode, nil, false)
			}
			return nil, retries, nil
		}
		if resp.StatusCode != http.StatusOK {
			phase, permanent := classifyTileFetchError(nil, resp.StatusCode)
			if limiter != nil {
				limiter.Release(lat, resp.StatusCode, nil, permanent)
			}
			httpErr := fmt.Errorf("wmts returned HTTP %d", resp.StatusCode)
			failures.record(tc, reqURL, phase, resp.StatusCode, lat, resp.Header, body, httpErr)
			if permanent {
				return nil, retries, permanentTileError{err: httpErr}
			}
			return nil, retries, httpErr
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if ct != "" && !strings.HasPrefix(ct, "image/") {
			if limiter != nil {
				limiter.Release(lat, resp.StatusCode, nil, true)
			}
			imgErr := fmt.Errorf("invalid wmts image response (content-type=%q, bytes=%d)", ct, len(body))
			failures.record(tc, reqURL, "invalid_image", resp.StatusCode, lat, resp.Header, body, imgErr)
			return nil, retries, permanentTileError{err: imgErr}
		}
		if len(body) == 0 {
			// Sparse WMTS tile outside data coverage (HTTP 200 image/png with 0 bytes): treat as empty tile, not fatal error.
			if limiter != nil {
				limiter.Release(lat, resp.StatusCode, nil, false)
			}
			return nil, retries, nil
		}
		if !isValidPNGSignature(body) {
			if limiter != nil {
				limiter.Release(lat, resp.StatusCode, nil, true)
			}
			imgErr := fmt.Errorf("invalid wmts PNG signature (content-type=%q, bytes=%d)", ct, len(body))
			failures.record(tc, reqURL, "invalid_image", resp.StatusCode, lat, resp.Header, body, imgErr)
			return nil, retries, permanentTileError{err: imgErr}
		}
		if limiter != nil {
			limiter.Release(lat, resp.StatusCode, nil, false)
		}
		return body, retries, nil
	}
	if lastErr == nil {
		lastErr = errors.New("wmts tile fetch failed")
	}
	return nil, retries, lastErr
}

func renderCompositeBaseLayerTile(ctx context.Context, tc xyzTileCoord, includeMappls, includeUjjainWMS, useCache bool, profile *exportSourceProfile) ([]byte, int64, error) {
	var totalRetries atomic.Int64
	var mapplsBytes []byte
	var wmsBytes []byte
	var mapplsErr error
	var wmsErr error

	var mapplsLim, wmsLim *adaptiveProviderLimiter
	var retCounter *atomic.Int64
	var failTracker *exportFailureTracker
	if profile != nil {
		mapplsLim = profile.mapplsLimiter
		wmsLim = profile.wmsLimiter
		retCounter = profile.retryingReqs
		failTracker = profile.failures
	}

	fetchMappls := func() {
		if !includeMappls {
			return
		}
		if profile == nil || !profile.useOSMFallback.Load() {
			mapplsCachePath := baseLayerCachedTilePath("mappls-basemap", tc.z, tc.x, tc.y)
			if useCache {
				if raw, err := os.ReadFile(mapplsCachePath); err == nil && isValidPNGSignature(raw) {
					mapplsBytes = raw
					return
				}
			}
			raw, retries, err := fetchMapplsStillTileWithRetry(ctx, tc, mapplsLim, retCounter, failTracker)
			totalRetries.Add(retries)
			if err == nil {
				_ = writeFileAtomic(mapplsCachePath, raw)
				mapplsBytes = raw
				return
			}
			if !errors.Is(err, errMapplsAccessDenied) || osmFallbackTileURL == "" {
				mapplsErr = fmt.Errorf("mappls basemap: %w", err)
				return
			}
			if profile != nil {
				if !profile.useOSMFallback.Swap(true) {
					log.Printf("[BASE_LAYER_OSM_FALLBACK] Mappls still_image returned 401/403; using OSM raster basemap fallback + Ujjain CCTV WMS")
				}
			}
		}

		osmCachePath := baseLayerCachedTilePath("osm-basemap", tc.z, tc.x, tc.y)
		if useCache {
			if raw, err := os.ReadFile(osmCachePath); err == nil && isValidPNGSignature(raw) {
				mapplsBytes = raw
				return
			}
		}
		raw, retries, err := fetchOSMRasterTileWithRetry(ctx, tc, mapplsLim, retCounter, failTracker)
		totalRetries.Add(retries)
		if err != nil {
			mapplsErr = fmt.Errorf("osm basemap fallback: %w", err)
			return
		}
		_ = writeFileAtomic(osmCachePath, raw)
		mapplsBytes = raw
	}

	fetchWMS := func() {
		if !includeUjjainWMS {
			return
		}
		wmsCachePath := baseLayerCachedTilePath("ujjain-wms", tc.z, tc.x, tc.y)
		if useCache {
			if raw, err := os.ReadFile(wmsCachePath); err == nil && isValidPNGSignature(raw) {
				wmsBytes = raw
				return
			}
		}
		minX, minY, maxX, maxY := tileXYZBounds3857(tc.z, tc.x, tc.y)
		bbox := fmt.Sprintf("%.6f,%.6f,%.6f,%.6f", minX, minY, maxX, maxY)
		raw, retries, err := fetchUjjainWMSTileWithRetry(ctx, tc, bbox, wmsLim, retCounter, failTracker)
		totalRetries.Add(retries)
		if err != nil {
			wmsErr = fmt.Errorf("ujjain wms: %w", err)
			return
		}
		_ = writeFileAtomic(wmsCachePath, raw)
		wmsBytes = raw
	}

	// Fetch Mappls and Ujjain WMS in parallel when both are needed
	if includeMappls && includeUjjainWMS {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			fetchMappls()
		}()
		go func() {
			defer wg.Done()
			fetchWMS()
		}()
		wg.Wait()
	} else {
		fetchMappls()
		fetchWMS()
	}

	if mapplsErr != nil {
		return nil, totalRetries.Load(), mapplsErr
	}
	if wmsErr != nil {
		return nil, totalRetries.Load(), wmsErr
	}

	// Optimisation H: avoid decoding/re-encoding when only one source is needed
	if includeMappls && !includeUjjainWMS {
		return mapplsBytes, totalRetries.Load(), nil
	}
	if !includeMappls && includeUjjainWMS {
		return wmsBytes, totalRetries.Load(), nil
	}

	// Single-decode check: decode WMS once; if fully transparent, return Mappls PNG bytes untouched
	wmsImg, err := decodeAndResizeTile(wmsBytes, baseLayerExportTileSize, baseLayerExportTileSize)
	if err != nil {
		return nil, totalRetries.Load(), fmt.Errorf("ujjain wms decode: %w", err)
	}
	if isImageTransparent(wmsImg) {
		return mapplsBytes, totalRetries.Load(), nil
	}

	canvas := image.NewRGBA(image.Rect(0, 0, baseLayerExportTileSize, baseLayerExportTileSize))
	baseImg, err := decodeAndResizeTile(mapplsBytes, baseLayerExportTileSize, baseLayerExportTileSize)
	if err != nil {
		return nil, totalRetries.Load(), fmt.Errorf("mappls decode: %w", err)
	}
	draw.Draw(canvas, canvas.Bounds(), baseImg, image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), wmsImg, image.Point{}, draw.Over)

	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&out, canvas); err != nil {
		return nil, totalRetries.Load(), err
	}
	return out.Bytes(), totalRetries.Load(), nil
}

func fetchMapplsStillTileWithRetry(ctx context.Context, tc xyzTileCoord, limiter *adaptiveProviderLimiter, retryingReqs *atomic.Int64, failures *exportFailureTracker) ([]byte, int64, error) {
	lon, lat := tileXYZCenterLonLat(tc.z, tc.x, tc.y)
	var lastErr error
	var retries int64
	needRefresh := false
	staticKey := strings.TrimSpace(os.Getenv("VITE_MAPPLS_STATIC_KEY"))
	useStaticKey := staticKey != ""
	for attempt := 0; attempt < baseLayerExportMaxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, retries, ctx.Err()
		}
		if attempt > 0 {
			retries++
		}
		var authKey string
		if useStaticKey {
			authKey = staticKey
		} else {
			tok, err := defaultMapplsAuth.getAccessToken(ctx, needRefresh)
			needRefresh = false
			if err != nil {
				lastErr = err
				continue
			}
			authKey = tok
		}
		if limiter != nil {
			if err := limiter.Acquire(ctx); err != nil {
				return nil, retries, err
			}
		}
		reqURL := fmt.Sprintf(
			"%s/advancedmaps/v1/%s/still_image?center=%.6f,%.6f&zoom=%d&size=%dx%d",
			strings.TrimRight(mapplsStillBaseURL, "/"), url.PathEscape(authKey), lat, lon, tc.z, baseLayerExportTileSize, baseLayerExportTileSize,
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			if limiter != nil {
				limiter.Release(0, 0, err, true)
			}
			failures.record(tc, reqURL, "url", 0, 0, nil, nil, err)
			return nil, retries, permanentTileError{err: err}
		}
		t0 := time.Now()
		resp, err := mapplsTileHTTPClient.Do(req)
		latDur := time.Since(t0)
		if err != nil {
			phase, permanent := classifyTileFetchError(err, 0)
			if limiter != nil {
				limiter.Release(latDur, 0, err, permanent)
			}
			failures.record(tc, reqURL, phase, 0, latDur, nil, nil, err)
			if permanent {
				return nil, retries, permanentTileError{err: fmt.Errorf("%s error: %w", phase, err)}
			}
			lastErr = err
			if retryingReqs != nil {
				retryingReqs.Add(1)
			}
			select {
			case <-ctx.Done():
				if retryingReqs != nil {
					retryingReqs.Add(-1)
				}
				return nil, retries, ctx.Err()
			case <-time.After(backoffWithJitter(attempt)):
			}
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()

		if (resp.StatusCode == http.StatusUnauthorized || (useStaticKey && resp.StatusCode == http.StatusForbidden)) && attempt == 0 {
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, false)
			}
			lastErr = fmt.Errorf("mappls returned HTTP %d", resp.StatusCode)
			if useStaticKey {
				useStaticKey = false
			} else {
				needRefresh = true
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			phase, _ := classifyTileFetchError(nil, resp.StatusCode)
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, false)
			}
			lastErr = fmt.Errorf("mappls returned HTTP %d", resp.StatusCode)
			failures.record(tc, reqURL, phase, resp.StatusCode, latDur, resp.Header, body, lastErr)
			wait := parseRetryAfterHeader(resp.Header.Get("Retry-After"), attempt)
			if retryingReqs != nil {
				retryingReqs.Add(1)
			}
			select {
			case <-ctx.Done():
				if retryingReqs != nil {
					retryingReqs.Add(-1)
				}
				return nil, retries, ctx.Err()
			case <-time.After(wait):
			}
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			phase, permanent := classifyTileFetchError(nil, resp.StatusCode)
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, permanent)
			}
			httpErr := fmt.Errorf("mappls returned HTTP %d", resp.StatusCode)
			failures.record(tc, reqURL, phase, resp.StatusCode, latDur, resp.Header, body, httpErr)
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				return nil, retries, permanentTileError{err: fmt.Errorf("%w: %v", errMapplsAccessDenied, httpErr)}
			}
			if permanent {
				return nil, retries, permanentTileError{err: httpErr}
			}
			return nil, retries, httpErr
		}
		ct := strings.ToLower(resp.Header.Get("Content-Type"))
		if (ct != "" && !strings.HasPrefix(ct, "image/")) || !isValidPNGSignature(body) {
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, true)
			}
			imgErr := fmt.Errorf("invalid mappls image response (content-type=%q, bytes=%d)", ct, len(body))
			failures.record(tc, reqURL, "invalid_image", resp.StatusCode, latDur, resp.Header, body, imgErr)
			return nil, retries, permanentTileError{err: imgErr}
		}
		if limiter != nil {
			limiter.Release(latDur, resp.StatusCode, nil, false)
		}
		return body, retries, nil
	}
	if lastErr == nil {
		lastErr = errors.New("mappls tile fetch failed")
	}
	return nil, retries, lastErr
}

func fetchOSMRasterTileWithRetry(ctx context.Context, tc xyzTileCoord, limiter *adaptiveProviderLimiter, retryingReqs *atomic.Int64, failures *exportFailureTracker) ([]byte, int64, error) {
	fetchZ, fetchX, fetchY := tc.z, tc.x, tc.y
	if fetchZ > 19 {
		shift := uint(fetchZ - 19)
		fetchZ = 19
		fetchX = tc.x >> shift
		fetchY = tc.y >> shift
	}
	reqURL := strings.NewReplacer(
		"{z}", strconv.Itoa(fetchZ),
		"{x}", strconv.Itoa(fetchX),
		"{y}", strconv.Itoa(fetchY),
	).Replace(osmFallbackTileURL)

	var lastErr error
	var retries int64
	for attempt := 0; attempt < baseLayerExportMaxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, retries, ctx.Err()
		}
		if attempt > 0 {
			retries++
		}
		if limiter != nil {
			if err := limiter.Acquire(ctx); err != nil {
				return nil, retries, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			if limiter != nil {
				limiter.Release(0, 0, err, true)
			}
			failures.record(tc, reqURL, "url", 0, 0, nil, nil, err)
			return nil, retries, permanentTileError{err: err}
		}
		req.Header.Set("User-Agent", "VeracityMaps/1.0 (+https://github.com/malikharman0823/veracity-maps)")
		t0 := time.Now()
		resp, err := sgiWMTSHTTPClient.Do(req)
		latDur := time.Since(t0)
		if err != nil {
			phase, permanent := classifyTileFetchError(err, 0)
			if limiter != nil {
				limiter.Release(latDur, 0, err, permanent)
			}
			failures.record(tc, reqURL, phase, 0, latDur, nil, nil, err)
			if permanent {
				return nil, retries, permanentTileError{err: fmt.Errorf("%s error: %w", phase, err)}
			}
			lastErr = err
			if retryingReqs != nil {
				retryingReqs.Add(1)
			}
			select {
			case <-ctx.Done():
				if retryingReqs != nil {
					retryingReqs.Add(-1)
				}
				return nil, retries, ctx.Err()
			case <-time.After(backoffWithJitter(attempt)):
			}
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			phase, _ := classifyTileFetchError(nil, resp.StatusCode)
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, false)
			}
			lastErr = fmt.Errorf("osm returned HTTP %d", resp.StatusCode)
			failures.record(tc, reqURL, phase, resp.StatusCode, latDur, resp.Header, body, lastErr)
			wait := parseRetryAfterHeader(resp.Header.Get("Retry-After"), attempt)
			if retryingReqs != nil {
				retryingReqs.Add(1)
			}
			select {
			case <-ctx.Done():
				if retryingReqs != nil {
					retryingReqs.Add(-1)
				}
				return nil, retries, ctx.Err()
			case <-time.After(wait):
			}
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			phase, permanent := classifyTileFetchError(nil, resp.StatusCode)
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, permanent)
			}
			httpErr := fmt.Errorf("osm returned HTTP %d", resp.StatusCode)
			failures.record(tc, reqURL, phase, resp.StatusCode, latDur, resp.Header, body, httpErr)
			if permanent {
				return nil, retries, permanentTileError{err: httpErr}
			}
			return nil, retries, httpErr
		}
		if !isValidPNGSignature(body) {
			if limiter != nil {
				limiter.Release(latDur, resp.StatusCode, nil, true)
			}
			imgErr := fmt.Errorf("invalid osm PNG response (bytes=%d)", len(body))
			failures.record(tc, reqURL, "invalid_image", resp.StatusCode, latDur, resp.Header, body, imgErr)
			return nil, retries, permanentTileError{err: imgErr}
		}
		if limiter != nil {
			limiter.Release(latDur, resp.StatusCode, nil, false)
		}

		// If requested zoom > 19, crop and upscale the exact sub-quadrant from z=19.
		if tc.z > 19 {
			srcImg, decErr := png.Decode(bytes.NewReader(body))
			if decErr == nil {
				scale := 1 << uint(tc.z-19)
				subX := tc.x % scale
				subY := tc.y % scale
				b := srcImg.Bounds()
				subW := b.Dx() / scale
				subH := b.Dy() / scale
				if subW > 0 && subH > 0 {
					dst := image.NewRGBA(image.Rect(0, 0, baseLayerExportTileSize, baseLayerExportTileSize))
					x0 := b.Min.X + subX*subW
					y0 := b.Min.Y + subY*subH
					for y := 0; y < baseLayerExportTileSize; y++ {
						sy := y0 + (y*subH)/baseLayerExportTileSize
						for x := 0; x < baseLayerExportTileSize; x++ {
							sx := x0 + (x*subW)/baseLayerExportTileSize
							dst.Set(x, y, srcImg.At(sx, sy))
						}
					}
					var out bytes.Buffer
					if encErr := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, dst); encErr == nil {
						return out.Bytes(), retries, nil
					}
				}
			}
		}
		return body, retries, nil
	}
	if lastErr == nil {
		lastErr = errors.New("osm tile fetch failed")
	}
	return nil, retries, lastErr
}

func fetchUjjainWMSTileWithRetry(ctx context.Context, tc xyzTileCoord, bbox string, limiter *adaptiveProviderLimiter, retryingReqs *atomic.Int64, failures *exportFailureTracker) ([]byte, int64, error) {
	var lastErr error
	var retries int64
	for attempt := 0; attempt < baseLayerExportMaxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, retries, ctx.Err()
		}
		if attempt > 0 {
			retries++
		}
		if limiter != nil {
			if err := limiter.Acquire(ctx); err != nil {
				return nil, retries, err
			}
		}
		t0 := time.Now()
		body, status, err := FetchUjjainWMSTile(ctx, bbox, baseLayerExportTileSize, baseLayerExportTileSize, "EPSG:3857")
		latDur := time.Since(t0)
		if err == nil && status == http.StatusOK {
			if !isValidPNGSignature(body) {
				if limiter != nil {
					limiter.Release(latDur, status, nil, true)
				}
				imgErr := fmt.Errorf("invalid wms PNG response (bytes=%d)", len(body))
				failures.record(tc, "ujjain_wms", "invalid_image", status, latDur, nil, body, imgErr)
				return nil, retries, permanentTileError{err: imgErr}
			}
			if limiter != nil {
				limiter.Release(latDur, status, nil, false)
			}
			return body, retries, nil
		}
		phase, permanent := classifyTileFetchError(err, status)
		if limiter != nil {
			limiter.Release(latDur, status, err, permanent)
		}
		failures.record(tc, "ujjain_wms", phase, status, latDur, nil, body, err)
		lastErr = err
		if permanent {
			return nil, retries, permanentTileError{err: err}
		}
		if retryingReqs != nil {
			retryingReqs.Add(1)
		}
		select {
		case <-ctx.Done():
			if retryingReqs != nil {
				retryingReqs.Add(-1)
			}
			return nil, retries, ctx.Err()
		case <-time.After(backoffWithJitter(attempt)):
		}
		if retryingReqs != nil {
			retryingReqs.Add(-1)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("wms tile fetch failed")
	}
	return nil, retries, lastErr
}

func decodeAndResizeTile(raw []byte, targetW, targetH int) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	if b.Dx() == targetW && b.Dy() == targetH {
		return img, nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	srcW := b.Dx()
	srcH := b.Dy()
	for y := 0; y < targetH; y++ {
		sy := b.Min.Y + (y*srcH)/targetH
		for x := 0; x < targetW; x++ {
			sx := b.Min.X + (x*srcW)/targetW
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	return dst, nil
}

func writeBaseLayerPackageFiles(
	zw *zip.Writer,
	bl *models.BaseLayer,
	bounds []float64,
	minZoom, maxZoom int,
	stats map[string]interface{},
) error {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	centerLon := (west + east) / 2.0
	centerLat := (south + north) / 2.0
	initialZoom := minZoom
	if maxZoom >= 12 && minZoom <= 12 {
		initialZoom = 12
	}

	attribution := "© Veracity Maps"
	if strings.EqualFold(bl.Provider, "mappls") || bl.ID == models.BaseLayerIDMappls || bl.ID == models.BaseLayerIDMapplsUjjainCCTV {
		attribution = "© Mappls (MapmyIndia)"
		if bl.ID == models.BaseLayerIDMapplsUjjainCCTV {
			attribution = "© Mappls (MapmyIndia) • Ujjain CCTV GIS"
		}
	} else if strings.EqualFold(bl.Provider, "SGI GIS") || bl.ID == models.BaseLayerIDUSCLKumbhMela {
		attribution = "© SGI GIS"
	}

	metaDoc := map[string]interface{}{
		"name":              bl.Name,
		"base_layer_name":   bl.Name,
		"base_layer_id":     bl.ID,
		"provider":          bl.Provider,
		"source_layers":     bl.Layers,
		"version":           "1.1.0",
		"description":       bl.Description,
		"type":              "overlay",
		"format":            "png",
		"tile_format":       "png",
		"tile_scheme":       "xyz",
		"tile_size":         baseLayerExportTileSize,
		"minzoom":           strconv.Itoa(minZoom),
		"maxzoom":           strconv.Itoa(maxZoom),
		"min_zoom":          minZoom,
		"max_zoom":          maxZoom,
		"initial_zoom":      initialZoom,
		"center":            []float64{centerLon, centerLat},
		"scale":             "1.000000",
		"profile":           "mercator",
		"bounds":            []float64{west, south, east, north},
		"crs":               "EPSG:3857",
		"attribution":       attribution,
		"created_at":        time.Now().UTC().Format(time.RFC3339),
		"export_statistics": stats,
	}
	metaBytes, err := json.MarshalIndent(metaDoc, "", "  ")
	if err != nil {
		return err
	}
	if err := addBytesToZipWriter(zw, "metadata.json", metaBytes); err != nil {
		return err
	}

	xmlStr := buildBaseLayerTileMapResourceXML(bl.Name, bounds, minZoom, maxZoom)
	if err := addBytesToZipWriter(zw, "tilemapresource.xml", []byte(xmlStr)); err != nil {
		return err
	}

	offlineHTML := buildOfflineBaseLayerViewerHTML(bl.Name, attribution, bounds, minZoom, maxZoom, initialZoom)
	if err := addBytesToZipWriter(zw, "leaflet.html", []byte(offlineHTML)); err != nil {
		return err
	}
	if err := addBytesToZipWriter(zw, "index.html", []byte(offlineHTML)); err != nil {
		return err
	}
	return nil
}

func addBytesToZipWriter(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func xmlEscapeBaseLayer(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func buildBaseLayerTileMapResourceXML(name string, bounds []float64, minZ, maxZ int) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	var tileSets strings.Builder
	for z := minZ; z <= maxZ; z++ {
		upp := baseLayerExportInitRes / math.Pow(2, float64(z))
		fmt.Fprintf(&tileSets, "    <TileSet href=\"%d\" units-per-pixel=\"%.10f\" order=\"%d\"/>\n", z, upp, z)
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<TileMap version="1.0.0" tilemapservice="http://tms.osgeo.org/1.0.0">
  <Title>%s</Title>
  <Abstract>Veracity Maps Offline Custom Base Layer</Abstract>
  <SRS>EPSG:3857</SRS>
  <BoundingBox minx="%.7f" miny="%.7f" maxx="%.7f" maxy="%.7f"/>
  <Origin x="%.7f" y="%.7f"/>
  <TileFormat width="256" height="256" mime-type="image/png" extension="png"/>
  <TileSets profile="global-mercator">
%s  </TileSets>
</TileMap>
`, xmlEscapeBaseLayer(name), west, south, east, north, west, south, tileSets.String())
}

// buildOfflineBaseLayerViewerHTML generates a strictly offline HTML viewer that loads only local {z}/{x}/{y}.png tiles
// and makes zero external requests to Mappls or upstream WMS/WMTS servers.
func buildOfflineBaseLayerViewerHTML(name, attribution string, bounds []float64, minZ, maxZ, initialZ int) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	centerLat := (south + north) / 2.0
	centerLon := (west + east) / 2.0
	safeTitle := xmlEscapeBaseLayer(name)
	safeAttr := xmlEscapeBaseLayer(attribution)
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <title>%s — Offline Base Layer</title>
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <style>
    html, body { width: 100%%; height: 100%%; margin: 0; padding: 0; background: #111317; color: #e5e7eb; font-family: system-ui, -apple-system, sans-serif; overflow: hidden; }
    #viewport { position: relative; width: 100%%; height: 100%%; cursor: grab; overflow: hidden; }
    #viewport:active { cursor: grabbing; }
    #tiles { position: absolute; inset: 0; transform-origin: 0 0; }
    #tiles img { position: absolute; width: 256px; height: 256px; user-select: none; -webkit-user-drag: none; }
    .hud { position: absolute; top: 12px; left: 12px; z-index: 10; background: rgba(17,19,23,0.88); border: 1px solid #2e323a; border-radius: 8px; padding: 8px 12px; font-size: 12px; }
    .controls { position: absolute; top: 12px; right: 12px; z-index: 10; display: flex; gap: 6px; }
    .controls button { background: rgba(17,19,23,0.88); color: #fff; border: 1px solid #2e323a; border-radius: 6px; padding: 6px 10px; font-weight: 700; cursor: pointer; }
    .attr { position: absolute; bottom: 8px; right: 12px; z-index: 10; font-size: 11px; background: rgba(0,0,0,0.65); padding: 3px 8px; border-radius: 4px; }
  </style>
</head>
<body>
  <div id="viewport">
    <div id="tiles"></div>
    <div class="hud"><strong id="title">%s</strong> &bull; <span id="zoomLabel">Zoom %d</span></div>
    <div class="controls">
      <button type="button" onclick="stepZoom(1)">+</button>
      <button type="button" onclick="stepZoom(-1)">-</button>
    </div>
    <div class="attr">%s</div>
  </div>
  <script>
    var MIN_Z = %d, MAX_Z = %d;
    var zoom = Math.max(MIN_Z, Math.min(MAX_Z, %d));
    var centerLon = %.7f, centerLat = %.7f;
    var vp = document.getElementById('viewport');
    var layer = document.getElementById('tiles');
    function lonToPx(lon, z) { return ((lon + 180) / 360) * 256 * Math.pow(2, z); }
    function latToPx(lat, z) {
      var r = Math.max(-85.05112878, Math.min(85.05112878, lat)) * Math.PI / 180;
      return ((1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2) * 256 * Math.pow(2, z);
    }
    function pxToLon(px, z) { return (px / (256 * Math.pow(2, z))) * 360 - 180; }
    function pxToLat(py, z) {
      var n = Math.PI - (2 * Math.PI * py) / (256 * Math.pow(2, z));
      return (180 / Math.PI) * Math.atan(0.5 * (Math.exp(n) - Math.exp(-n)));
    }
    function render() {
      var w = vp.clientWidth, h = vp.clientHeight;
      var cx = lonToPx(centerLon, zoom), cy = latToPx(centerLat, zoom);
      var left = cx - w / 2, top = cy - h / 2;
      var maxIdx = Math.pow(2, zoom) - 1;
      var x0 = Math.max(0, Math.floor(left / 256)), x1 = Math.min(maxIdx, Math.floor((left + w) / 256));
      var y0 = Math.max(0, Math.floor(top / 256)), y1 = Math.min(maxIdx, Math.floor((top + h) / 256));
      layer.innerHTML = '';
      for (var x = x0; x <= x1; x++) {
        for (var y = y0; y <= y1; y++) {
          var img = document.createElement('img');
          img.src = zoom + '/' + x + '/' + y + '.png';
          img.style.left = (x * 256 - left) + 'px';
          img.style.top = (y * 256 - top) + 'px';
          img.onerror = function() { this.style.display = 'none'; };
          layer.appendChild(img);
        }
      }
      document.getElementById('zoomLabel').textContent = 'Zoom ' + zoom;
    }
    function stepZoom(dz) {
      zoom = Math.max(MIN_Z, Math.min(MAX_Z, zoom + dz));
      render();
    }
    var dragging = false, sx = 0, sy = 0;
    vp.addEventListener('mousedown', function(e) { dragging = true; sx = e.clientX; sy = e.clientY; });
    window.addEventListener('mouseup', function() { dragging = false; });
    window.addEventListener('mousemove', function(e) {
      if (!dragging) return;
      var dx = e.clientX - sx, dy = e.clientY - sy;
      sx = e.clientX; sy = e.clientY;
      centerLon = pxToLon(lonToPx(centerLon, zoom) - dx, zoom);
      centerLat = pxToLat(latToPx(centerLat, zoom) - dy, zoom);
      render();
    });
    vp.addEventListener('wheel', function(e) { e.preventDefault(); stepZoom(e.deltaY < 0 ? 1 : -1); }, { passive: false });
    window.addEventListener('resize', render);
    render();
  </script>
</body>
</html>
`, safeTitle, safeTitle, initialZ, safeAttr, minZ, maxZ, initialZ, centerLon, centerLat)
}
