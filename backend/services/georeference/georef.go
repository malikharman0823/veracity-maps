package georeference

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/malikharman0823/veracity-maps/services/raster"
)

// GCP represents one Ground Control Point mapping source pixel (X,Y) to target WGS84 (Lon,Lat).
type GCP struct {
	PixelX float64 `json:"pixel_x"`
	PixelY float64 `json:"pixel_y"`
	Lon    float64 `json:"lon"`
	Lat    float64 `json:"lat"`
}

// Request defines the input parameters for GDAL GCP georeferencing.
type Request struct {
	SourceRasterPath string `json:"-"`
	WorkDir          string `json:"-"`
	GCPs             []GCP  `json:"gcps"`
	Method           string `json:"method"`
	TargetCRS        string `json:"target_crs"`
}

// Result contains the georeferenced GeoTIFF path, WGS84 preview PNG path, bounds, CRS, and dimensions.
type Result struct {
	GeoTIFFPath    string    `json:"-"`
	PreviewPNGPath string    `json:"-"`
	CRS            string    `json:"crs"`
	Bounds         []float64 `json:"bounds"`
	Width          int       `json:"width"`
	Height         int       `json:"height"`
}

// ValidateGCPs checks that GCPs are valid, non-duplicate, non-collinear, and sufficient for the chosen method.
func ValidateGCPs(gcps []GCP, method string) error {
	minPoints := 3
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "", "affine", "polynomial_1", "tps":
		minPoints = 3
	case "polynomial_2":
		minPoints = 6
	default:
		return fmt.Errorf("unsupported transformation method %q (supported: affine, polynomial_1, polynomial_2, tps)", method)
	}

	if len(gcps) < minPoints {
		return fmt.Errorf("%s transformation requires at least %d ground control points", method, minPoints)
	}

	for i, g := range gcps {
		if math.IsNaN(g.PixelX) || math.IsNaN(g.PixelY) || math.IsNaN(g.Lon) || math.IsNaN(g.Lat) {
			return fmt.Errorf("GCP %d contains invalid numeric coordinates", i+1)
		}
		if g.Lon < -180 || g.Lon > 180 || g.Lat < -85.05112878 || g.Lat > 85.05112878 {
			return fmt.Errorf("GCP %d geographic coordinates out of Web Mercator range", i+1)
		}
		for j := i + 1; j < len(gcps); j++ {
			if math.Abs(g.PixelX-gcps[j].PixelX) < 1e-3 && math.Abs(g.PixelY-gcps[j].PixelY) < 1e-3 {
				return fmt.Errorf("GCP %d and GCP %d have duplicate pixel coordinates", i+1, j+1)
			}
			if math.Abs(g.Lon-gcps[j].Lon) < 1e-7 && math.Abs(g.Lat-gcps[j].Lat) < 1e-7 {
				return fmt.Errorf("GCP %d and GCP %d have duplicate geographic coordinates", i+1, j+1)
			}
		}
	}

	// Verify at least one triple is non-collinear in both pixel and geographic space.
	nonCollinear := false
	for i := 0; i < len(gcps) && !nonCollinear; i++ {
		for j := i + 1; j < len(gcps) && !nonCollinear; j++ {
			for k := j + 1; k < len(gcps); k++ {
				pxArea := math.Abs(
					(gcps[j].PixelX-gcps[i].PixelX)*(gcps[k].PixelY-gcps[i].PixelY) -
						(gcps[k].PixelX-gcps[i].PixelX)*(gcps[j].PixelY-gcps[i].PixelY),
				)
				geoArea := math.Abs(
					(gcps[j].Lon-gcps[i].Lon)*(gcps[k].Lat-gcps[i].Lat) -
						(gcps[k].Lon-gcps[i].Lon)*(gcps[j].Lat-gcps[i].Lat),
				)
				if pxArea > 1.0 && geoArea > 1e-10 {
					nonCollinear = true
					break
				}
			}
		}
	}
	if !nonCollinear {
		return fmt.Errorf("control points are collinear; spread at least 3 points across the image")
	}

	return nil
}

// ApplyGCPs embeds GCPs into a GeoTIFF with gdal_translate, warps with gdalwarp,
// and creates a WGS84 PNG overlay for MapLibre display.
func ApplyGCPs(ctx context.Context, req Request) (*Result, error) {
	method := strings.ToLower(strings.TrimSpace(req.Method))
	if method == "" {
		method = "affine"
	}
	targetCRS := strings.TrimSpace(req.TargetCRS)
	if targetCRS == "" {
		targetCRS = "EPSG:3857"
	}

	if err := ValidateGCPs(req.GCPs, method); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(req.WorkDir, 0o755); err != nil {
		return nil, err
	}

	gcpTIF := filepath.Join(req.WorkDir, "gcp_input.tif")
	warpedTIF := filepath.Join(req.WorkDir, "georeferenced.tif")
	previewPNG := filepath.Join(req.WorkDir, "georeferenced_preview_4326.png")

	_ = os.Remove(gcpTIF)
	_ = os.Remove(warpedTIF)
	_ = os.Remove(previewPNG)

	gcpInputSrc := req.SourceRasterPath
	if normalizedPNG, normErr := normalizeToRGBAPNG(req.SourceRasterPath, filepath.Join(req.WorkDir, "normalized_rgba.png")); normErr == nil {
		gcpInputSrc = normalizedPNG
	}

	// Step 1: gdal_translate with GCPs in EPSG:4326
	tArgs := []string{"-of", "GTiff", "-a_srs", "EPSG:4326"}
	for _, g := range req.GCPs {
		tArgs = append(tArgs, "-gcp",
			strconv.FormatFloat(g.PixelX, 'f', 3, 64),
			strconv.FormatFloat(g.PixelY, 'f', 3, 64),
			strconv.FormatFloat(g.Lon, 'f', 8, 64),
			strconv.FormatFloat(g.Lat, 'f', 8, 64),
		)
	}
	tArgs = append(tArgs, gcpInputSrc, gcpTIF)

	tCmd := exec.CommandContext(ctx, "gdal_translate", tArgs...)
	tCmd.Env = raster.GDALEnv()
	if out, err := tCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("gdal_translate failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	srcInfo, _ := raster.RunGDALInfo(ctx, gcpTIF)

	// Step 2: gdalwarp to targetCRS (default EPSG:3857) preserving alpha
	wArgs := []string{"-overwrite", "-t_srs", targetCRS, "-r", "bilinear"}
	if srcInfo == nil || !srcInfo.HasAlpha {
		wArgs = append(wArgs, "-dstalpha")
	}
	switch method {
	case "affine", "polynomial_1":
		wArgs = append(wArgs, "-order", "1")
	case "polynomial_2":
		wArgs = append(wArgs, "-order", "2")
	case "tps":
		wArgs = append(wArgs, "-tps")
	}
	wArgs = append(wArgs, "-of", "GTiff", gcpTIF, warpedTIF)

	wCmd := exec.CommandContext(ctx, "gdalwarp", wArgs...)
	wCmd.Env = raster.GDALEnv()
	if out, err := wCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("gdalwarp failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	// Step 3: Generate WGS84 PNG overlay for MapLibre image source
	if err := GeneratePreviewPNG(ctx, warpedTIF, previewPNG); err != nil {
		return nil, err
	}

	info, err := raster.RunGDALInfo(ctx, warpedTIF)
	if err != nil {
		return nil, err
	}
	if len(info.Bounds) != 4 {
		return nil, fmt.Errorf("georeferenced raster did not produce valid geographic bounds")
	}

	return &Result{
		GeoTIFFPath:    warpedTIF,
		PreviewPNGPath: previewPNG,
		CRS:            targetCRS,
		Bounds:         info.Bounds,
		Width:          info.Width,
		Height:         info.Height,
	}, nil
}

// GeneratePreviewPNG warps an already-georeferenced raster into EPSG:4326 PNG with alpha
// so MapLibre GL JS can display it at its exact WGS84 bounding box.
func GeneratePreviewPNG(ctx context.Context, srcRaster, outPNG string) error {
	_ = os.Remove(outPNG)
	info, _ := raster.RunGDALInfo(ctx, srcRaster)
	args := []string{"-overwrite", "-t_srs", "EPSG:4326", "-r", "bilinear"}
	if info == nil || !info.HasAlpha {
		args = append(args, "-dstalpha")
	}
	args = append(args, "-of", "PNG", srcRaster, outPNG)

	cmd := exec.CommandContext(ctx, "gdalwarp", args...)
	cmd.Env = raster.GDALEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("preview generation failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// normalizeToRGBAPNG converts PNG/JPEG inputs (including paletted or gray+alpha floor plans)
// into a standard 4-band 8-bit NRGBA PNG so GDAL preserves transparency and colors accurately.
func normalizeToRGBAPNG(srcPath, dstPath string) (string, error) {
	sig, err := raster.DetectFileSignature(srcPath)
	if err != nil || (sig != "PNG" && sig != "JPEG") {
		return "", fmt.Errorf("skip non-PNG/JPEG normalization")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	img, _, err := image.Decode(f)
	_ = f.Close()
	if err != nil {
		return "", err
	}

	b := img.Bounds()
	rgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	encErr := png.Encode(out, rgba)
	closeErr := out.Close()
	if encErr != nil {
		return "", encErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return dstPath, nil
}
