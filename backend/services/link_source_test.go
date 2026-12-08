package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
)

func withLoopbackLinkTestsAllowed(t *testing.T) {
	t.Helper()
	prev := allowLoopbackLinkTests
	allowLoopbackLinkTests = true
	t.Cleanup(func() { allowLoopbackLinkTests = prev })
}

func TestAnalyzeLinkSource_SSRFBlocked(t *testing.T) {
	svc := NewBaseLayerService(nil, nil, nil, nil)
	blocked := []string{
		"file:///etc/passwd",
		"ftp://example.com/tiles/{z}/{x}/{y}.png",
		"http://localhost:8000/tiles/{z}/{x}/{y}.png",
		"http://127.0.0.1:8080/tiles/{z}/{x}/{y}.png",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.5/wms?SERVICE=WMS&REQUEST=GetCapabilities",
		"http://192.168.1.10/tiles/{z}/{x}/{y}.png",
	}
	for _, raw := range blocked {
		_, err := svc.AnalyzeLinkSource(context.Background(), "standalone", models.LinkAnalyzeRequest{URL: raw})
		if err == nil {
			t.Fatalf("expected SSRF/scheme rejection for %q, got nil", raw)
		}
	}
}

func TestAnalyzeLinkSource_XYZAndPlaceholders(t *testing.T) {
	withLoopbackLinkTestsAllowed(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "secret123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	}))
	defer srv.Close()

	svc := NewBaseLayerService(nil, nil, nil, nil)
	rawURL := srv.URL + "/tiles/{z}/{x}/{y}.png?key=${API_KEY}"

	// Without credentials: should detect unresolved ${API_KEY} and requires_auth=true
	res1, err := svc.AnalyzeLinkSource(context.Background(), "standalone", models.LinkAnalyzeRequest{URL: rawURL})
	if err != nil {
		t.Fatalf("AnalyzeLinkSource failed: %v", err)
	}
	if res1.SourceType != "xyz" {
		t.Fatalf("expected source_type=xyz, got %q", res1.SourceType)
	}
	if !res1.RequiresAuth || len(res1.UnresolvedVariables) != 1 || res1.UnresolvedVariables[0] != "API_KEY" {
		t.Fatalf("expected unresolved API_KEY auth requirement, got requires_auth=%v unresolved=%v", res1.RequiresAuth, res1.UnresolvedVariables)
	}

	// With credentials: should resolve placeholder, probe 200 image/png, and NOT leak secret in NormalizedURL
	res2, err := svc.AnalyzeLinkSource(context.Background(), "standalone", models.LinkAnalyzeRequest{
		URL:         rawURL,
		Credentials: map[string]string{"API_KEY": "secret123"},
	})
	if err != nil {
		t.Fatalf("AnalyzeLinkSource with creds failed: %v", err)
	}
	if strings.Contains(res2.NormalizedURL, "secret123") {
		t.Fatalf("secret leaked in NormalizedURL: %q", res2.NormalizedURL)
	}
	if !res2.ProbeReachable || res2.ProbeStatus != http.StatusOK || res2.ProbeContentType != "image/png" {
		t.Fatalf("unexpected probe result: reachable=%v status=%d ct=%q", res2.ProbeReachable, res2.ProbeStatus, res2.ProbeContentType)
	}
}

func TestAnalyzeLinkSource_WMTSCapabilities(t *testing.T) {
	withLoopbackLinkTestsAllowed(t)
	wmtsXML := `<?xml version="1.0" encoding="UTF-8"?>
<Capabilities xmlns="http://www.opengis.net/wmts/1.0" xmlns:ows="http://www.opengis.net/ows/1.1" version="1.0.0">
  <ows:ServiceIdentification>
    <ows:Title>City Orthophoto WMTS</ows:Title>
  </ows:ServiceIdentification>
  <Contents>
    <Layer>
      <ows:Title>Ortho 2026</ows:Title>
      <ows:Identifier>ortho_2026</ows:Identifier>
      <ows:WGS84BoundingBox>
        <ows:LowerCorner>77.10 28.50</ows:LowerCorner>
        <ows:UpperCorner>77.30 28.70</ows:UpperCorner>
      </ows:WGS84BoundingBox>
      <Format>image/png</Format>
      <TileMatrixSetLink><TileMatrixSet>GoogleMapsCompatible</TileMatrixSet></TileMatrixSetLink>
    </Layer>
    <TileMatrixSet>
      <ows:Identifier>GoogleMapsCompatible</ows:Identifier>
      <ows:SupportedCRS>EPSG:3857</ows:SupportedCRS>
      <TileMatrix><ows:Identifier>10</ows:Identifier></TileMatrix>
      <TileMatrix><ows:Identifier>18</ows:Identifier></TileMatrix>
    </TileMatrixSet>
  </Contents>
</Capabilities>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(wmtsXML))
	}))
	defer srv.Close()

	svc := NewBaseLayerService(nil, nil, nil, nil)
	res, err := svc.AnalyzeLinkSource(context.Background(), "standalone", models.LinkAnalyzeRequest{
		URL: srv.URL + "/wmts?SERVICE=WMTS&REQUEST=GetCapabilities",
	})
	if err != nil {
		t.Fatalf("AnalyzeLinkSource WMTS failed: %v", err)
	}
	if res.SourceType != "wmts" {
		t.Fatalf("expected wmts, got %q", res.SourceType)
	}
	if res.DefaultName != "City Orthophoto WMTS" {
		t.Fatalf("unexpected DefaultName: %q", res.DefaultName)
	}
	if len(res.Layers) != 1 || res.Layers[0].ID != "ortho_2026" {
		t.Fatalf("unexpected layers: %+v", res.Layers)
	}
	if len(res.TileMatrixSets) != 1 || res.TileMatrixSets[0].Identifier != "GoogleMapsCompatible" {
		t.Fatalf("unexpected tile matrix sets: %+v", res.TileMatrixSets)
	}
	if res.MinZoom == nil || *res.MinZoom != 10 || res.MaxZoom == nil || *res.MaxZoom != 18 {
		t.Fatalf("unexpected zoom range: min=%v max=%v", res.MinZoom, res.MaxZoom)
	}
	if len(res.Bounds) != 4 || res.Bounds[0] != 77.10 || res.Bounds[3] != 28.70 {
		t.Fatalf("unexpected bounds: %v", res.Bounds)
	}
}

func TestAnalyzeLinkSource_WMSCapabilities(t *testing.T) {
	withLoopbackLinkTestsAllowed(t)
	wmsXML := `<?xml version="1.0" encoding="UTF-8"?>
<WMS_Capabilities version="1.3.0">
  <Service><Title>Regional Parcel WMS</Title></Service>
  <Capability>
    <Request><GetMap><Format>image/png</Format><Format>image/jpeg</Format></GetMap></Request>
    <Layer>
      <CRS>EPSG:3857</CRS>
      <CRS>EPSG:4326</CRS>
      <Layer>
        <Name>parcels</Name>
        <Title>Land Parcels</Title>
        <EX_GeographicBoundingBox>
          <westBoundLongitude>75.70</westBoundLongitude>
          <eastBoundLongitude>75.90</eastBoundLongitude>
          <southBoundLatitude>23.10</southBoundLatitude>
          <northBoundLatitude>23.25</northBoundLatitude>
        </EX_GeographicBoundingBox>
      </Layer>
    </Layer>
  </Capability>
</WMS_Capabilities>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(wmsXML))
	}))
	defer srv.Close()

	svc := NewBaseLayerService(nil, nil, nil, nil)
	res, err := svc.AnalyzeLinkSource(context.Background(), "standalone", models.LinkAnalyzeRequest{
		URL: srv.URL + "/wms?SERVICE=WMS&REQUEST=GetCapabilities",
	})
	if err != nil {
		t.Fatalf("AnalyzeLinkSource WMS failed: %v", err)
	}
	if res.SourceType != "wms" {
		t.Fatalf("expected wms, got %q", res.SourceType)
	}
	if len(res.Layers) != 1 || res.Layers[0].Name != "parcels" {
		t.Fatalf("unexpected WMS layers: %+v", res.Layers)
	}
	if len(res.SupportedFormats) != 2 || res.SupportedFormats[0] != "image/png" {
		t.Fatalf("unexpected WMS formats: %v", res.SupportedFormats)
	}
	if len(res.Bounds) != 4 || res.Bounds[0] != 75.70 || res.Bounds[3] != 23.25 {
		t.Fatalf("unexpected WMS bounds: %v", res.Bounds)
	}
}

func minimalTestPNG() []byte {
	return []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}
}

func TestValidateLinkSource_XYZ_WMTS_WMS_AndFailures(t *testing.T) {
	withLoopbackLinkTestsAllowed(t)
	pngBytes := minimalTestPNG()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/xyz/"):
			if r.URL.Query().Get("token") != "tok_ok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case r.URL.Path == "/wmts":
			if r.URL.Query().Get("REQUEST") != "GetTile" || r.URL.Query().Get("TILEMATRIX") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case r.URL.Path == "/wms":
			if r.URL.Query().Get("REQUEST") != "GetMap" || r.URL.Query().Get("BBOX") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case strings.HasPrefix(r.URL.Path, "/html/"):
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>not a tile</html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := NewBaseLayerService(nil, nil, nil, nil)

	// 1. XYZ missing placeholder credential
	vMissing, err := svc.ValidateLinkSource(context.Background(), "standalone", models.LinkValidateRequest{
		URL: srv.URL + "/xyz/{z}/{x}/{y}.png?token=${API_TOKEN}",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if vMissing.IsValid || !vMissing.RequiresAuth {
		t.Fatalf("expected requires_auth failure, got %+v", vMissing)
	}

	// 2. XYZ valid with credential
	vXYZ, err := svc.ValidateLinkSource(context.Background(), "standalone", models.LinkValidateRequest{
		URL:         srv.URL + "/xyz/{z}/{x}/{y}.png?token=${API_TOKEN}",
		Credentials: map[string]string{"API_TOKEN": "tok_ok"},
	})
	if err != nil || !vXYZ.IsValid || vXYZ.PreviewToken == "" || vXYZ.ImageWidth != 1 {
		t.Fatalf("expected valid XYZ validation, got err=%v res=%+v", err, vXYZ)
	}

	// 3. WMTS GetTile validation
	vWMTS, err := svc.ValidateLinkSource(context.Background(), "standalone", models.LinkValidateRequest{
		URL:           srv.URL + "/wmts",
		SourceType:    "wmts",
		LayerName:     "ortho",
		TileMatrixSet: "GoogleMapsCompatible",
	})
	if err != nil || !vWMTS.IsValid {
		t.Fatalf("expected valid WMTS validation, got err=%v res=%+v", err, vWMTS)
	}

	// 4. WMS GetMap validation
	vWMS, err := svc.ValidateLinkSource(context.Background(), "standalone", models.LinkValidateRequest{
		URL:        srv.URL + "/wms",
		SourceType: "wms",
		LayerName:  "parcels",
		CRS:        "EPSG:3857",
	})
	if err != nil || !vWMS.IsValid {
		t.Fatalf("expected valid WMS validation, got err=%v res=%+v", err, vWMS)
	}

	// 5. Unsupported Content-Type (text/html)
	vHTML, err := svc.ValidateLinkSource(context.Background(), "standalone", models.LinkValidateRequest{
		URL: srv.URL + "/html/{z}/{x}/{y}.png",
	})
	if err != nil || vHTML.IsValid || !strings.Contains(vHTML.Error, "Unsupported content-type") {
		t.Fatalf("expected unsupported content-type rejection, got err=%v res=%+v", err, vHTML)
	}
}

func TestRegisterAndProxyLinkTile_CacheAndCredentials(t *testing.T) {
	withLoopbackLinkTestsAllowed(t)
	pngBytes := minimalTestPNG()
	var hits int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apiKey") != "super_secret_99" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		hits++
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Cache-Control", "public, max-age=60")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	svc := NewBaseLayerService(nil, nil, nil, nil)
	bl, err := svc.RegisterLinkBaseLayer(context.Background(), "standalone", models.LinkRegisterRequest{
		URL:         srv.URL + "/tiles/{z}/{x}/{y}.png?apiKey=${API_KEY}",
		Name:        "Secret XYZ",
		SourceType:  "xyz",
		Credentials: map[string]string{"API_KEY": "super_secret_99"},
	})
	if err != nil {
		t.Fatalf("RegisterLinkBaseLayer failed: %v", err)
	}
	if strings.Contains(bl.TileURL, "super_secret_99") {
		t.Fatalf("secret exposed in TileURL: %q", bl.TileURL)
	}
	if !strings.HasPrefix(bl.TileURL, "/api/base-layers/"+bl.ID+"/tiles/") {
		t.Fatalf("unexpected proxy TileURL: %q", bl.TileURL)
	}

	// First request: MISS -> upstream called once
	data1, ct1, hit1, err := svc.ProxyLinkTile(context.Background(), "standalone", bl.ID, 2, 2, 1, false)
	if err != nil || hit1 || ct1 != "image/png" || len(data1) != len(pngBytes) {
		t.Fatalf("first proxy failed: err=%v hit=%v ct=%q len=%d", err, hit1, ct1, len(data1))
	}
	if hits != 1 {
		t.Fatalf("expected 1 upstream hit, got %d", hits)
	}

	// Second request: HIT -> served from cache without hitting upstream
	_, _, hit2, err := svc.ProxyLinkTile(context.Background(), "standalone", bl.ID, 2, 2, 1, false)
	if err != nil || !hit2 || hits != 1 {
		t.Fatalf("expected cache hit with 1 upstream hit, got err=%v hit=%v hits=%d", err, hit2, hits)
	}

	// Forced revalidation: sends If-None-Match: "v1" -> 304 Not Modified -> cached bytes returned
	data3, _, hit3, err := svc.ProxyLinkTile(context.Background(), "standalone", bl.ID, 2, 2, 1, true)
	if err != nil || !hit3 || len(data3) != len(pngBytes) || hits != 2 {
		t.Fatalf("expected 304 revalidation hit, got err=%v hit=%v len=%d hits=%d", err, hit3, len(data3), hits)
	}

	// DeleteBaseLayer cleans up vault + cache
	if err := svc.DeleteBaseLayer(context.Background(), "standalone", bl.ID); err != nil {
		t.Fatalf("DeleteBaseLayer failed: %v", err)
	}
	if _, _, _, err := svc.ProxyLinkTile(context.Background(), "standalone", bl.ID, 2, 2, 1, false); err == nil {
		t.Fatalf("expected error after deleting base layer")
	}
}

func TestRefreshLinkBaseLayer_ConditionalETag(t *testing.T) {
	withLoopbackLinkTestsAllowed(t)
	pngV1 := minimalTestPNG()
	pngV2 := append([]byte(nil), pngV1...)
	pngV2[len(pngV2)-1] ^= 0x00 // keep valid PNG bytes; change ETag & trigger change via ETag
	currentETag := `"etag-v1"`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == currentETag {
			w.Header().Set("ETag", currentETag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("ETag", currentETag)
		w.Header().Set("Cache-Control", "public, max-age=60")
		if currentETag == `"etag-v2"` {
			_, _ = w.Write(pngV2)
		} else {
			_, _ = w.Write(pngV1)
		}
	}))
	defer srv.Close()

	svc := NewBaseLayerService(nil, nil, nil, nil)
	bl, err := svc.RegisterLinkBaseLayer(context.Background(), "standalone", models.LinkRegisterRequest{
		URL:        srv.URL + "/tiles/{z}/{x}/{y}.png",
		Name:       "Refreshable XYZ",
		SourceType: "xyz",
	})
	if err != nil {
		t.Fatalf("RegisterLinkBaseLayer failed: %v", err)
	}

	// Prime cache with tile (2,2,1)
	if _, _, _, err := svc.ProxyLinkTile(context.Background(), "standalone", bl.ID, 2, 2, 1, false); err != nil {
		t.Fatalf("ProxyLinkTile failed: %v", err)
	}

	// 1. Refresh when upstream returns 304 Not Modified -> unchanged, version stays 1
	st1, bl1, err := svc.RefreshLinkBaseLayer(context.Background(), "standalone", bl.ID, false)
	if err != nil || st1.HasChanges || st1.Status != "unchanged" || st1.RefreshVersion != 1 {
		t.Fatalf("expected unchanged refresh, got err=%v st=%+v", err, st1)
	}
	if !strings.Contains(bl1.TileURL, "?v=1") {
		t.Fatalf("expected ?v=1 on unchanged refresh, got %q", bl1.TileURL)
	}

	// 2. Upstream updates ETag -> Refresh detects change, bumps version to 2
	currentETag = `"etag-v2"`
	st2, bl2, err := svc.RefreshLinkBaseLayer(context.Background(), "standalone", bl.ID, false)
	if err != nil || !st2.HasChanges || st2.Status != "updated" || st2.RefreshVersion != 2 {
		t.Fatalf("expected updated refresh v2, got err=%v st=%+v", err, st2)
	}
	if !strings.Contains(bl2.TileURL, "?v=2") {
		t.Fatalf("expected ?v=2 on updated refresh, got %q", bl2.TileURL)
	}

	// 3. GetLinkRefreshStatus reflects updated version & cached tile
	statusResp, err := svc.GetLinkRefreshStatus(context.Background(), "standalone", bl.ID)
	if err != nil || statusResp.RefreshVersion != 2 || statusResp.CachedTiles < 1 {
		t.Fatalf("unexpected GetLinkRefreshStatus: err=%v st=%+v", err, statusResp)
	}
}
