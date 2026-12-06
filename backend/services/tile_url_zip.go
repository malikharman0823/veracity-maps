package services

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"path"
	"regexp"
	"strings"
	"time"
)

var validTileZipPath = regexp.MustCompile(`^\d+/\d+/\d+\.(png|pbf)$`)

// CreateTileURLExportZIP writes downloaded tiles into the
// Viewscape-compatible custom base-layer ZIP format.
func CreateTileURLExportZIP(
	output io.Writer,
	req TileURLExportRequest,
	tiles []DownloadedTile,
) error {

	if output == nil {
		return fmt.Errorf("ZIP output writer is required")
	}

	if len(tiles) == 0 {
		return fmt.Errorf("no tiles available for ZIP export")
	}

	zw := zip.NewWriter(output)
	if err := writeXtraMapCacheAssets(zw, req, len(tiles)); err != nil {
		return err
	}

	// Add all downloaded tiles.
	for _, tile := range tiles {
		if err := addStoredTileToZipWriter(zw, tile.Path, tile.Data); err != nil {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("could not finalize ZIP: %w", err)
	}

	return nil
}

func addStoredTileToZipWriter(zw *zip.Writer, tilePath string, data []byte) error {
	cleanPath := path.Clean(strings.ReplaceAll(tilePath, "\\", "/"))
	if !validTileZipPath.MatchString(cleanPath) {
		return fmt.Errorf("invalid tile ZIP path: %q", tilePath)
	}

	header := &zip.FileHeader{
		Name:     cleanPath,
		Method:   zip.Store,
		Modified: time.Now().UTC(),
	}

	fileWriter, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("could not create ZIP entry %s: %w", cleanPath, err)
	}

	if _, err := fileWriter.Write(data); err != nil {
		return fmt.Errorf("could not write tile %s: %w", cleanPath, err)
	}

	return nil
}

func writeXtraMapCacheAssets(zw *zip.Writer, req TileURLExportRequest, totalTiles int) error {
	if len(req.Bounds) != 4 {
		return fmt.Errorf("invalid geographic bounds")
	}

	west, south, east, north := req.Bounds[0], req.Bounds[1], req.Bounds[2], req.Bounds[3]

	minZoom := 0
	maxZoom := 21
	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}

	attribution := req.Attribution
	if attribution == "" {
		attribution = "© Veracity Maps"
	}

	initialZoom := minZoom
	if minZoom <= 12 && maxZoom >= 12 {
		initialZoom = 12
	}

	centerLon := (west + east) / 2
	centerLat := (south + north) / 2

	sourceType := strings.ToLower(strings.TrimSpace(req.SourceType))
	if sourceType == "" {
		sourceType = "xyz"
	}

	tileFormat := strings.ToLower(strings.TrimSpace(req.TileFormat))
	if tileFormat == "" {
		tileFormat = "png"
	}

	metadata := map[string]interface{}{
		"name":            req.Name,
		"base_layer_name": req.Name,
		"base_layer_id":   req.ID,
		"provider":        "Custom URL",
		"version":         "1.1.0",
		"type":            "overlay",
		"format":          tileFormat,
		"tile_format":     tileFormat,
		"tile_scheme":     "xyz",
		"tile_size":       256,
		"minzoom":         fmt.Sprintf("%d", minZoom),
		"maxzoom":         fmt.Sprintf("%d", maxZoom),
		"min_zoom":        minZoom,
		"max_zoom":        maxZoom,
		"initial_zoom":    initialZoom,
		"center":          []float64{centerLon, centerLat},
		"scale":           "1.000000",
		"profile":         "mercator",
		"bounds":          []float64{west, south, east, north},
		"crs":             "EPSG:3857",
		"description":     fmt.Sprintf("Custom URL %s Basemap (%s, 256×256 %s)", strings.ToUpper(sourceType), req.Name, strings.ToUpper(tileFormat)),
		"attribution":     attribution,
		"created_at":      time.Now().UTC().Format(time.RFC3339),
		"source_layers": []map[string]interface{}{
			{
				"crs":         "EPSG:3857",
				"id":          req.ID,
				"name":        req.Name,
				"source_type": sourceType,
			},
		},
		"export_statistics": map[string]interface{}{
			"total_tiles":   totalTiles,
			"written_tiles": totalTiles,
			"min_zoom":      minZoom,
			"max_zoom":      maxZoom,
			"zoom_range":    fmt.Sprintf("%d-%d", minZoom, maxZoom),
		},
	}

	metadataBytes, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode metadata: %w", err)
	}

	if err := addBytesToZipWriter(zw, "metadata.json", metadataBytes); err != nil {
		return err
	}

	xmlContent := buildBaseLayerTileMapResourceXML(req.Name, req.Bounds, minZoom, maxZoom, tileFormat)
	if err := addBytesToZipWriter(zw, "tilemapresource.xml", []byte(xmlContent)); err != nil {
		return err
	}

	htmlContent := buildOfflineBaseLayerViewerHTML(req.Name, attribution, req.Bounds, minZoom, maxZoom, initialZoom)
	if err := addBytesToZipWriter(zw, "leaflet.html", []byte(htmlContent)); err != nil {
		return err
	}
	if err := addBytesToZipWriter(zw, "index.html", []byte(htmlContent)); err != nil {
		return err
	}

	return nil
}

func addBytesToZipWriter(zw *zip.Writer, name string, data []byte) error {
	cleanName := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	if cleanName == "." || cleanName == ".." || strings.HasPrefix(cleanName, "/") || strings.HasPrefix(cleanName, "../") {
		return fmt.Errorf("invalid ZIP entry path: %q", name)
	}

	header := &zip.FileHeader{
		Name:     cleanName,
		Method:   zip.Deflate,
		Modified: time.Now().UTC(),
	}

	w, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("could not create ZIP entry %s: %w", cleanName, err)
	}

	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("could not write ZIP entry %s: %w", cleanName, err)
	}

	return nil
}

func buildBaseLayerTileMapResourceXML(name string, bounds []float64, minZoom, maxZoom int, tileFormat string) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	escapedName := html.EscapeString(name)

	mimeType := "image/png"
	ext := "png"
	if strings.EqualFold(tileFormat, "pbf") {
		mimeType = "application/x-protobuf"
		ext = "pbf"
	}

	var tileSets strings.Builder
	const initialResolution = 156543.03392804097
	for z := minZoom; z <= maxZoom; z++ {
		upp := initialResolution / float64(uint64(1)<<uint(z))
		fmt.Fprintf(&tileSets, "    <TileSet href=\"%d\" units-per-pixel=\"%.10f\" order=\"%d\"/>\n", z, upp, z)
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<TileMap version="1.0.0" tilemapservice="http://tms.osgeo.org/1.0.0">
  <Title>%s</Title>
  <Abstract>Veracity Maps Offline Custom Base Layer</Abstract>
  <SRS>EPSG:3857</SRS>
  <BoundingBox minx="%.7f" miny="%.7f" maxx="%.7f" maxy="%.7f"/>
  <Origin x="%.7f" y="%.7f"/>
  <TileFormat width="256" height="256" mime-type="%s" extension="%s"/>
  <TileSets profile="global-mercator">
%s  </TileSets>
</TileMap>
`, escapedName, west, south, east, north, west, south, mimeType, ext, tileSets.String())
}

func buildOfflineBaseLayerViewerHTML(name, attribution string, bounds []float64, minZoom, maxZoom, initialZoom int) string {
	west, south, east, north := bounds[0], bounds[1], bounds[2], bounds[3]
	centerLat := (south + north) / 2
	centerLon := (west + east) / 2

	escapedTitle := html.EscapeString(name)
	escapedAttr := html.EscapeString(attribution)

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
`, escapedTitle, escapedTitle, initialZoom, escapedAttr, minZoom, maxZoom, initialZoom, centerLon, centerLat)
}
