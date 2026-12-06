package services

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

func intPtr(v int) *int {
	return &v
}

func makeValidPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("failed to encode PNG: %v", err)
	}
	return buf.Bytes()
}

func validBaseRequest() TileURLExportRequest {
	return TileURLExportRequest{
		SourceType:  "xyz",
		Name:        "Test Layer",
		ID:          "test_layer-1",
		URLTemplate: "https://tiles.example.com/{z}/{x}/{y}.png",
		Bounds:      []float64{-0.1, 51.5, 0.0, 51.55},
		MinZoom:     intPtr(10),
		MaxZoom:     intPtr(10),
		TileSize:    256,
		Workers:     2,
	}
}

func TestNormalizeTileURLTemplate(t *testing.T) {
	in := "  https://tiles.example.com/%7Bz%7D/%7bx%7d/%7By%7D.png?key=abc  "
	want := "https://tiles.example.com/{z}/{x}/{y}.png?key=abc"
	if got := NormalizeTileURLTemplate(in); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestValidateTileURLExportRequest(t *testing.T) {
	if err := ValidateTileURLExportRequest(validBaseRequest()); err != nil {
		t.Fatalf("expected valid request to pass, got: %v", err)
	}

	encodedReq := validBaseRequest()
	encodedReq.URLTemplate = "https://tiles.example.com/%7Bz%7D/%7Bx%7D/%7By%7D.png"
	if err := ValidateTileURLExportRequest(encodedReq); err != nil {
		t.Fatalf("expected URL-encoded placeholders to pass, got: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*TileURLExportRequest)
	}{
		{"unsupported source_type", func(r *TileURLExportRequest) { r.SourceType = "wms" }},
		{"empty name", func(r *TileURLExportRequest) { r.Name = "   " }},
		{"invalid id", func(r *TileURLExportRequest) { r.ID = "../bad" }},
		{"missing y placeholder", func(r *TileURLExportRequest) { r.URLTemplate = "https://tiles.example.com/{z}/{x}.png" }},
		{"duplicate z placeholder", func(r *TileURLExportRequest) { r.URLTemplate = "https://tiles.example.com/{z}/{z}/{x}/{y}.png" }},
		{"ftp scheme", func(r *TileURLExportRequest) { r.URLTemplate = "ftp://tiles.example.com/{z}/{x}/{y}.png" }},
		{"embedded credentials", func(r *TileURLExportRequest) { r.URLTemplate = "https://user:pass@tiles.example.com/{z}/{x}/{y}.png" }},
		{"url fragment", func(r *TileURLExportRequest) { r.URLTemplate = "https://tiles.example.com/{z}/{x}/{y}.png#frag" }},
		{"invalid bounds length", func(r *TileURLExportRequest) { r.Bounds = []float64{0, 0, 1} }},
		{"west >= east", func(r *TileURLExportRequest) { r.Bounds = []float64{10, 0, 10, 1} }},
		{"south >= north", func(r *TileURLExportRequest) { r.Bounds = []float64{0, 10, 1, 10} }},
		{"latitude out of mercator range", func(r *TileURLExportRequest) { r.Bounds = []float64{0, -89, 1, 1} }},
		{"min_zoom > max_zoom", func(r *TileURLExportRequest) { r.MinZoom = intPtr(12); r.MaxZoom = intPtr(10) }},
		{"max_zoom > 21", func(r *TileURLExportRequest) { r.MaxZoom = intPtr(22) }},
		{"invalid tile_size", func(r *TileURLExportRequest) { r.TileSize = 512 }},
		{"too many workers", func(r *TileURLExportRequest) { r.Workers = 32 }},
		{"negative workers", func(r *TileURLExportRequest) { r.Workers = -1 }},
	}

	// Verify exports exceeding 100,000 tiles are now allowed.
	largeReq := validBaseRequest()
	largeReq.Bounds = []float64{-180, -85, 180, 85}
	largeReq.MinZoom = intPtr(0)
	largeReq.MaxZoom = intPtr(10)
	if err := ValidateTileURLExportRequest(largeReq); err != nil {
		t.Fatalf("expected large (>100k tiles) export request to be allowed, got: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := validBaseRequest()
			tc.mutate(&req)
			if err := ValidateTileURLExportRequest(req); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestIsPublicTileIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:127.0.0.1",
		"64:ff9b::1",
	}
	for _, s := range blocked {
		ip := netip.MustParseAddr(s)
		if isPublicTileIP(ip) {
			t.Errorf("expected IP %s to be blocked", s)
		}
	}

	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"2606:4700:4700::1111",
	}
	for _, s := range allowed {
		ip := netip.MustParseAddr(s)
		if !isPublicTileIP(ip) {
			t.Errorf("expected IP %s to be allowed", s)
		}
	}
}

func TestSafeTileHTTPClientBlocksLoopbackAndCrossHostRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewSafeTileHTTPClient()
	_, err := client.Get(srv.URL + "/1/1/1.png")
	if err == nil {
		t.Fatal("expected safe client to block loopback server")
	}

	// Verify CheckRedirect rejects cross-host redirects.
	reqOrig, _ := http.NewRequest(http.MethodGet, "https://tiles.example.com/1/1/1.png", nil)
	reqCross, _ := http.NewRequest(http.MethodGet, "https://evil.example.com/1/1/1.png", nil)
	if err := client.CheckRedirect(reqCross, []*http.Request{reqOrig}); err == nil {
		t.Fatal("expected cross-host redirect to be rejected")
	}

	// Verify CheckRedirect rejects >3 redirects.
	reqSame, _ := http.NewRequest(http.MethodGet, "https://tiles.example.com/2", nil)
	if err := client.CheckRedirect(reqSame, []*http.Request{reqOrig, reqOrig, reqOrig}); err == nil {
		t.Fatal("expected >3 redirects to be rejected")
	}
}

func TestFetchXYZTileValidationAndErrors(t *testing.T) {
	validPNG := makeValidPNG(t, 256, 256)
	smallPNG := makeValidPNG(t, 128, 128)

	t.Run("valid 256x256 PNG", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(validPNG)
		}))
		defer srv.Close()

		data, err := FetchXYZTile(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", 1, 0, 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !bytes.Equal(data, validPNG) {
			t.Fatal("returned PNG bytes do not match")
		}
	})

	t.Run("HTTP 404 failure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		if _, err := FetchXYZTile(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", 1, 0, 0); err == nil {
			t.Fatal("expected error on 404")
		}
	})

	t.Run("non-PNG payload", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("not a png"))
		}))
		defer srv.Close()

		if _, err := FetchXYZTile(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", 1, 0, 0); err == nil {
			t.Fatal("expected error on non-PNG")
		}
	})

	t.Run("wrong dimensions", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(smallPNG)
		}))
		defer srv.Close()

		if _, err := FetchXYZTile(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", 1, 0, 0); err == nil {
			t.Fatal("expected error on 128x128 PNG")
		}
	})

	t.Run("oversized response", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			chunk := bytes.Repeat([]byte("A"), 1024*1024)
			for i := 0; i < 11; i++ {
				_, _ = w.Write(chunk)
			}
		}))
		defer srv.Close()

		if _, err := FetchXYZTile(context.Background(), srv.Client(), srv.URL+"/{z}/{x}/{y}.png", 1, 0, 0); err == nil {
			t.Fatal("expected error on oversized response")
		}
	})

	t.Run("cancelled context and credential sanitization", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := FetchXYZTile(ctx, http.DefaultClient, "https://tiles.example.com/{z}/{x}/{y}.png?api_key=SUPER_SECRET_KEY", 1, 0, 0)
		if err == nil {
			t.Fatal("expected error on cancelled context")
		}
		if strings.Contains(err.Error(), "SUPER_SECRET_KEY") {
			t.Fatalf("error leaked API key: %v", err)
		}
	})
}

func TestDownloadXYZTilesBatchAndFailureCancellation(t *testing.T) {
	validPNG := makeValidPNG(t, 256, 256)

	t.Run("downloads all tiles", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(validPNG)
		}))
		defer srv.Close()

		req := validBaseRequest()
		req.URLTemplate = srv.URL + "/{z}/{x}/{y}.png"
		req.Bounds = []float64{-1, -1, 1, 1}
		req.MinZoom = intPtr(2)
		req.MaxZoom = intPtr(2)

		tiles, err := downloadXYZTilesWithClient(context.Background(), req, srv.Client())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(tiles) != 4 {
			t.Fatalf("expected 4 tiles at zoom 2 around origin, got %d", len(tiles))
		}
	})

	t.Run("fails entire batch if one tile fails", func(t *testing.T) {
		var count atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(validPNG)
		}))
		defer srv.Close()

		req := validBaseRequest()
		req.URLTemplate = srv.URL + "/{z}/{x}/{y}.png"
		req.Bounds = []float64{-1, -1, 1, 1}
		req.MinZoom = intPtr(2)
		req.MaxZoom = intPtr(2)

		if _, err := downloadXYZTilesWithClient(context.Background(), req, srv.Client()); err == nil {
			t.Fatal("expected batch to fail when a tile fails")
		}
	})
}

func TestCreateTileURLExportZIPStructure(t *testing.T) {
	validPNG := makeValidPNG(t, 256, 256)
	req := validBaseRequest()
	req.Name = "Layer & <Test>"

	tiles := []DownloadedTile{
		{Path: "10/511/340.png", Data: validPNG},
		{Path: "10/512/340.png", Data: validPNG},
	}

	var buf bytes.Buffer
	if err := CreateTileURLExportZIP(&buf, req, tiles); err != nil {
		t.Fatalf("CreateTileURLExportZIP failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("invalid ZIP produced: %v", err)
	}

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entries[f.Name] = f
	}

	required := []string{"metadata.json", "tilemapresource.xml", "leaflet.html", "index.html", "10/511/340.png", "10/512/340.png"}
	for _, name := range required {
		if _, ok := entries[name]; !ok {
			t.Fatalf("missing expected ZIP entry %q", name)
		}
	}

	// Verify metadata.json
	rc, err := entries["metadata.json"].Open()
	if err != nil {
		t.Fatalf("open metadata.json: %v", err)
	}
	metaBytes, _ := io.ReadAll(rc)
	rc.Close()

	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("invalid metadata.json: %v", err)
	}
	if meta["crs"] != "EPSG:3857" || meta["tile_scheme"] != "xyz" {
		t.Fatalf("unexpected metadata crs/tile_scheme: %v / %v", meta["crs"], meta["tile_scheme"])
	}
	if _, ok := meta["source_layers"]; !ok {
		t.Fatal("metadata.json missing source_layers")
	}

	// Verify tilemapresource.xml is well-formed XML
	rc, err = entries["tilemapresource.xml"].Open()
	if err != nil {
		t.Fatalf("open tilemapresource.xml: %v", err)
	}
	xmlBytes, _ := io.ReadAll(rc)
	rc.Close()

	var parsed any
	if err := xml.Unmarshal(xmlBytes, &parsed); err != nil {
		t.Fatalf("invalid tilemapresource.xml: %v", err)
	}
	if !strings.Contains(string(xmlBytes), `profile="global-mercator"`) {
		t.Fatal("tilemapresource.xml missing global-mercator profile")
	}

	// Verify leaflet.html and index.html are identical and self-contained offline
	rcL, _ := entries["leaflet.html"].Open()
	leafletBytes, _ := io.ReadAll(rcL)
	rcL.Close()
	rcI, _ := entries["index.html"].Open()
	indexBytes, _ := io.ReadAll(rcI)
	rcI.Close()
	if !bytes.Equal(leafletBytes, indexBytes) {
		t.Fatal("expected leaflet.html and index.html to be identical")
	}
	if strings.Contains(string(indexBytes), "unpkg.com") {
		t.Fatal("offline viewer HTML must not depend on external CDN")
	}

	// Verify path traversal is rejected
	var badBuf bytes.Buffer
	err = CreateTileURLExportZIP(&badBuf, req, []DownloadedTile{{Path: "../evil.png", Data: validPNG}})
	if err == nil {
		t.Fatal("expected ZIP path traversal to be rejected")
	}
}
