package raster

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// RasterInfo describes an inspected image, GeoTIFF, or PDF file.
type RasterInfo struct {
	Format          string    `json:"format"`
	Width           int       `json:"width"`
	Height          int       `json:"height"`
	Bands           int       `json:"bands"`
	HasAlpha        bool      `json:"has_alpha"`
	PageCount       int       `json:"page_count,omitempty"`
	SelectedPage    int       `json:"selected_page,omitempty"`
	IsGeoreferenced bool      `json:"is_georeferenced"`
	HasGeoPDF       bool      `json:"has_geopdf,omitempty"`
	CRS             string    `json:"crs,omitempty"`
	Bounds          []float64 `json:"bounds,omitempty"`
	GeoTransform    []float64 `json:"geo_transform,omitempty"`
}

// GDALEnv returns environment variables with GDAL_DATA and PROJ_LIB configured when available.
func GDALEnv() []string {
	env := os.Environ()
	candidates := []struct {
		key   string
		paths []string
	}{
		{
			key: "GDAL_DATA",
			paths: []string{
				os.Getenv("GDAL_DATA"),
				`C:\Users\harma\AppData\Local\gdal\Library\share\gdal`,
				`C:\OSGeo4W\share\gdal`,
				`/usr/share/gdal`,
			},
		},
		{
			key: "PROJ_LIB",
			paths: []string{
				os.Getenv("PROJ_LIB"),
				`C:\Users\harma\AppData\Local\gdal\Library\share\proj`,
				`C:\OSGeo4W\share\proj`,
				`/usr/share/proj`,
			},
		},
	}

	for _, c := range candidates {
		for _, p := range c.paths {
			if p != "" {
				if info, err := os.Stat(p); err == nil && info.IsDir() {
					env = append(env, c.key+"="+p)
					break
				}
			}
		}
	}
	return env
}

// DetectFileSignature inspects magic bytes rather than trusting the filename extension.
func DetectFileSignature(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	buf := make([]byte, 16)
	n, err := f.Read(buf)
	if err != nil || n < 4 {
		return "", fmt.Errorf("file is empty or unreadable")
	}
	head := buf[:n]

	switch {
	case bytes.HasPrefix(head, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}):
		return "PNG", nil
	case len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF:
		return "JPEG", nil
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return "PDF", nil
	case bytes.HasPrefix(head, []byte{'I', 'I', 0x2A, 0x00}), bytes.HasPrefix(head, []byte{'M', 'M', 0x00, 0x2A}),
		bytes.HasPrefix(head, []byte{'I', 'I', 0x2B, 0x00}), bytes.HasPrefix(head, []byte{'M', 'M', 0x00, 0x2B}):
		return "TIFF", nil
	default:
		return "", fmt.Errorf("unsupported file format (allowed: PNG, JPG, JPEG, PDF, GeoTIFF)")
	}
}

// InspectFile inspects a raster or PDF file, rendering the selected PDF page to PNG if needed.
func InspectFile(ctx context.Context, filePath string, page int, workDir string) (*RasterInfo, string, error) {
	format, err := DetectFileSignature(filePath)
	if err != nil {
		return nil, "", err
	}

	if format == "PDF" {
		return inspectAndRenderPDF(ctx, filePath, page, workDir)
	}

	info, err := RunGDALInfo(ctx, filePath)
	if err != nil {
		return nil, "", err
	}
	info.Format = format
	return info, filePath, nil
}

type gdalInfoJSON struct {
	Size             [2]int    `json:"size"`
	GeoTransform     []float64 `json:"geoTransform"`
	CoordinateSystem *struct {
		WKT string `json:"wkt"`
	} `json:"coordinateSystem"`
	WGS84Extent *struct {
		Type        string        `json:"type"`
		Coordinates [][][]float64 `json:"coordinates"`
	} `json:"wgs84Extent"`
	Bands []struct {
		ColorInterpretation string `json:"colorInterpretation"`
	} `json:"bands"`
}

// RunGDALInfo executes `gdalinfo -json` and extracts dimensions, CRS, bounds, and alpha info.
func RunGDALInfo(ctx context.Context, rasterPath string) (*RasterInfo, error) {
	cmd := exec.CommandContext(ctx, "gdalinfo", "-json", rasterPath)
	cmd.Env = GDALEnv()
	out, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("gdalinfo failed: %s", strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("gdalinfo failed: %w", err)
	}

	var parsed gdalInfoJSON
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse gdalinfo output: %w", err)
	}

	info := &RasterInfo{
		Width:        parsed.Size[0],
		Height:       parsed.Size[1],
		Bands:        len(parsed.Bands),
		GeoTransform: parsed.GeoTransform,
	}

	for _, b := range parsed.Bands {
		if strings.EqualFold(b.ColorInterpretation, "Alpha") {
			info.HasAlpha = true
			break
		}
	}

	if parsed.CoordinateSystem != nil && strings.TrimSpace(parsed.CoordinateSystem.WKT) != "" {
		info.CRS = extractCRSLabel(parsed.CoordinateSystem.WKT)
	}

	if parsed.WGS84Extent != nil && len(parsed.WGS84Extent.Coordinates) > 0 && len(parsed.WGS84Extent.Coordinates[0]) > 0 {
		ring := parsed.WGS84Extent.Coordinates[0]
		minLon, minLat := ring[0][0], ring[0][1]
		maxLon, maxLat := ring[0][0], ring[0][1]
		for _, pt := range ring[1:] {
			if len(pt) < 2 {
				continue
			}
			if pt[0] < minLon {
				minLon = pt[0]
			}
			if pt[0] > maxLon {
				maxLon = pt[0]
			}
			if pt[1] < minLat {
				minLat = pt[1]
			}
			if pt[1] > maxLat {
				maxLat = pt[1]
			}
		}
		info.Bounds = []float64{minLon, minLat, maxLon, maxLat}
	}

	// Only mark as georeferenced when CRS and valid bounds/geotransform are present.
	if info.CRS != "" && len(info.Bounds) == 4 && len(parsed.GeoTransform) == 6 {
		info.IsGeoreferenced = true
	}

	return info, nil
}

func extractCRSLabel(wkt string) string {
	idx := strings.LastIndex(wkt, `ID["EPSG",`)
	if idx >= 0 {
		rest := wkt[idx+len(`ID["EPSG",`):]
		end := strings.Index(rest, "]")
		if end > 0 {
			code := strings.TrimSpace(rest[:end])
			if _, err := strconv.Atoi(code); err == nil {
				return "EPSG:" + code
			}
		}
	}
	if strings.Contains(wkt, "WGS 84") {
		return "EPSG:4326"
	}
	if strings.Contains(wkt, "Pseudo-Mercator") {
		return "EPSG:3857"
	}
	return "Custom WKT"
}

func inspectAndRenderPDF(ctx context.Context, pdfPath string, page int, workDir string) (*RasterInfo, string, error) {
	if page <= 0 {
		page = 1
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, "", err
	}
	outPNG := filepath.Join(workDir, fmt.Sprintf("pdf_page_%d.png", page))

	script := `
import json, sys, pymupdf
pdf_path, page_num, out_png = sys.argv[1], int(sys.argv[2]), sys.argv[3]
doc = pymupdf.open(pdf_path)
page_count = len(doc)
if page_num < 1 or page_num > page_count:
    print(json.dumps({"error": f"page {page_num} out of range (1..{page_count})"}))
    sys.exit(2)
pg = doc[page_num - 1]
pix = pg.get_pixmap(dpi=200, alpha=True)
pix.save(out_png)
has_geo = False
try:
    xref = pg.xref
    obj = doc.xref_object(xref)
    if "/VP" in obj or "/LGIDict" in obj:
        has_geo = True
except Exception:
    pass
print(json.dumps({
    "page_count": page_count,
    "selected_page": page_num,
    "width": pix.width,
    "height": pix.height,
    "has_geopdf": has_geo
}))
`
	cmd := exec.CommandContext(ctx, "python", "-c", script, pdfPath, strconv.Itoa(page), outPNG)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, "", fmt.Errorf("PDF rendering failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	var pdfMeta struct {
		PageCount    int    `json:"page_count"`
		SelectedPage int    `json:"selected_page"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		HasGeoPDF    bool   `json:"has_geopdf"`
		Error        string `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &pdfMeta); err != nil {
		return nil, "", fmt.Errorf("failed to parse PDF metadata: %w", err)
	}
	if pdfMeta.Error != "" {
		return nil, "", fmt.Errorf("%s", pdfMeta.Error)
	}

	info := &RasterInfo{
		Format:       "PDF",
		Width:        pdfMeta.Width,
		Height:       pdfMeta.Height,
		Bands:        4,
		HasAlpha:     true,
		PageCount:    pdfMeta.PageCount,
		SelectedPage: pdfMeta.SelectedPage,
		HasGeoPDF:    pdfMeta.HasGeoPDF,
	}
	return info, outPNG, nil
}
