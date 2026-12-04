package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	mapplsOAuthEndpoint = "https://outpost.mappls.com/api/security/oauth/token"
	defaultUjjainLat    = 23.1765
	defaultUjjainLng    = 75.7885
	defaultUjjainZoom   = 12
)

// MapplsSDKConfig is returned to the frontend without exposing MAPPLS_CLIENT_ID or MAPPLS_CLIENT_SECRET.
type MapplsSDKConfig struct {
	SDKScriptURL  string             `json:"sdk_script_url"`
	WMSTileURL    string             `json:"wms_tile_url"`
	MapplsReady   bool               `json:"mappls_ready"`
	WMSReady      bool               `json:"wms_ready"`
	MapplsError   string             `json:"mappls_error,omitempty"`
	WMSError      string             `json:"wms_error,omitempty"`
	DefaultCenter map[string]float64 `json:"default_center"`
	DefaultZoom   int                `json:"default_zoom"`
}

type mapplsTokenCache struct {
	mu                sync.Mutex
	accessToken       string
	expiresAt         time.Time
	httpClient        *http.Client
	hasValidated      bool
	lastMapplsReady   bool
	lastWMSReady      bool
	lastValidationErr string
}

var defaultMapplsAuth = &mapplsTokenCache{
	httpClient: &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   8 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   8 * time.Second,
			ResponseHeaderTimeout: 12 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			MaxIdleConns:          64,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			DisableKeepAlives:     false,
		},
	},
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func ujjainDefaultCenterAndZoom() (float64, float64, int) {
	lat := defaultUjjainLat
	lng := defaultUjjainLng
	zoom := defaultUjjainZoom
	if v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("VITE_MAP_DEFAULT_LAT")), 64); err == nil && v >= -90 && v <= 90 {
		lat = v
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("VITE_MAP_DEFAULT_LNG")), 64); err == nil && v >= -180 && v <= 180 {
		lng = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("VITE_MAP_DEFAULT_ZOOM"))); err == nil && v >= 1 && v <= 22 {
		zoom = v
	}
	return lat, lng, zoom
}

func ujjainWMSBaseEndpoint() string {
	raw := strings.Trim(strings.TrimSpace(os.Getenv("VITE_UJJAIN_LAYER_URL")), "'\"")
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + u.Path
}

func ujjainWMSLayerID() string {
	return envOrDefault("VITE_UJJAIN_LAYER_ID", "ujjain_cctv")
}

func ujjainWMSLayerName() string {
	return envOrDefault("VITE_UJJAIN_LAYER_NAME", "Ujjain CCTV")
}

func (c *mapplsTokenCache) getAccessToken(ctx context.Context, forceRefresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !forceRefresh && c.accessToken != "" && time.Now().Add(60*time.Second).Before(c.expiresAt) {
		return c.accessToken, nil
	}

	clientID := strings.TrimSpace(os.Getenv("MAPPLS_CLIENT_ID"))
	clientSecret := strings.TrimSpace(os.Getenv("MAPPLS_CLIENT_SECRET"))
	if clientID == "" || clientSecret == "" {
		return "", fmt.Errorf("MAPPLS_CLIENT_ID or MAPPLS_CLIENT_SECRET is not configured in backend environment")
	}

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, mapplsOAuthEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("Mappls OAuth request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Mappls OAuth authentication failed (HTTP %d)", resp.StatusCode)
	}

	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || strings.TrimSpace(parsed.AccessToken) == "" {
		return "", fmt.Errorf("Mappls OAuth response did not include an access_token")
	}

	ttl := time.Duration(parsed.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 23 * time.Hour
	}
	c.accessToken = strings.TrimSpace(parsed.AccessToken)
	c.expiresAt = time.Now().Add(ttl)
	return c.accessToken, nil
}

// GetMapplsSDKConfig returns the runtime Mappls SDK script URL and proxied WMS tile URL
// without exposing private OAuth client credentials.
func (s *BaseLayerService) GetMapplsSDKConfig(ctx context.Context) *MapplsSDKConfig {
	lat, lng, zoom := ujjainDefaultCenterAndZoom()
	cfg := &MapplsSDKConfig{
		WMSTileURL: "/api/base-layers/mappls_ujjain_cctv/wms-tile?bbox={bbox-epsg-3857}&width=256&height=256&srs=EPSG:3857",
		DefaultCenter: map[string]float64{
			"lat": lat,
			"lng": lng,
		},
		DefaultZoom: zoom,
	}

	token, err := defaultMapplsAuth.getAccessToken(ctx, false)
	if err != nil {
		// Fallback to VITE_MAPPLS_STATIC_KEY only if OAuth credentials are not configured
		staticKey := strings.TrimSpace(os.Getenv("VITE_MAPPLS_STATIC_KEY"))
		if staticKey == "" {
			cfg.MapplsError = err.Error()
			cfg.WMSError = err.Error()
			defaultMapplsAuth.mu.Lock()
			defaultMapplsAuth.hasValidated = true
			defaultMapplsAuth.lastMapplsReady = false
			defaultMapplsAuth.lastWMSReady = false
			defaultMapplsAuth.lastValidationErr = err.Error()
			defaultMapplsAuth.mu.Unlock()
			return cfg
		}
		cfg.SDKScriptURL = fmt.Sprintf("https://apis.mappls.com/advancedmaps/api/%s/map_sdk?v=3.0&layer=vector", url.PathEscape(staticKey))
		cfg.MapplsReady = true
	} else {
		cfg.SDKScriptURL = fmt.Sprintf("https://apis.mappls.com/advancedmaps/api/%s/map_sdk?v=3.0&layer=vector", url.PathEscape(token))
		cfg.MapplsReady = true
	}

	if wmsErr := probeUjjainWMS(ctx); wmsErr != nil {
		cfg.WMSReady = false
		cfg.WMSError = wmsErr.Error()
	} else {
		cfg.WMSReady = true
	}

	defaultMapplsAuth.mu.Lock()
	defaultMapplsAuth.hasValidated = true
	defaultMapplsAuth.lastMapplsReady = cfg.MapplsReady
	defaultMapplsAuth.lastWMSReady = cfg.WMSReady
	if cfg.MapplsError != "" {
		defaultMapplsAuth.lastValidationErr = cfg.MapplsError
	} else if cfg.WMSError != "" {
		defaultMapplsAuth.lastValidationErr = cfg.WMSError
	} else {
		defaultMapplsAuth.lastValidationErr = ""
	}
	defaultMapplsAuth.mu.Unlock()

	return cfg
}

func probeUjjainWMS(ctx context.Context) error {
	_, _, err := FetchUjjainWMSTile(ctx, "8430832.236541301,2645696.1258116364,8445718.34779984,2659129.933532754", 256, 256, "EPSG:3857")
	return err
}

// FetchUjjainWMSTile fetches a transparent PNG tile from the configured Mappls WMS 1.1.1 endpoint
// using backend OAuth credentials.
func FetchUjjainWMSTile(ctx context.Context, bbox string, width, height int, srs string) ([]byte, int, error) {
	endpoint := ujjainWMSBaseEndpoint()
	if endpoint == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("VITE_UJJAIN_LAYER_URL is not configured or invalid")
	}

	normSRS := strings.ToUpper(strings.TrimSpace(srs))
	if normSRS == "" {
		normSRS = "EPSG:3857"
	}
	if normSRS != "EPSG:3857" {
		return nil, http.StatusBadRequest, fmt.Errorf("Unsupported CRS %q; only EPSG:3857 is supported", normSRS)
	}

	parts := strings.Split(strings.TrimSpace(bbox), ",")
	if len(parts) != 4 {
		return nil, http.StatusBadRequest, fmt.Errorf("Invalid bbox parameter; expected 4 comma-separated coordinates")
	}
	for _, p := range parts {
		if _, err := strconv.ParseFloat(strings.TrimSpace(p), 64); err != nil {
			return nil, http.StatusBadRequest, fmt.Errorf("Invalid bbox coordinate %q", p)
		}
	}

	if width <= 0 {
		width = 256
	}
	if height <= 0 {
		height = 256
	}
	if width > 1024 {
		width = 1024
	}
	if height > 1024 {
		height = 1024
	}

	layerID := ujjainWMSLayerID()

	doFetch := func(forceRefresh bool) ([]byte, int, string, error) {
		tok, err := defaultMapplsAuth.getAccessToken(ctx, forceRefresh)
		if err != nil {
			return nil, http.StatusUnauthorized, "", err
		}
		q := url.Values{}
		q.Set("service", "WMS")
		q.Set("request", "GetMap")
		q.Set("version", "1.1.1")
		q.Set("layers", layerID)
		q.Set("styles", layerID)
		q.Set("format", "image/png")
		q.Set("transparent", "true")
		q.Set("srs", normSRS)
		q.Set("width", strconv.Itoa(width))
		q.Set("height", strconv.Itoa(height))
		q.Set("bbox", strings.TrimSpace(bbox))
		q.Set("access_token", "Bearer "+tok)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
		if err != nil {
			return nil, http.StatusBadRequest, "", err
		}
		resp, err := wmsTileHTTPClient.Do(req)
		if err != nil {
			return nil, http.StatusBadGateway, "", fmt.Errorf("WMS server unreachable: %w", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return body, resp.StatusCode, strings.ToLower(resp.Header.Get("Content-Type")), nil
	}

	body, status, ct, err := doFetch(false)
	if err != nil {
		return nil, status, err
	}
	if status == http.StatusUnauthorized {
		body, status, ct, err = doFetch(true)
		if err != nil {
			return nil, status, err
		}
	}
	if status != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 220 {
			msg = msg[:220]
		}
		return nil, status, fmt.Errorf("Ujjain CCTV WMS returned HTTP %d: %s", status, msg)
	}
	if ct != "" && !strings.HasPrefix(ct, "image/") {
		return nil, http.StatusBadGateway, fmt.Errorf("Invalid WMS response content-type %q; expected image/png", ct)
	}
	return body, http.StatusOK, nil
}
