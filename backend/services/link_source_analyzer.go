package services

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
)

const (
	linkCapabilitiesMaxBytes = 4 << 20 // 4 MB cap for GetCapabilities XML
	linkProbeMaxBytes        = 2 << 20 // 2 MB cap for controlled tile probe
	linkRequestTimeout       = 12 * time.Second
)

// allowLoopbackLinkTests is strictly for in-process Go unit/httptest suites.
// It is never settable from HTTP requests or configuration.
var allowLoopbackLinkTests = false

var (
	envPlaceholderRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	cgnatCIDR        = mustParseCIDR("100.64.0.0/10")
)

func mustParseCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() {
		return !allowLoopbackLinkTests
	}
	if ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified() ||
		cgnatCIDR.Contains(ip) {
		return true
	}
	return false
}

func validateSafeExternalURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: url is required", models.ErrInvalidBaseLayerRequest)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("%w: invalid HTTP/HTTPS URL", models.ErrInvalidBaseLayerRequest)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: only http and https URLs are supported", models.ErrInvalidBaseLayerRequest)
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return nil, fmt.Errorf("%w: URL host is missing", models.ErrInvalidBaseLayerRequest)
	}
	if !allowLoopbackLinkTests && (host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local")) {
		return nil, fmt.Errorf("%w: local and internal hostnames are blocked", models.ErrInvalidBaseLayerRequest)
	}
	if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
		return nil, fmt.Errorf("%w: private, loopback, or link-local IP addresses are blocked", models.ErrInvalidBaseLayerRequest)
	}
	return parsed, nil
}

// NewSSRFSafeHTTPClient creates an HTTP client that blocks non-HTTP(S) schemes,
// private/loopback/link-local IPs on resolved DNS addresses, and unsafe redirects.
func NewSSRFSafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = linkRequestTimeout
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil, // Bypass ambient proxy env vars so SSRF checks apply to direct targets.
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var safeIP net.IP
			for _, ipAddr := range ips {
				if !isBlockedIP(ipAddr.IP) {
					safeIP = ipAddr.IP
					break
				}
			}
			if safeIP == nil {
				return nil, fmt.Errorf("%w: resolved address for %q is blocked by SSRF policy", models.ErrInvalidBaseLayerRequest, host)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if _, err := validateSafeExternalURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

func extractURLPlaceholders(rawURL string) []string {
	matches := envPlaceholderRe.FindAllStringSubmatch(rawURL, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		name := m[1]
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			out = append(out, name)
		}
	}
	return out
}

func resolveCredentialPlaceholders(rawURL string, creds map[string]string) (resolvedURL string, allVars []string, unresolved []string) {
	allVars = extractURLPlaceholders(rawURL)
	if len(allVars) == 0 {
		return rawURL, nil, nil
	}
	resolvedURL = envPlaceholderRe.ReplaceAllStringFunc(rawURL, func(full string) string {
		sub := envPlaceholderRe.FindStringSubmatch(full)
		if len(sub) < 2 {
			return full
		}
		key := sub[1]
		if creds != nil {
			if val, ok := creds[key]; ok && strings.TrimSpace(val) != "" {
				return url.QueryEscape(strings.TrimSpace(val))
			}
		}
		if envVal := strings.TrimSpace(os.Getenv(key)); envVal != "" {
			return url.QueryEscape(envVal)
		}
		return full
	})
	unresolvedSet := make(map[string]struct{})
	for _, name := range allVars {
		hasVal := false
		if creds != nil && strings.TrimSpace(creds[name]) != "" {
			hasVal = true
		} else if strings.TrimSpace(os.Getenv(name)) != "" {
			hasVal = true
		}
		if !hasVal {
			if _, dup := unresolvedSet[name]; !dup {
				unresolvedSet[name] = struct{}{}
				unresolved = append(unresolved, name)
			}
		}
	}
	return resolvedURL, allVars, unresolved
}

func inferDefaultNameFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "External Tile Layer"
	}
	cleanPath := strings.Trim(u.Path, "/")
	if cleanPath != "" {
		parts := strings.Split(cleanPath, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			seg := parts[i]
			if seg == "" || strings.Contains(seg, "{") || strings.EqualFold(seg, "tiles") || strings.EqualFold(seg, "wms") || strings.EqualFold(seg, "wmts") {
				continue
			}
			seg = strings.TrimSuffix(seg, path.Ext(seg))
			if seg != "" {
				return fmt.Sprintf("%s (%s)", seg, u.Hostname())
			}
		}
	}
	if u.Hostname() != "" {
		return u.Hostname()
	}
	return "External Tile Layer"
}

func detectLinkSourceType(rawURL string) string {
	lower := strings.ToLower(rawURL)
	if strings.Contains(lower, "{z}") && strings.Contains(lower, "{x}") && (strings.Contains(lower, "{y}") || strings.Contains(lower, "{-y}")) {
		return "xyz"
	}
	u, err := url.Parse(rawURL)
	if err == nil {
		q := u.Query()
		for k, vals := range q {
			lk := strings.ToLower(k)
			lv := strings.ToLower(strings.Join(vals, ","))
			if lk == "service" {
				if strings.Contains(lv, "wmts") {
					return "wmts"
				}
				if strings.Contains(lv, "wms") {
					return "wms"
				}
			}
			if lk == "request" {
				if strings.Contains(lv, "gettile") {
					return "wmts"
				}
				if strings.Contains(lv, "getmap") || strings.Contains(lv, "getfeatureinfo") {
					return "wms"
				}
			}
		}
	}
	if strings.Contains(lower, "{tilematrix}") || strings.Contains(lower, "wmtscapabilities") || strings.Contains(lower, "/wmts") {
		return "wmts"
	}
	if strings.Contains(lower, "{bbox-epsg-3857}") || strings.Contains(lower, "/wms") {
		return "wms"
	}
	return ""
}

func buildCapabilitiesURL(rawURL, serviceType string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	lowerPath := strings.ToLower(u.Path)
	if strings.HasSuffix(lowerPath, ".xml") || strings.Contains(lowerPath, "wmtscapabilities") {
		return u.String()
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if lk == "request" || lk == "service" || lk == "bbox" || lk == "width" || lk == "height" || lk == "layers" || lk == "format" || lk == "srs" || lk == "crs" || lk == "styles" {
			q.Del(k)
		}
	}
	q.Set("SERVICE", strings.ToUpper(serviceType))
	q.Set("REQUEST", "GetCapabilities")
	u.RawQuery = q.Encode()
	return u.String()
}

func extractRequiredQueryParams(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	var params []string
	for k := range u.Query() {
		params = append(params, k)
	}
	return params
}

func extractBaseLayerExternalTileURL(bl *models.BaseLayer) string {
	if bl == nil {
		return ""
	}
	candidates := []string{strings.TrimSpace(bl.TileURL)}
	if bl.RenderingSource != nil {
		for _, k := range []string{"tile_url", "tile_url_template"} {
			if raw, ok := bl.RenderingSource[k].(string); ok {
				candidates = append(candidates, strings.TrimSpace(raw))
			}
		}
	}
	for _, c := range candidates {
		lc := strings.ToLower(c)
		if strings.HasPrefix(lc, "http://") || strings.HasPrefix(lc, "https://") {
			return c
		}
	}
	return ""
}

func (s *BaseLayerService) resolveSourceBaseLayerToLink(ctx context.Context, userID, sourceBaseLayerID string) (rawURL, sourceType, layerName, crs, defaultName string, bounds []float64, err error) {
	bl, err := s.GetBaseLayer(ctx, userID, strings.TrimSpace(sourceBaseLayerID))
	if err != nil {
		return "", "", "", "", "", nil, err
	}
	if bl.ID == models.BaseLayerIDMapplsUjjainCCTV {
		endpoint := ujjainWMSBaseEndpoint()
		if endpoint == "" {
			return "", "", "", "", "", nil, fmt.Errorf("%w: VITE_UJJAIN_LAYER_URL is not configured", models.ErrInvalidBaseLayerRequest)
		}
		return endpoint, "wms", ujjainWMSLayerID(), "EPSG:3857", bl.Name, bl.Extent, nil
	}
	if bl.ID == models.BaseLayerTypeWorldMap {
		return s.defaultTileURL(), "xyz", "", "EPSG:3857", bl.Name, bl.Extent, nil
	}
	if existingCfg, ok := getLinkConfig(bl.ID); ok {
		return existingCfg.RawURL, existingCfg.SourceType, existingCfg.LayerName, existingCfg.CRS, bl.Name, bl.Extent, nil
	}
	if extURL := extractBaseLayerExternalTileURL(bl); extURL != "" {
		st := strings.ToLower(strings.TrimSpace(bl.SourceType))
		if st != "xyz" && st != "wmts" && st != "wms" {
			st = detectLinkSourceType(extURL)
		}
		if st == "" {
			st = "xyz"
		}
		return extURL, st, "", bl.SourceCRS, bl.Name, bl.Extent, nil
	}
	return "", "", "", "", "", nil, fmt.Errorf("%w: workspace base layer %q does not have an external tile service URL", models.ErrInvalidBaseLayerRequest, bl.Name)
}

// AnalyzeLinkSource inspects an external XYZ, WMTS, or WMS URL (or an active workspace base layer) without persisting it.
func (s *BaseLayerService) AnalyzeLinkSource(ctx context.Context, userID string, req models.LinkAnalyzeRequest) (*models.LinkAnalysisResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rawURL := strings.TrimSpace(req.URL)
	var forcedSourceType, forcedLayerName, forcedCRS, forcedDefaultName string
	var forcedBounds []float64
	fromWorkspaceLayer := false
	if rawURL == "" && strings.TrimSpace(req.SourceBaseLayerID) != "" {
		var rErr error
		rawURL, forcedSourceType, forcedLayerName, forcedCRS, forcedDefaultName, forcedBounds, rErr = s.resolveSourceBaseLayerToLink(ctx, userID, req.SourceBaseLayerID)
		if rErr != nil {
			return nil, rErr
		}
		fromWorkspaceLayer = true
	}
	if _, err := validateSafeExternalURL(rawURL); err != nil {
		return nil, err
	}

	resolvedURL, allPlaceholders, unresolvedVars := resolveCredentialPlaceholders(rawURL, req.Credentials)
	displayNormalized := rawURL
	if fromWorkspaceLayer && strings.TrimSpace(req.SourceBaseLayerID) == models.BaseLayerIDMapplsUjjainCCTV {
		displayNormalized = "workspace://" + models.BaseLayerIDMapplsUjjainCCTV
	}
	defName := inferDefaultNameFromURL(rawURL)
	if forcedDefaultName != "" {
		defName = forcedDefaultName
	}
	res := &models.LinkAnalysisResult{
		NormalizedURL:       displayNormalized,
		DefaultName:         defName,
		RequiredParameters:  extractRequiredQueryParams(rawURL),
		Placeholders:        allPlaceholders,
		UnresolvedVariables: unresolvedVars,
		RequiresAuth:        len(unresolvedVars) > 0,
	}
	if len(forcedBounds) == 4 {
		res.Bounds = append([]float64(nil), forcedBounds...)
	}
	if forcedCRS != "" {
		res.SupportedCRS = []string{forcedCRS}
	}
	if forcedLayerName != "" {
		res.Layers = []models.LinkLayerOption{{ID: forcedLayerName, Name: forcedLayerName, Title: forcedLayerName}}
	}
	if len(unresolvedVars) > 0 {
		res.AuthHint = fmt.Sprintf("Provide values for unresolved URL variables: %s", strings.Join(unresolvedVars, ", "))
	}

	sourceType := forcedSourceType
	if sourceType == "" {
		sourceType = detectLinkSourceType(rawURL)
	}
	if fromWorkspaceLayer && strings.TrimSpace(req.SourceBaseLayerID) == models.BaseLayerIDMapplsUjjainCCTV {
		res.SourceType = "wms"
		res.SupportedFormats = []string{"image/png"}
		res.SupportedCRS = []string{"EPSG:3857"}
		minZ, maxZ := 0, 21
		res.MinZoom = &minZ
		res.MaxZoom = &maxZ
		res.ProbeStatus = http.StatusOK
		res.ProbeContentType = "image/png"
		res.ProbeReachable = true
		return res, nil
	}
	if sourceType == "" {
		// Probe WMTS GetCapabilities first, then WMS GetCapabilities if URL has no template tokens.
		if len(unresolvedVars) == 0 {
			if capURL := buildCapabilitiesURL(resolvedURL, "WMTS"); capURL != "" {
				if data, ct, status, fetchErr := fetchLinkCapabilities(ctx, capURL, req.Credentials); fetchErr == nil && status == http.StatusOK && looksLikeCapabilitiesXML(data, "wmts") {
					sourceType = "wmts"
					res.CapabilitiesURL = buildCapabilitiesURL(rawURL, "WMTS")
					res.ProbeStatus = status
					res.ProbeContentType = ct
					res.ProbeReachable = true
					applyWMTSCapabilitiesToResult(data, res)
				}
			}
			if sourceType == "" {
				if capURL := buildCapabilitiesURL(resolvedURL, "WMS"); capURL != "" {
					if data, ct, status, fetchErr := fetchLinkCapabilities(ctx, capURL, req.Credentials); fetchErr == nil && status == http.StatusOK && looksLikeCapabilitiesXML(data, "wms") {
						sourceType = "wms"
						res.CapabilitiesURL = buildCapabilitiesURL(rawURL, "WMS")
						res.ProbeStatus = status
						res.ProbeContentType = ct
						res.ProbeReachable = true
						applyWMSCapabilitiesToResult(data, res)
					}
				}
			}
		}
		if sourceType == "" {
			return nil, fmt.Errorf("%w: could not identify URL as XYZ ({z}/{x}/{y}), WMTS, or WMS service", models.ErrInvalidBaseLayerRequest)
		}
		res.SourceType = sourceType
		return res, nil
	}

	res.SourceType = sourceType
	switch sourceType {
	case "xyz":
		analyzeXYZSource(ctx, resolvedURL, req.Credentials, res)
	case "wmts":
		analyzeWMTSSource(ctx, rawURL, resolvedURL, req.Credentials, res)
	case "wms":
		analyzeWMSSource(ctx, rawURL, resolvedURL, req.Credentials, res)
	}
	return res, nil
}

func analyzeXYZSource(ctx context.Context, resolvedURL string, creds map[string]string, res *models.LinkAnalysisResult) {
	lower := strings.ToLower(resolvedURL)
	switch {
	case strings.Contains(lower, ".webp"):
		res.SupportedFormats = []string{"image/webp"}
	case strings.Contains(lower, ".jpg") || strings.Contains(lower, ".jpeg"):
		res.SupportedFormats = []string{"image/jpeg"}
	case strings.Contains(lower, ".pbf") || strings.Contains(lower, ".mvt"):
		res.SupportedFormats = []string{"application/x-protobuf"}
	default:
		res.SupportedFormats = []string{"image/png"}
	}
	res.SupportedCRS = []string{"EPSG:3857"}
	minZ, maxZ := 0, 19
	res.MinZoom = &minZ
	res.MaxZoom = &maxZ
	res.Bounds = []float64{-180, -85.05112878, 180, 85.05112878}

	if len(res.UnresolvedVariables) > 0 {
		res.Warnings = append(res.Warnings, "Skipped live XYZ probe until required credential variables are provided.")
		return
	}

	probeURL := strings.NewReplacer(
		"{s}", "a",
		"{z}", "2",
		"{x}", "2",
		"{y}", "1",
		"{-y}", "2",
	).Replace(resolvedURL)

	client := NewSSRFSafeHTTPClient(linkRequestTimeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Failed to build probe request: %v", err))
		return
	}
	applyAuthHeaders(httpReq, creds)
	resp, err := client.Do(httpReq)
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Probe request failed: %v", err))
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, linkProbeMaxBytes))

	res.ProbeStatus = resp.StatusCode
	res.ProbeContentType = resp.Header.Get("Content-Type")
	res.ProbeReachable = resp.StatusCode >= 200 && resp.StatusCode < 300
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		res.RequiresAuth = true
		res.AuthHint = fmt.Sprintf("Upstream returned HTTP %d; provide credentials/headers JSON.", resp.StatusCode)
	}
	if res.ProbeContentType != "" {
		ct := strings.TrimSpace(strings.Split(res.ProbeContentType, ";")[0])
		if ct != "" {
			res.SupportedFormats = []string{ct}
		}
	}
}

func analyzeWMTSSource(ctx context.Context, rawURL, resolvedURL string, creds map[string]string, res *models.LinkAnalysisResult) {
	res.SupportedCRS = []string{"EPSG:3857"}
	if len(res.UnresolvedVariables) > 0 {
		res.Warnings = append(res.Warnings, "Skipped WMTS GetCapabilities fetch until required credential variables are provided.")
		return
	}
	capURL := buildCapabilitiesURL(resolvedURL, "WMTS")
	res.CapabilitiesURL = buildCapabilitiesURL(rawURL, "WMTS")
	data, ct, status, err := fetchLinkCapabilities(ctx, capURL, creds)
	res.ProbeStatus = status
	res.ProbeContentType = ct
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("WMTS GetCapabilities unreachable: %v", err))
		return
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		res.RequiresAuth = true
		res.AuthHint = fmt.Sprintf("WMTS endpoint returned HTTP %d; authentication required.", status)
		return
	}
	res.ProbeReachable = status >= 200 && status < 300
	if status == http.StatusOK && looksLikeCapabilitiesXML(data, "wmts") {
		applyWMTSCapabilitiesToResult(data, res)
	}
}

func analyzeWMSSource(ctx context.Context, rawURL, resolvedURL string, creds map[string]string, res *models.LinkAnalysisResult) {
	if u, err := url.Parse(rawURL); err == nil {
		q := u.Query()
		if layersParam := firstQueryCI(q, "layers"); layersParam != "" {
			for _, name := range strings.Split(layersParam, ",") {
				name = strings.TrimSpace(name)
				if name != "" {
					res.Layers = append(res.Layers, models.LinkLayerOption{ID: name, Name: name, Title: name})
				}
			}
			res.DefaultName = strings.Split(layersParam, ",")[0]
		}
		if fmtParam := firstQueryCI(q, "format"); fmtParam != "" {
			res.SupportedFormats = []string{fmtParam}
		}
		if srsParam := firstQueryCI(q, "srs", "crs"); srsParam != "" {
			res.SupportedCRS = []string{strings.ToUpper(srsParam)}
		}
	}
	if len(res.UnresolvedVariables) > 0 {
		res.Warnings = append(res.Warnings, "Skipped WMS GetCapabilities fetch until required credential variables are provided.")
		return
	}
	capURL := buildCapabilitiesURL(resolvedURL, "WMS")
	res.CapabilitiesURL = buildCapabilitiesURL(rawURL, "WMS")
	data, ct, status, err := fetchLinkCapabilities(ctx, capURL, creds)
	res.ProbeStatus = status
	res.ProbeContentType = ct
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("WMS GetCapabilities unreachable: %v", err))
		return
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		res.RequiresAuth = true
		res.AuthHint = fmt.Sprintf("WMS endpoint returned HTTP %d; authentication required.", status)
		return
	}
	res.ProbeReachable = status >= 200 && status < 300
	if status == http.StatusOK && looksLikeCapabilitiesXML(data, "wms") {
		applyWMSCapabilitiesToResult(data, res)
	}
	if len(res.SupportedCRS) == 0 {
		res.SupportedCRS = []string{"EPSG:3857", "EPSG:4326"}
	}
	if len(res.SupportedFormats) == 0 {
		res.SupportedFormats = []string{"image/png"}
	}
}

func applyAuthHeaders(req *http.Request, creds map[string]string) {
	if req == nil {
		return
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "VeracityMaps/1.0 (+https://github.com/malikharman0823/veracity-maps)")
	}
	if len(creds) == 0 {
		return
	}
	if auth, ok := creds["Authorization"]; ok && strings.TrimSpace(auth) != "" {
		req.Header.Set("Authorization", strings.TrimSpace(auth))
	} else if auth, ok := creds["authorization"]; ok && strings.TrimSpace(auth) != "" {
		req.Header.Set("Authorization", strings.TrimSpace(auth))
	} else if tok, ok := creds["BEARER_TOKEN"]; ok && strings.TrimSpace(tok) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(tok))
	}
}

func fetchLinkCapabilities(ctx context.Context, capURL string, creds map[string]string) ([]byte, string, int, error) {
	client := NewSSRFSafeHTTPClient(linkRequestTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, capURL, nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("Accept", "application/xml, text/xml, */*")
	applyAuthHeaders(req, creds)
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, linkCapabilitiesMaxBytes))
	if err != nil {
		return nil, resp.Header.Get("Content-Type"), resp.StatusCode, err
	}
	return body, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}

func looksLikeCapabilitiesXML(data []byte, kind string) bool {
	s := strings.ToLower(string(data))
	if kind == "wmts" {
		return strings.Contains(s, "capabilities") && (strings.Contains(s, "tilematrixset") || strings.Contains(s, "wmts"))
	}
	if kind == "wms" {
		return strings.Contains(s, "wms_capabilities") || strings.Contains(s, "wmt_ms_capabilities")
	}
	return false
}

func firstQueryCI(q url.Values, keys ...string) string {
	for _, want := range keys {
		for k, vals := range q {
			if strings.EqualFold(k, want) && len(vals) > 0 && strings.TrimSpace(vals[0]) != "" {
				return strings.TrimSpace(vals[0])
			}
		}
	}
	return ""
}

// WMTS Capabilities XML structs (namespace-agnostic via local element names).
type wmtsCapabilitiesXML struct {
	ServiceIdentification struct {
		Title string `xml:"Title"`
	} `xml:"ServiceIdentification"`
	Contents struct {
		Layers []struct {
			Title            string   `xml:"Title"`
			Abstract         string   `xml:"Abstract"`
			Identifier       string   `xml:"Identifier"`
			Formats          []string `xml:"Format"`
			WGS84BoundingBox struct {
				LowerCorner string `xml:"LowerCorner"`
				UpperCorner string `xml:"UpperCorner"`
			} `xml:"WGS84BoundingBox"`
			TileMatrixSetLinks []struct {
				TileMatrixSet string `xml:"TileMatrixSet"`
			} `xml:"TileMatrixSetLink"`
			Styles []struct {
				Identifier string `xml:"Identifier"`
			} `xml:"Style"`
		} `xml:"Layer"`
		TileMatrixSets []struct {
			Identifier   string `xml:"Identifier"`
			SupportedCRS string `xml:"SupportedCRS"`
			TileMatrices []struct {
				Identifier       string  `xml:"Identifier"`
				ScaleDenominator float64 `xml:"ScaleDenominator"`
			} `xml:"TileMatrix"`
		} `xml:"TileMatrixSet"`
	} `xml:"Contents"`
}

func applyWMTSCapabilitiesToResult(data []byte, res *models.LinkAnalysisResult) {
	var parsed wmtsCapabilitiesXML
	if err := xml.Unmarshal(data, &parsed); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Failed to parse WMTS Capabilities XML: %v", err))
		return
	}
	if title := strings.TrimSpace(parsed.ServiceIdentification.Title); title != "" {
		res.DefaultName = title
	}
	fmtSet := make(map[string]struct{})
	crsSet := make(map[string]struct{})
	for _, l := range parsed.Contents.Layers {
		opt := LinkLayerOptionFromWMTS(l.Identifier, l.Title, l.Abstract, l.Formats, l.WGS84BoundingBox.LowerCorner, l.WGS84BoundingBox.UpperCorner)
		for _, link := range l.TileMatrixSetLinks {
			if id := strings.TrimSpace(link.TileMatrixSet); id != "" {
				opt.TileMatrixSets = append(opt.TileMatrixSets, id)
			}
		}
		for _, st := range l.Styles {
			if id := strings.TrimSpace(st.Identifier); id != "" {
				opt.Styles = append(opt.Styles, id)
			}
		}
		for _, f := range opt.Formats {
			fmtSet[f] = struct{}{}
		}
		if len(res.Bounds) != 4 && len(opt.Bounds) == 4 {
			res.Bounds = opt.Bounds
		}
		res.Layers = append(res.Layers, opt)
	}
	if len(res.Layers) > 0 && res.Layers[0].Title != "" && parsed.ServiceIdentification.Title == "" {
		res.DefaultName = res.Layers[0].Title
	}
	var minZPtr, maxZPtr *int
	for _, tms := range parsed.Contents.TileMatrixSets {
		set := models.LinkTileMatrixSet{
			Identifier:   strings.TrimSpace(tms.Identifier),
			SupportedCRS: strings.TrimSpace(tms.SupportedCRS),
		}
		if set.SupportedCRS != "" {
			crsSet[set.SupportedCRS] = struct{}{}
		}
		for _, tm := range tms.TileMatrices {
			id := strings.TrimSpace(tm.Identifier)
			if id != "" {
				set.MatrixIDs = append(set.MatrixIDs, id)
			}
			if z, err := strconv.Atoi(id); err == nil {
				if set.MinZoom == nil || z < *set.MinZoom {
					v := z
					set.MinZoom = &v
				}
				if set.MaxZoom == nil || z > *set.MaxZoom {
					v := z
					set.MaxZoom = &v
				}
			} else if tm.ScaleDenominator > 0 {
				zApprox := int(math.Round(math.Log2(559082264.0287178 / tm.ScaleDenominator)))
				if zApprox >= 0 && zApprox <= 22 {
					if set.MinZoom == nil || zApprox < *set.MinZoom {
						v := zApprox
						set.MinZoom = &v
					}
					if set.MaxZoom == nil || zApprox > *set.MaxZoom {
						v := zApprox
						set.MaxZoom = &v
					}
				}
			}
		}
		if set.MinZoom != nil && (minZPtr == nil || *set.MinZoom < *minZPtr) {
			v := *set.MinZoom
			minZPtr = &v
		}
		if set.MaxZoom != nil && (maxZPtr == nil || *set.MaxZoom > *maxZPtr) {
			v := *set.MaxZoom
			maxZPtr = &v
		}
		res.TileMatrixSets = append(res.TileMatrixSets, set)
	}
	for f := range fmtSet {
		res.SupportedFormats = append(res.SupportedFormats, f)
	}
	for c := range crsSet {
		res.SupportedCRS = append(res.SupportedCRS, c)
	}
	if minZPtr != nil {
		res.MinZoom = minZPtr
	}
	if maxZPtr != nil {
		res.MaxZoom = maxZPtr
	}
}

func LinkLayerOptionFromWMTS(id, title, abstract string, formats []string, lowerCorner, upperCorner string) models.LinkLayerOption {
	opt := models.LinkLayerOption{
		ID:       strings.TrimSpace(id),
		Name:     strings.TrimSpace(id),
		Title:    strings.TrimSpace(title),
		Abstract: strings.TrimSpace(abstract),
	}
	for _, f := range formats {
		if tf := strings.TrimSpace(f); tf != "" {
			opt.Formats = append(opt.Formats, tf)
		}
	}
	lc := strings.Fields(lowerCorner)
	uc := strings.Fields(upperCorner)
	if len(lc) == 2 && len(uc) == 2 {
		w, e1 := strconv.ParseFloat(lc[0], 64)
		s, e2 := strconv.ParseFloat(lc[1], 64)
		e, e3 := strconv.ParseFloat(uc[0], 64)
		n, e4 := strconv.ParseFloat(uc[1], 64)
		if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
			opt.Bounds = []float64{w, s, e, n}
		}
	}
	return opt
}

// WMS Capabilities XML structs (covers WMS 1.1.1 & 1.3.0).
type wmsLayerXML struct {
	Name      string        `xml:"Name"`
	Title     string        `xml:"Title"`
	Abstract  string        `xml:"Abstract"`
	SRS       []string      `xml:"SRS"`
	CRS       []string      `xml:"CRS"`
	LatLonBox *wmsBBoxAttr  `xml:"LatLonBoundingBox"`
	EXGeoBox  *wmsEXGeoXML  `xml:"EX_GeographicBoundingBox"`
	Styles    []wmsStyleXML `xml:"Style"`
	SubLayers []wmsLayerXML `xml:"Layer"`
}

type wmsBBoxAttr struct {
	MinX string `xml:"minx,attr"`
	MinY string `xml:"miny,attr"`
	MaxX string `xml:"maxx,attr"`
	MaxY string `xml:"maxy,attr"`
}

type wmsEXGeoXML struct {
	West  string `xml:"westBoundLongitude"`
	East  string `xml:"eastBoundLongitude"`
	South string `xml:"southBoundLatitude"`
	North string `xml:"northBoundLatitude"`
}

type wmsStyleXML struct {
	Name string `xml:"Name"`
}

type wmsCapabilitiesXML struct {
	Service struct {
		Title string `xml:"Title"`
	} `xml:"Service"`
	Capability struct {
		Request struct {
			GetMap struct {
				Formats []string `xml:"Format"`
			} `xml:"GetMap"`
		} `xml:"Request"`
		Layer *wmsLayerXML `xml:"Layer"`
	} `xml:"Capability"`
}

func applyWMSCapabilitiesToResult(data []byte, res *models.LinkAnalysisResult) {
	var parsed wmsCapabilitiesXML
	if err := xml.Unmarshal(data, &parsed); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Failed to parse WMS Capabilities XML: %v", err))
		return
	}
	if title := strings.TrimSpace(parsed.Service.Title); title != "" {
		res.DefaultName = title
	}
	if len(parsed.Capability.Request.GetMap.Formats) > 0 {
		res.SupportedFormats = nil
		for _, f := range parsed.Capability.Request.GetMap.Formats {
			if tf := strings.TrimSpace(f); tf != "" {
				res.SupportedFormats = append(res.SupportedFormats, tf)
			}
		}
	}
	crsSet := make(map[string]struct{})
	var collect func(l *wmsLayerXML, inheritedCRS []string)
	collect = func(l *wmsLayerXML, inheritedCRS []string) {
		if l == nil {
			return
		}
		mergedCRS := append([]string(nil), inheritedCRS...)
		for _, c := range append(append([]string(nil), l.SRS...), l.CRS...) {
			tc := strings.TrimSpace(c)
			if tc != "" {
				mergedCRS = append(mergedCRS, tc)
				crsSet[tc] = struct{}{}
			}
		}
		if name := strings.TrimSpace(l.Name); name != "" {
			opt := models.LinkLayerOption{
				ID:       name,
				Name:     name,
				Title:    strings.TrimSpace(l.Title),
				Abstract: strings.TrimSpace(l.Abstract),
				CRS:      mergedCRS,
				Formats:  append([]string(nil), res.SupportedFormats...),
			}
			for _, st := range l.Styles {
				if sn := strings.TrimSpace(st.Name); sn != "" {
					opt.Styles = append(opt.Styles, sn)
				}
			}
			if l.EXGeoBox != nil {
				w, e1 := strconv.ParseFloat(strings.TrimSpace(l.EXGeoBox.West), 64)
				s, e2 := strconv.ParseFloat(strings.TrimSpace(l.EXGeoBox.South), 64)
				e, e3 := strconv.ParseFloat(strings.TrimSpace(l.EXGeoBox.East), 64)
				n, e4 := strconv.ParseFloat(strings.TrimSpace(l.EXGeoBox.North), 64)
				if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
					opt.Bounds = []float64{w, s, e, n}
				}
			} else if l.LatLonBox != nil {
				w, e1 := strconv.ParseFloat(strings.TrimSpace(l.LatLonBox.MinX), 64)
				s, e2 := strconv.ParseFloat(strings.TrimSpace(l.LatLonBox.MinY), 64)
				e, e3 := strconv.ParseFloat(strings.TrimSpace(l.LatLonBox.MaxX), 64)
				n, e4 := strconv.ParseFloat(strings.TrimSpace(l.LatLonBox.MaxY), 64)
				if e1 == nil && e2 == nil && e3 == nil && e4 == nil {
					opt.Bounds = []float64{w, s, e, n}
				}
			}
			if len(res.Bounds) != 4 && len(opt.Bounds) == 4 {
				res.Bounds = opt.Bounds
			}
			res.Layers = append(res.Layers, opt)
		}
		for i := range l.SubLayers {
			collect(&l.SubLayers[i], mergedCRS)
		}
	}
	collect(parsed.Capability.Layer, nil)
	if len(crsSet) > 0 {
		res.SupportedCRS = make([]string, 0, len(crsSet))
		for c := range crsSet {
			res.SupportedCRS = append(res.SupportedCRS, c)
		}
	}
}
