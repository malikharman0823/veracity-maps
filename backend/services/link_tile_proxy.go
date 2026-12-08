package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/models"
)

const linkTileMaxBytes = 8 << 20 // 8 MB max per tile response

// LinkSourceConfig holds the server-side upstream configuration and credentials for a registered
// or previewed link source. Credentials are never serialized into BaseLayer JSON or logged.
type LinkSourceConfig struct {
	RawURL            string
	SourceBaseLayerID string
	SourceType        string // "xyz" | "wmts" | "wms"
	LayerName         string
	TileMatrixSet     string
	Format            string
	CRS               string
	MinZoom           int
	MaxZoom           int
	Bounds            []float64
	Credentials       map[string]string
	ExpiresAt         time.Time // non-zero for temporary preview tokens
}

var linkConfigVault = struct {
	mu      sync.RWMutex
	configs map[string]LinkSourceConfig
}{
	configs: make(map[string]LinkSourceConfig),
}

func cloneCredentialsMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func credentialKeyNames(creds map[string]string) []string {
	if len(creds) == 0 {
		return nil
	}
	keys := make([]string, 0, len(creds))
	for k := range creds {
		keys = append(keys, k)
	}
	return keys
}

func newOpaqueToken(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func saveLinkConfig(key string, cfg LinkSourceConfig) {
	cfg.Credentials = cloneCredentialsMap(cfg.Credentials)
	if len(cfg.Bounds) > 0 {
		cfg.Bounds = append([]float64(nil), cfg.Bounds...)
	}
	linkConfigVault.mu.Lock()
	defer linkConfigVault.mu.Unlock()
	now := time.Now().UTC()
	for k, v := range linkConfigVault.configs {
		if !v.ExpiresAt.IsZero() && now.After(v.ExpiresAt) {
			delete(linkConfigVault.configs, k)
		}
	}
	linkConfigVault.configs[key] = cfg
}

func getLinkConfig(key string) (LinkSourceConfig, bool) {
	linkConfigVault.mu.RLock()
	cfg, ok := linkConfigVault.configs[key]
	linkConfigVault.mu.RUnlock()
	if !ok {
		return LinkSourceConfig{}, false
	}
	if !cfg.ExpiresAt.IsZero() && time.Now().UTC().After(cfg.ExpiresAt) {
		deleteLinkConfig(key)
		return LinkSourceConfig{}, false
	}
	cfg.Credentials = cloneCredentialsMap(cfg.Credentials)
	return cfg, true
}

func deleteLinkConfig(key string) {
	linkConfigVault.mu.Lock()
	delete(linkConfigVault.configs, key)
	linkConfigVault.mu.Unlock()
}

func buildUpstreamTileURL(cfg LinkSourceConfig, z, x, y int) (string, error) {
	resolvedURL, _, unresolved := resolveCredentialPlaceholders(cfg.RawURL, cfg.Credentials)
	if len(unresolved) > 0 {
		return "", fmt.Errorf("%w: unresolved credential variables: %s", models.ErrInvalidBaseLayerRequest, strings.Join(unresolved, ", "))
	}

	switch strings.ToLower(strings.TrimSpace(cfg.SourceType)) {
	case "xyz":
		tmsY := (1 << uint(z)) - 1 - y
		return strings.NewReplacer(
			"{s}", "a",
			"{z}", strconv.Itoa(z),
			"{x}", strconv.Itoa(x),
			"{y}", strconv.Itoa(y),
			"{-y}", strconv.Itoa(tmsY),
		).Replace(resolvedURL), nil

	case "wmts":
		lower := strings.ToLower(resolvedURL)
		matrixSet := strings.TrimSpace(cfg.TileMatrixSet)
		if matrixSet == "" {
			matrixSet = "GoogleMapsCompatible"
		}
		format := strings.TrimSpace(cfg.Format)
		if format == "" {
			format = "image/png"
		}
		if strings.Contains(lower, "{z}") && strings.Contains(lower, "{x}") && strings.Contains(lower, "{y}") {
			return strings.NewReplacer(
				"{z}", strconv.Itoa(z),
				"{x}", strconv.Itoa(x),
				"{y}", strconv.Itoa(y),
			).Replace(resolvedURL), nil
		}
		if strings.Contains(lower, "{tilematrix}") && strings.Contains(lower, "{tilerow}") && strings.Contains(lower, "{tilecol}") {
			return strings.NewReplacer(
				"{TileMatrix}", strconv.Itoa(z),
				"{tilematrix}", strconv.Itoa(z),
				"{TileRow}", strconv.Itoa(y),
				"{tilerow}", strconv.Itoa(y),
				"{TileCol}", strconv.Itoa(x),
				"{tilecol}", strconv.Itoa(x),
				"{TileMatrixSet}", url.QueryEscape(matrixSet),
				"{tilematrixset}", url.QueryEscape(matrixSet),
				"{Layer}", url.QueryEscape(cfg.LayerName),
				"{layer}", url.QueryEscape(cfg.LayerName),
				"{Format}", url.QueryEscape(format),
				"{format}", url.QueryEscape(format),
				"{Style}", "default",
				"{style}", "default",
			).Replace(resolvedURL), nil
		}
		u, err := url.Parse(resolvedURL)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("SERVICE", "WMTS")
		q.Set("REQUEST", "GetTile")
		if q.Get("VERSION") == "" {
			q.Set("VERSION", "1.0.0")
		}
		if cfg.LayerName != "" {
			q.Set("LAYER", cfg.LayerName)
		}
		if q.Get("STYLE") == "" {
			q.Set("STYLE", "default")
		}
		q.Set("TILEMATRIXSET", matrixSet)
		q.Set("TILEMATRIX", strconv.Itoa(z))
		q.Set("TILEROW", strconv.Itoa(y))
		q.Set("TILECOL", strconv.Itoa(x))
		q.Set("FORMAT", format)
		u.RawQuery = q.Encode()
		return u.String(), nil

	case "wms":
		bounds := gis.TileToLatLngBounds(x, y, z) // [west, south, east, north]
		crs := strings.ToUpper(strings.TrimSpace(cfg.CRS))
		if crs == "" {
			crs = "EPSG:3857"
		}
		format := strings.TrimSpace(cfg.Format)
		if format == "" {
			format = "image/png"
		}
		var bboxStr string
		if crs == "EPSG:4326" {
			bboxStr = fmt.Sprintf("%.8f,%.8f,%.8f,%.8f", bounds[0], bounds[1], bounds[2], bounds[3])
		} else {
			crs = "EPSG:3857"
			minX, minY := lonLatTo3857(bounds[0], bounds[1])
			maxX, maxY := lonLatTo3857(bounds[2], bounds[3])
			bboxStr = fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", minX, minY, maxX, maxY)
		}
		if strings.Contains(strings.ToLower(resolvedURL), "{bbox-epsg-3857}") {
			return strings.NewReplacer(
				"{bbox-epsg-3857}", bboxStr,
				"{width}", "256",
				"{height}", "256",
			).Replace(resolvedURL), nil
		}
		u, err := url.Parse(resolvedURL)
		if err != nil {
			return "", err
		}
		q := u.Query()
		for k := range q {
			lk := strings.ToLower(k)
			if lk == "service" || lk == "request" || lk == "bbox" || lk == "width" || lk == "height" || lk == "srs" || lk == "crs" {
				q.Del(k)
			}
		}
		q.Set("SERVICE", "WMS")
		q.Set("REQUEST", "GetMap")
		ver := q.Get("VERSION")
		if ver == "" {
			ver = q.Get("version")
		}
		if ver == "" {
			ver = "1.1.1"
		}
		q.Set("VERSION", ver)
		if cfg.LayerName != "" {
			q.Set("LAYERS", cfg.LayerName)
		}
		if q.Get("STYLES") == "" {
			q.Set("STYLES", "")
		}
		if strings.HasPrefix(ver, "1.3") {
			q.Set("CRS", crs)
			if crs == "EPSG:4326" {
				bboxStr = fmt.Sprintf("%.8f,%.8f,%.8f,%.8f", bounds[1], bounds[0], bounds[3], bounds[2])
			}
		} else {
			q.Set("SRS", crs)
		}
		q.Set("BBOX", bboxStr)
		q.Set("WIDTH", "256")
		q.Set("HEIGHT", "256")
		q.Set("FORMAT", format)
		q.Set("TRANSPARENT", "TRUE")
		u.RawQuery = q.Encode()
		return u.String(), nil

	default:
		return "", fmt.Errorf("%w: unsupported link source_type %q", models.ErrInvalidBaseLayerRequest, cfg.SourceType)
	}
}

func sampleTileForLinkValidation(cfg LinkSourceConfig) (z, x, y int) {
	z = cfg.MinZoom
	if cfg.MaxZoom >= 12 && cfg.MinZoom <= 12 {
		z = 12
	} else if cfg.MaxZoom >= 2 && cfg.MinZoom <= 2 {
		z = 2
	}
	if len(cfg.Bounds) == 4 {
		cLon := (cfg.Bounds[0] + cfg.Bounds[2]) / 2.0
		cLat := (cfg.Bounds[1] + cfg.Bounds[3]) / 2.0
		x, y = gis.LatLngToTile(cLat, cLon, z)
		return z, x, y
	}
	if z == 0 {
		return 0, 0, 0
	}
	x, y = gis.LatLngToTile(20.0, 77.0, z)
	return z, x, y
}

func isAllowedTileContentType(ct string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if base == "" {
		return true // validate payload bytes directly when server omits Content-Type
	}
	if strings.HasPrefix(base, "image/") && !strings.Contains(base, "svg") {
		return true
	}
	return base == "application/x-protobuf" || base == "application/vnd.mapbox-vector-tile"
}

// ValidateLinkSource tests whether an analyzed external XYZ/WMTS/WMS source returns valid tiles
// with the provided credentials, without persisting secrets in public metadata.
func (s *BaseLayerService) ValidateLinkSource(ctx context.Context, userID string, req models.LinkValidateRequest) (*models.LinkValidationResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawURL := strings.TrimSpace(req.URL)
	sourceType := strings.ToLower(strings.TrimSpace(req.SourceType))
	layerName := strings.TrimSpace(req.LayerName)
	crs := strings.TrimSpace(req.CRS)
	bounds := req.Bounds
	if rawURL == "" && strings.TrimSpace(req.SourceBaseLayerID) != "" {
		var rErr error
		var rType, rLayer, rCRS string
		var rBounds []float64
		rawURL, rType, rLayer, rCRS, _, rBounds, rErr = s.resolveSourceBaseLayerToLink(ctx, userID, req.SourceBaseLayerID)
		if rErr != nil {
			return nil, rErr
		}
		if sourceType == "" {
			sourceType = rType
		}
		if layerName == "" {
			layerName = rLayer
		}
		if crs == "" {
			crs = rCRS
		}
		if len(bounds) != 4 && len(rBounds) == 4 {
			bounds = rBounds
		}
	}
	if _, err := validateSafeExternalURL(rawURL); err != nil {
		return nil, err
	}

	if sourceType == "" {
		sourceType = detectLinkSourceType(rawURL)
	}
	if sourceType != "xyz" && sourceType != "wmts" && sourceType != "wms" {
		return nil, fmt.Errorf("%w: unable to determine source_type (expected xyz, wmts, or wms); run Analyze first", models.ErrInvalidBaseLayerRequest)
	}

	minZ, maxZ := 0, 19
	if req.MinZoom != nil {
		minZ = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZ = *req.MaxZoom
	}
	if minZ < 0 || maxZ > 22 || minZ > maxZ {
		return nil, fmt.Errorf("%w: zoom range must satisfy 0 <= min_zoom <= max_zoom <= 22", models.ErrInvalidBaseLayerRequest)
	}

	_, _, unresolved := resolveCredentialPlaceholders(rawURL, req.Credentials)
	if len(unresolved) > 0 {
		return &models.LinkValidationResult{
			IsValid:             false,
			SourceType:          sourceType,
			RequiresAuth:        true,
			UnresolvedVariables: unresolved,
			CredentialKeys:      credentialKeyNames(req.Credentials),
			Error:               fmt.Sprintf("Missing required credential variables: %s", strings.Join(unresolved, ", ")),
		}, nil
	}

	cfg := LinkSourceConfig{
		RawURL:            rawURL,
		SourceBaseLayerID: strings.TrimSpace(req.SourceBaseLayerID),
		SourceType:        sourceType,
		LayerName:         layerName,
		TileMatrixSet:     strings.TrimSpace(req.TileMatrixSet),
		Format:            strings.TrimSpace(req.Format),
		CRS:               crs,
		MinZoom:           minZ,
		MaxZoom:           maxZ,
		Bounds:            bounds,
		Credentials:       cloneCredentialsMap(req.Credentials),
	}

	z, x, y := sampleTileForLinkValidation(cfg)
	if cfg.SourceBaseLayerID == models.BaseLayerIDMapplsUjjainCCTV {
		b := gis.TileToLatLngBounds(x, y, z)
		minX, minY := lonLatTo3857(b[0], b[1])
		maxX, maxY := lonLatTo3857(b[2], b[3])
		bboxStr := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", minX, minY, maxX, maxY)
		payload, status, wmsErr := FetchUjjainWMSTile(ctx, bboxStr, 256, 256, "EPSG:3857")
		if wmsErr != nil {
			return &models.LinkValidationResult{
				IsValid:    false,
				SourceType: "wms",
				HTTPStatus: status,
				Error:      wmsErr.Error(),
			}, nil
		}
		imgCfg, _, decErr := image.DecodeConfig(bytes.NewReader(payload))
		if decErr != nil || imgCfg.Width <= 0 || imgCfg.Height <= 0 {
			return &models.LinkValidationResult{
				IsValid:    false,
				SourceType: "wms",
				HTTPStatus: status,
				Error:      "Ujjain WMS returned an invalid PNG payload.",
			}, nil
		}
		previewToken := newOpaqueToken("lnkprev")
		cfg.ExpiresAt = time.Now().UTC().Add(15 * time.Minute)
		saveLinkConfig(previewToken, cfg)
		return &models.LinkValidationResult{
			IsValid:      true,
			SourceType:   "wms",
			HTTPStatus:   http.StatusOK,
			ContentType:  "image/png",
			ImageWidth:   imgCfg.Width,
			ImageHeight:  imgCfg.Height,
			PreviewToken: previewToken,
		}, nil
	}
	testURL, err := buildUpstreamTileURL(cfg, z, x, y)
	if err != nil {
		return nil, err
	}

	client := NewSSRFSafeHTTPClient(linkRequestTimeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		return nil, err
	}
	applyAuthHeaders(httpReq, cfg.Credentials)

	resp, err := client.Do(httpReq)
	if err != nil {
		return &models.LinkValidationResult{
			IsValid:        false,
			SourceType:     sourceType,
			CredentialKeys: credentialKeyNames(cfg.Credentials),
			Error:          fmt.Sprintf("Upstream tile request failed: %v", err),
		}, nil
	}
	defer resp.Body.Close()

	ct := resp.Header.Get("Content-Type")
	res := &models.LinkValidationResult{
		SourceType:     sourceType,
		HTTPStatus:     resp.StatusCode,
		ContentType:    ct,
		CredentialKeys: credentialKeyNames(cfg.Credentials),
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		res.RequiresAuth = true
		res.Error = fmt.Sprintf("Upstream returned HTTP %d; valid authentication credentials are required.", resp.StatusCode)
		return res, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Error = fmt.Sprintf("Upstream returned HTTP %d for sample tile (%d/%d/%d).", resp.StatusCode, z, x, y)
		return res, nil
	}
	if !isAllowedTileContentType(ct) {
		res.Error = fmt.Sprintf("Unsupported content-type %q returned by upstream (expected image/* or vector tile).", ct)
		return res, nil
	}

	payload, err := io.ReadAll(io.LimitReader(resp.Body, linkTileMaxBytes))
	if err != nil || len(payload) == 0 {
		res.Error = "Upstream returned an empty tile payload."
		return res, nil
	}

	lowerCT := strings.ToLower(ct)
	if !strings.Contains(lowerCT, "protobuf") && !strings.Contains(lowerCT, "vector-tile") {
		imgCfg, _, decErr := image.DecodeConfig(bytes.NewReader(payload))
		if decErr != nil || imgCfg.Width <= 0 || imgCfg.Height <= 0 {
			res.Error = fmt.Sprintf("Upstream response is not a valid raster image (%v).", decErr)
			return res, nil
		}
		res.ImageWidth = imgCfg.Width
		res.ImageHeight = imgCfg.Height
	}

	// Mint an opaque short-lived preview token so Stage 5 preview never receives secrets.
	previewToken := newOpaqueToken("lnkprev")
	cfg.ExpiresAt = time.Now().UTC().Add(15 * time.Minute)
	saveLinkConfig(previewToken, cfg)

	res.IsValid = true
	res.PreviewToken = previewToken
	return res, nil
}

const (
	linkTileCacheMaxEntries    = 1024
	linkTileDefaultTTL         = 120 * time.Second
	linkUpstreamMaxConcurrency = 12
)

type cachedLinkTile struct {
	data         []byte
	contentType  string
	etag         string
	lastModified string
	expiresAt    time.Time
}

var linkTileCache = struct {
	mu      sync.Mutex
	entries map[string]cachedLinkTile
	order   []string
}{
	entries: make(map[string]cachedLinkTile),
}

var linkFlightGroup = struct {
	mu    sync.Mutex
	calls map[string]*linkTileFlight
}{
	calls: make(map[string]*linkTileFlight),
}

type linkTileFlight struct {
	done        chan struct{}
	data        []byte
	contentType string
	err         error
}

var linkUpstreamSem = make(chan struct{}, linkUpstreamMaxConcurrency)

func getCachedLinkTile(key string) (cachedLinkTile, bool) {
	linkTileCache.mu.Lock()
	defer linkTileCache.mu.Unlock()
	ent, ok := linkTileCache.entries[key]
	return ent, ok
}

func putCachedLinkTile(key string, ent cachedLinkTile) {
	linkTileCache.mu.Lock()
	defer linkTileCache.mu.Unlock()
	if _, exists := linkTileCache.entries[key]; !exists {
		linkTileCache.order = append(linkTileCache.order, key)
	}
	linkTileCache.entries[key] = ent
	for len(linkTileCache.order) > linkTileCacheMaxEntries {
		oldest := linkTileCache.order[0]
		linkTileCache.order = linkTileCache.order[1:]
		delete(linkTileCache.entries, oldest)
	}
}

func invalidateLinkTileCacheForLayer(layerID string) {
	prefix := layerID + "/"
	linkTileCache.mu.Lock()
	defer linkTileCache.mu.Unlock()
	for k := range linkTileCache.entries {
		if strings.HasPrefix(k, prefix) {
			delete(linkTileCache.entries, k)
		}
	}
}

func parseCacheControlMaxAge(cc string) (time.Duration, bool) {
	for _, part := range strings.Split(strings.ToLower(cc), ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "no-store") || strings.HasPrefix(part, "no-cache") {
			return 0, true
		}
		if strings.HasPrefix(part, "max-age=") {
			secs, err := strconv.Atoi(strings.TrimPrefix(part, "max-age="))
			if err == nil && secs >= 0 {
				return time.Duration(secs) * time.Second, true
			}
		}
	}
	return 0, false
}

// RegisterLinkBaseLayer registers a validated external XYZ/WMTS/WMS link in BaseLayerRepo
// while keeping upstream credentials strictly in the server-side linkConfigVault.
func (s *BaseLayerService) RegisterLinkBaseLayer(ctx context.Context, userID string, req models.LinkRegisterRequest) (*models.BaseLayer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(userID) == "" {
		return nil, models.ErrBaseLayerAccessDenied
	}

	var cfg LinkSourceConfig
	if tok := strings.TrimSpace(req.PreviewToken); tok != "" {
		if prevCfg, ok := getLinkConfig(tok); ok {
			cfg = prevCfg
		}
	}

	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" && strings.TrimSpace(req.SourceBaseLayerID) != "" && cfg.RawURL == "" {
		var rErr error
		var rType, rLayer, rCRS string
		var rBounds []float64
		rawURL, rType, rLayer, rCRS, _, rBounds, rErr = s.resolveSourceBaseLayerToLink(ctx, userID, req.SourceBaseLayerID)
		if rErr != nil {
			return nil, rErr
		}
		if cfg.SourceType == "" {
			cfg.SourceType = rType
		}
		if cfg.LayerName == "" {
			cfg.LayerName = rLayer
		}
		if cfg.CRS == "" {
			cfg.CRS = rCRS
		}
		if len(cfg.Bounds) != 4 && len(rBounds) == 4 {
			cfg.Bounds = rBounds
		}
	}
	if strings.TrimSpace(req.SourceBaseLayerID) != "" {
		cfg.SourceBaseLayerID = strings.TrimSpace(req.SourceBaseLayerID)
	}
	if rawURL == "" {
		rawURL = cfg.RawURL
	}
	if _, err := validateSafeExternalURL(rawURL); err != nil {
		return nil, err
	}
	cfg.RawURL = rawURL

	if st := strings.ToLower(strings.TrimSpace(req.SourceType)); st != "" {
		cfg.SourceType = st
	}
	if cfg.SourceType == "" {
		cfg.SourceType = detectLinkSourceType(rawURL)
	}
	if cfg.SourceType != "xyz" && cfg.SourceType != "wmts" && cfg.SourceType != "wms" {
		return nil, fmt.Errorf("%w: unsupported source_type %q (expected xyz, wmts, or wms)", models.ErrInvalidBaseLayerRequest, cfg.SourceType)
	}

	if req.LayerName != "" {
		cfg.LayerName = strings.TrimSpace(req.LayerName)
	}
	if req.TileMatrixSet != "" {
		cfg.TileMatrixSet = strings.TrimSpace(req.TileMatrixSet)
	}
	if req.Format != "" {
		cfg.Format = strings.TrimSpace(req.Format)
	}
	if req.CRS != "" {
		cfg.CRS = strings.TrimSpace(req.CRS)
	}
	if req.MinZoom != nil {
		cfg.MinZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		cfg.MaxZoom = *req.MaxZoom
	} else if cfg.MaxZoom == 0 {
		cfg.MaxZoom = 19
	}
	if len(req.Bounds) == 4 {
		cfg.Bounds = append([]float64(nil), req.Bounds...)
	}
	if len(cfg.Bounds) != 4 {
		cfg.Bounds = []float64{-180, -85.05112878, 180, 85.05112878}
	}
	if len(req.Credentials) > 0 {
		cfg.Credentials = cloneCredentialsMap(req.Credentials)
	}
	cfg.ExpiresAt = time.Time{} // Registered layer config does not expire.

	if _, _, unresolved := resolveCredentialPlaceholders(cfg.RawURL, cfg.Credentials); len(unresolved) > 0 {
		return nil, fmt.Errorf("%w: missing required credential variables: %s", models.ErrInvalidBaseLayerRequest, strings.Join(unresolved, ", "))
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = inferDefaultNameFromURL(rawURL)
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = fmt.Sprintf("External %s tile service", strings.ToUpper(cfg.SourceType))
	}

	blID := newBaseLayerID("bl_link")
	saveLinkConfig(blID, cfg)

	proxyTileURL := fmt.Sprintf("/api/base-layers/%s/tiles/{z}/{x}/{y}.png?v=1", blID)
	minX, minY, maxX, maxY := cfg.Bounds[0], cfg.Bounds[1], cfg.Bounds[2], cfg.Bounds[3]
	centerLon := (minX + maxX) / 2.0
	centerLat := (minY + maxY) / 2.0
	defaultZoom := cfg.MinZoom
	if cfg.MaxZoom >= 12 && cfg.MinZoom <= 12 {
		defaultZoom = 12
	}

	tileFmt := "png"
	if strings.Contains(strings.ToLower(cfg.Format), "jpeg") || strings.Contains(strings.ToLower(cfg.Format), "jpg") {
		tileFmt = "jpeg"
	} else if strings.Contains(strings.ToLower(cfg.Format), "webp") {
		tileFmt = "webp"
	}

	crs := cfg.CRS
	if crs == "" {
		crs = "EPSG:3857"
	}

	bl := &models.BaseLayer{
		ID:          blID,
		UserID:      userID,
		Name:        name,
		Description: desc,
		Provider:    strings.ToUpper(cfg.SourceType) + " Link",
		SourceType:  cfg.SourceType,
		SourceCRS:   crs,
		TileURL:     proxyTileURL,
		TileFormat:  tileFmt,
		TileSize:    256,
		TileScheme:  "xyz",
		ExtentMinX:  &minX,
		ExtentMinY:  &minY,
		ExtentMaxX:  &maxX,
		ExtentMaxY:  &maxY,
		Extent:      append([]float64(nil), cfg.Bounds...),
		RenderingSource: map[string]interface{}{
			"mode":                     "tiles",
			"link_source_type":         cfg.SourceType,
			"tile_url":                 proxyTileURL,
			"tile_url_template":        proxyTileURL,
			"min_zoom":                 cfg.MinZoom,
			"max_zoom":                 cfg.MaxZoom,
			"tile_size":                256,
			"has_credentials":          len(cfg.Credentials) > 0,
			"credential_keys":          credentialKeyNames(cfg.Credentials),
			"refresh_version":          1,
			"refresh_interval_seconds": req.RefreshIntervalSeconds,
			"default_center": map[string]float64{
				"lat": centerLat,
				"lng": centerLon,
			},
			"default_zoom": defaultZoom,
		},
		Status:    models.BaseLayerStatusReady,
		IsDefault: false,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if cfg.LayerName != "" {
		bl.Layers = []map[string]interface{}{
			{
				"id":              cfg.LayerName,
				"name":            cfg.LayerName,
				"source_type":     cfg.SourceType,
				"tile_matrix_set": cfg.TileMatrixSet,
				"crs":             crs,
			},
		}
	}

	if err := s.repo.CreateBaseLayer(ctx, bl); err != nil {
		deleteLinkConfig(blID)
		return nil, err
	}
	if req.RefreshIntervalSeconds > 0 {
		s.startLinkPeriodicRefresh(userID, blID, req.RefreshIntervalSeconds)
	}
	return bl, nil
}

// ProxyLinkTile fetches, caches, and proxies a tile for a registered link base layer ID
// or a temporary preview_token, injecting credentials strictly on the backend.
func (s *BaseLayerService) ProxyLinkTile(ctx context.Context, userID, idOrToken string, z, x, y int, forceRevalidate bool) ([]byte, string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if z < 0 || z > 22 || x < 0 || y < 0 || x >= (1<<uint(z)) || y >= (1<<uint(z)) {
		return nil, "", false, fmt.Errorf("%w: tile (%d/%d/%d) out of range", models.ErrInvalidBaseLayerRequest, z, x, y)
	}

	if !strings.HasPrefix(idOrToken, "lnkprev_") {
		if _, err := s.GetBaseLayer(ctx, userID, idOrToken); err != nil {
			return nil, "", false, err
		}
	}

	cfg, ok := getLinkConfig(idOrToken)
	if !ok {
		return nil, "", false, fmt.Errorf("%w: link tile configuration not found or expired", models.ErrBaseLayerNotFound)
	}

	cacheKey := fmt.Sprintf("%s/%d/%d/%d", idOrToken, z, x, y)
	cached, hasCached := getCachedLinkTile(cacheKey)
	now := time.Now().UTC()
	if hasCached && !forceRevalidate && now.Before(cached.expiresAt) {
		return cached.data, cached.contentType, true, nil
	}

	// Single-flight deduplication for concurrent requests to the same tile.
	linkFlightGroup.mu.Lock()
	if existing, running := linkFlightGroup.calls[cacheKey]; running {
		linkFlightGroup.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, "", false, ctx.Err()
		case <-existing.done:
			return existing.data, existing.contentType, false, existing.err
		}
	}
	flight := &linkTileFlight{done: make(chan struct{})}
	linkFlightGroup.calls[cacheKey] = flight
	linkFlightGroup.mu.Unlock()

	var outData []byte
	var outCT string
	var outErr error
	defer func() {
		flight.data = outData
		flight.contentType = outCT
		flight.err = outErr
		close(flight.done)
		linkFlightGroup.mu.Lock()
		delete(linkFlightGroup.calls, cacheKey)
		linkFlightGroup.mu.Unlock()
	}()

	if cfg.SourceBaseLayerID == models.BaseLayerIDMapplsUjjainCCTV {
		b := gis.TileToLatLngBounds(x, y, z)
		minX, minY := lonLatTo3857(b[0], b[1])
		maxX, maxY := lonLatTo3857(b[2], b[3])
		bboxStr := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", minX, minY, maxX, maxY)
		payload, _, wmsErr := FetchUjjainWMSTile(ctx, bboxStr, 256, 256, "EPSG:3857")
		if wmsErr != nil {
			outErr = wmsErr
			return nil, "", false, wmsErr
		}
		putCachedLinkTile(cacheKey, cachedLinkTile{
			data:        payload,
			contentType: "image/png",
			expiresAt:   time.Now().UTC().Add(linkTileDefaultTTL),
		})
		outData = payload
		outCT = "image/png"
		return outData, outCT, false, nil
	}

	upstreamURL, err := buildUpstreamTileURL(cfg, z, x, y)
	if err != nil {
		outErr = err
		return nil, "", false, err
	}

	// Bounded upstream concurrency.
	select {
	case linkUpstreamSem <- struct{}{}:
		defer func() { <-linkUpstreamSem }()
	case <-ctx.Done():
		outErr = ctx.Err()
		return nil, "", false, ctx.Err()
	}

	client := NewSSRFSafeHTTPClient(linkRequestTimeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		outErr = err
		return nil, "", false, err
	}
	applyAuthHeaders(httpReq, cfg.Credentials)
	if hasCached {
		if cached.etag != "" {
			httpReq.Header.Set("If-None-Match", cached.etag)
		}
		if cached.lastModified != "" {
			httpReq.Header.Set("If-Modified-Since", cached.lastModified)
		}
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		outErr = fmt.Errorf("upstream tile fetch failed: %w", err)
		return nil, "", false, outErr
	}
	defer resp.Body.Close()

	ttl := linkTileDefaultTTL
	if ccTTL, hasCC := parseCacheControlMaxAge(resp.Header.Get("Cache-Control")); hasCC {
		ttl = ccTTL
	}

	if resp.StatusCode == http.StatusNotModified && hasCached {
		cached.expiresAt = time.Now().UTC().Add(ttl)
		if etag := resp.Header.Get("ETag"); etag != "" {
			cached.etag = etag
		}
		if lm := resp.Header.Get("Last-Modified"); lm != "" {
			cached.lastModified = lm
		}
		putCachedLinkTile(cacheKey, cached)
		outData = cached.data
		outCT = cached.contentType
		return outData, outCT, true, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		outErr = fmt.Errorf("upstream tile returned HTTP %d", resp.StatusCode)
		return nil, "", false, outErr
	}

	ct := resp.Header.Get("Content-Type")
	if !isAllowedTileContentType(ct) {
		outErr = fmt.Errorf("upstream returned unsupported tile content-type %q", ct)
		return nil, "", false, outErr
	}
	if ct == "" {
		ct = "image/png"
	}

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, linkTileMaxBytes))
	if readErr != nil || len(payload) == 0 {
		outErr = fmt.Errorf("failed to read upstream tile payload")
		return nil, "", false, outErr
	}

	if ttl > 0 {
		putCachedLinkTile(cacheKey, cachedLinkTile{
			data:         payload,
			contentType:  ct,
			etag:         resp.Header.Get("ETag"),
			lastModified: resp.Header.Get("Last-Modified"),
			expiresAt:    time.Now().UTC().Add(ttl),
		})
	}
	outData = payload
	outCT = ct
	return outData, outCT, false, nil
}

// LinkEvent represents an SSE notification emitted when a registered link base layer's refresh state changes.
type LinkEvent struct {
	Event       string                   `json:"event"`
	BaseLayerID string                   `json:"base_layer_id"`
	Status      models.LinkRefreshStatus `json:"status"`
	BaseLayer   *models.BaseLayer        `json:"base_layer,omitempty"`
}

var linkRefreshHub = struct {
	mu          sync.RWMutex
	statuses    map[string]models.LinkRefreshStatus
	timers      map[string]context.CancelFunc
	subscribers map[chan LinkEvent]struct{}
}{
	statuses:    make(map[string]models.LinkRefreshStatus),
	timers:      make(map[string]context.CancelFunc),
	subscribers: make(map[chan LinkEvent]struct{}),
}

func countCachedLinkTilesForLayer(layerID string) int {
	prefix := layerID + "/"
	linkTileCache.mu.Lock()
	defer linkTileCache.mu.Unlock()
	n := 0
	for k := range linkTileCache.entries {
		if strings.HasPrefix(k, prefix) {
			n++
		}
	}
	return n
}

func firstCachedTileForLayer(layerID string) (z, x, y int, ent cachedLinkTile, found bool) {
	prefix := layerID + "/"
	linkTileCache.mu.Lock()
	defer linkTileCache.mu.Unlock()
	for k, v := range linkTileCache.entries {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		parts := strings.Split(rest, "/")
		if len(parts) != 3 {
			continue
		}
		pz, e1 := strconv.Atoi(parts[0])
		px, e2 := strconv.Atoi(parts[1])
		py, e3 := strconv.Atoi(parts[2])
		if e1 == nil && e2 == nil && e3 == nil {
			return pz, px, py, v, true
		}
	}
	return 0, 0, 0, cachedLinkTile{}, false
}

func saveLinkRefreshStatus(st models.LinkRefreshStatus) {
	linkRefreshHub.mu.Lock()
	linkRefreshHub.statuses[st.BaseLayerID] = st
	linkRefreshHub.mu.Unlock()
}

func broadcastLinkEvent(ev LinkEvent) {
	linkRefreshHub.mu.RLock()
	subs := make([]chan LinkEvent, 0, len(linkRefreshHub.subscribers))
	for ch := range linkRefreshHub.subscribers {
		subs = append(subs, ch)
	}
	linkRefreshHub.mu.RUnlock()
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// SubscribeLinkEvents registers a channel for SSE refresh notifications.
func SubscribeLinkEvents() chan LinkEvent {
	ch := make(chan LinkEvent, 16)
	linkRefreshHub.mu.Lock()
	linkRefreshHub.subscribers[ch] = struct{}{}
	linkRefreshHub.mu.Unlock()
	return ch
}

// UnsubscribeLinkEvents removes and closes an SSE subscriber channel.
func UnsubscribeLinkEvents(ch chan LinkEvent) {
	linkRefreshHub.mu.Lock()
	delete(linkRefreshHub.subscribers, ch)
	linkRefreshHub.mu.Unlock()
	close(ch)
}

func (s *BaseLayerService) startLinkPeriodicRefresh(userID, layerID string, intervalSec int) {
	stopLinkPeriodicRefresh(layerID)
	if intervalSec <= 0 {
		return
	}
	if intervalSec < 15 {
		intervalSec = 15
	}
	ctx, cancel := context.WithCancel(context.Background())
	linkRefreshHub.mu.Lock()
	linkRefreshHub.timers[layerID] = cancel
	linkRefreshHub.mu.Unlock()

	go func() {
		ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _, _ = s.RefreshLinkBaseLayer(ctx, userID, layerID, false)
			}
		}
	}()
}

func stopLinkPeriodicRefresh(layerID string) {
	linkRefreshHub.mu.Lock()
	if cancel, ok := linkRefreshHub.timers[layerID]; ok {
		cancel()
		delete(linkRefreshHub.timers, layerID)
	}
	delete(linkRefreshHub.statuses, layerID)
	linkRefreshHub.mu.Unlock()
}

// GetLinkRefreshStatus returns the current cache and revalidation status for a link base layer.
func (s *BaseLayerService) GetLinkRefreshStatus(ctx context.Context, userID, id string) (*models.LinkRefreshStatus, error) {
	bl, err := s.GetBaseLayer(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	linkRefreshHub.mu.RLock()
	st, ok := linkRefreshHub.statuses[id]
	linkRefreshHub.mu.RUnlock()
	if !ok {
		ver := 1
		if bl.RenderingSource != nil {
			if raw, ok := bl.RenderingSource["refresh_version"].(int); ok && raw > 0 {
				ver = raw
			} else if rawF, ok := bl.RenderingSource["refresh_version"].(float64); ok && rawF > 0 {
				ver = int(rawF)
			}
		}
		st = models.LinkRefreshStatus{
			BaseLayerID:    id,
			Status:         "idle",
			RefreshVersion: ver,
		}
	}
	st.CachedTiles = countCachedLinkTilesForLayer(id)
	return &st, nil
}

// RefreshLinkBaseLayer performs conditional HTTP revalidation (If-None-Match / If-Modified-Since)
// against a representative tile. It only bumps refresh_version and invalidates the cache when
// the upstream service indicates a change (200 with changed ETag/Last-Modified/bytes) or force=true.
func (s *BaseLayerService) RefreshLinkBaseLayer(ctx context.Context, userID, id string, force bool) (*models.LinkRefreshStatus, *models.BaseLayer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	bl, err := s.GetBaseLayer(ctx, userID, id)
	if err != nil {
		return nil, nil, err
	}
	cfg, ok := getLinkConfig(id)
	if !ok {
		return nil, nil, fmt.Errorf("%w: link configuration not found for %s", models.ErrBaseLayerNotFound, id)
	}

	curVer := 1
	if bl.RenderingSource != nil {
		if v, ok := bl.RenderingSource["refresh_version"].(int); ok && v > 0 {
			curVer = v
		} else if vf, ok := bl.RenderingSource["refresh_version"].(float64); ok && vf > 0 {
			curVer = int(vf)
		}
	}

	now := time.Now().UTC()
	st := models.LinkRefreshStatus{
		BaseLayerID:    id,
		Status:         "checking",
		RefreshVersion: curVer,
		CachedTiles:    countCachedLinkTilesForLayer(id),
		LastCheckedAt:  &now,
	}
	saveLinkRefreshStatus(st)

	z, x, y, cachedEnt, hasCached := firstCachedTileForLayer(id)
	if !hasCached {
		z, x, y = sampleTileForLinkValidation(cfg)
	}
	if cfg.SourceBaseLayerID == models.BaseLayerIDMapplsUjjainCCTV {
		b := gis.TileToLatLngBounds(x, y, z)
		minX, minY := lonLatTo3857(b[0], b[1])
		maxX, maxY := lonLatTo3857(b[2], b[3])
		bboxStr := fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", minX, minY, maxX, maxY)
		payload, status, wmsErr := FetchUjjainWMSTile(ctx, bboxStr, 256, 256, "EPSG:3857")
		if wmsErr != nil {
			st.Status = "error"
			st.Error = fmt.Sprintf("Ujjain WMS refresh failed (HTTP %d): %v", status, wmsErr)
			saveLinkRefreshStatus(st)
			broadcastLinkEvent(LinkEvent{Event: "refresh_status", BaseLayerID: id, Status: st})
			return &st, bl, wmsErr
		}
		changed := force || !hasCached || !bytes.Equal(payload, cachedEnt.data)
		if !changed {
			st.Status = "unchanged"
			st.HasChanges = false
			saveLinkRefreshStatus(st)
			broadcastLinkEvent(LinkEvent{Event: "refresh_status", BaseLayerID: id, Status: st})
			return &st, bl, nil
		}
		invalidateLinkTileCacheForLayer(id)
		putCachedLinkTile(fmt.Sprintf("%s/%d/%d/%d", id, z, x, y), cachedLinkTile{
			data:        payload,
			contentType: "image/png",
			expiresAt:   time.Now().UTC().Add(linkTileDefaultTTL),
		})
		nextVer := curVer + 1
		newTileURL := fmt.Sprintf("/api/base-layers/%s/tiles/{z}/{x}/{y}.png?v=%d", id, nextVer)
		bl.TileURL = newTileURL
		if bl.RenderingSource == nil {
			bl.RenderingSource = make(map[string]interface{})
		}
		bl.RenderingSource["tile_url"] = newTileURL
		bl.RenderingSource["tile_url_template"] = newTileURL
		bl.RenderingSource["refresh_version"] = nextVer
		_ = s.repo.UpdateBaseLayer(ctx, bl)
		updatedAt := time.Now().UTC()
		st.Status = "updated"
		st.HasChanges = true
		st.RefreshVersion = nextVer
		st.CachedTiles = countCachedLinkTilesForLayer(id)
		st.LastUpdatedAt = &updatedAt
		saveLinkRefreshStatus(st)
		broadcastLinkEvent(LinkEvent{Event: "layer_refreshed", BaseLayerID: id, Status: st, BaseLayer: bl})
		return &st, bl, nil
	}
	upstreamURL, err := buildUpstreamTileURL(cfg, z, x, y)
	if err != nil {
		st.Status = "error"
		st.Error = err.Error()
		saveLinkRefreshStatus(st)
		return &st, bl, err
	}

	client := NewSSRFSafeHTTPClient(linkRequestTimeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamURL, nil)
	if err != nil {
		st.Status = "error"
		st.Error = err.Error()
		saveLinkRefreshStatus(st)
		return &st, bl, err
	}
	applyAuthHeaders(httpReq, cfg.Credentials)
	if hasCached && !force {
		if cachedEnt.etag != "" {
			httpReq.Header.Set("If-None-Match", cachedEnt.etag)
		}
		if cachedEnt.lastModified != "" {
			httpReq.Header.Set("If-Modified-Since", cachedEnt.lastModified)
		}
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		st.Status = "error"
		st.Error = err.Error()
		saveLinkRefreshStatus(st)
		broadcastLinkEvent(LinkEvent{Event: "refresh_status", BaseLayerID: id, Status: st})
		return &st, bl, fmt.Errorf("refresh check failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && !force {
		st.Status = "unchanged"
		st.HasChanges = false
		st.ETag = cachedEnt.etag
		st.LastModified = cachedEnt.lastModified
		saveLinkRefreshStatus(st)
		broadcastLinkEvent(LinkEvent{Event: "refresh_status", BaseLayerID: id, Status: st})
		return &st, bl, nil
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		st.Status = "error"
		st.Error = fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode)
		saveLinkRefreshStatus(st)
		broadcastLinkEvent(LinkEvent{Event: "refresh_status", BaseLayerID: id, Status: st})
		return &st, bl, fmt.Errorf("upstream returned HTTP %d", resp.StatusCode)
	}

	ct := resp.Header.Get("Content-Type")
	if !isAllowedTileContentType(ct) {
		st.Status = "error"
		st.Error = fmt.Sprintf("unsupported content-type %q", ct)
		saveLinkRefreshStatus(st)
		return &st, bl, fmt.Errorf("unsupported content-type %q", ct)
	}

	payload, readErr := io.ReadAll(io.LimitReader(resp.Body, linkTileMaxBytes))
	if readErr != nil || len(payload) == 0 {
		st.Status = "error"
		st.Error = "upstream returned empty tile payload"
		saveLinkRefreshStatus(st)
		return &st, bl, fmt.Errorf("upstream returned empty tile payload")
	}

	newETag := resp.Header.Get("ETag")
	newLM := resp.Header.Get("Last-Modified")
	changed := force || !hasCached || !bytes.Equal(payload, cachedEnt.data) ||
		(newETag != "" && newETag != cachedEnt.etag) ||
		(newLM != "" && newLM != cachedEnt.lastModified)

	if !changed {
		st.Status = "unchanged"
		st.HasChanges = false
		st.ETag = newETag
		st.LastModified = newLM
		saveLinkRefreshStatus(st)
		broadcastLinkEvent(LinkEvent{Event: "refresh_status", BaseLayerID: id, Status: st})
		return &st, bl, nil
	}

	invalidateLinkTileCacheForLayer(id)
	ttl := linkTileDefaultTTL
	if ccTTL, hasCC := parseCacheControlMaxAge(resp.Header.Get("Cache-Control")); hasCC {
		ttl = ccTTL
	}
	if ct == "" {
		ct = "image/png"
	}
	if ttl > 0 {
		putCachedLinkTile(fmt.Sprintf("%s/%d/%d/%d", id, z, x, y), cachedLinkTile{
			data:         payload,
			contentType:  ct,
			etag:         newETag,
			lastModified: newLM,
			expiresAt:    time.Now().UTC().Add(ttl),
		})
	}

	nextVer := curVer + 1
	newTileURL := fmt.Sprintf("/api/base-layers/%s/tiles/{z}/{x}/{y}.png?v=%d", id, nextVer)
	bl.TileURL = newTileURL
	if bl.RenderingSource == nil {
		bl.RenderingSource = make(map[string]interface{})
	}
	bl.RenderingSource["tile_url"] = newTileURL
	bl.RenderingSource["tile_url_template"] = newTileURL
	bl.RenderingSource["refresh_version"] = nextVer
	_ = s.repo.UpdateBaseLayer(ctx, bl)

	updatedAt := time.Now().UTC()
	st.Status = "updated"
	st.HasChanges = true
	st.RefreshVersion = nextVer
	st.CachedTiles = countCachedLinkTilesForLayer(id)
	st.ETag = newETag
	st.LastModified = newLM
	st.LastUpdatedAt = &updatedAt
	saveLinkRefreshStatus(st)
	broadcastLinkEvent(LinkEvent{Event: "layer_refreshed", BaseLayerID: id, Status: st, BaseLayer: bl})
	return &st, bl, nil
}
