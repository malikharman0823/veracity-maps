package georeference

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func createSamplePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 255), B: 120, A: 200})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create PNG: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
}

func TestValidateGCPs(t *testing.T) {
	if err := ValidateGCPs([]GCP{
		{PixelX: 0, PixelY: 0, Lon: 75.0, Lat: 23.0},
		{PixelX: 100, PixelY: 0, Lon: 75.1, Lat: 23.0},
	}, "affine"); err == nil {
		t.Fatal("expected error for < 3 GCPs")
	}

	if err := ValidateGCPs([]GCP{
		{PixelX: 0, PixelY: 0, Lon: 75.0, Lat: 23.0},
		{PixelX: 50, PixelY: 50, Lon: 75.05, Lat: 23.05},
		{PixelX: 100, PixelY: 100, Lon: 75.1, Lat: 23.1},
	}, "affine"); err == nil {
		t.Fatal("expected error for collinear GCPs")
	}

	if err := ValidateGCPs([]GCP{
		{PixelX: 0, PixelY: 0, Lon: 75.0, Lat: 23.0},
		{PixelX: 100, PixelY: 0, Lon: 75.1, Lat: 23.0},
		{PixelX: 0, PixelY: 100, Lon: 75.0, Lat: 22.9},
	}, "affine"); err != nil {
		t.Fatalf("expected valid GCPs to pass, got: %v", err)
	}
}

func TestApplyGCPsWithGDAL(t *testing.T) {
	dir := t.TempDir()
	srcPNG := filepath.Join(dir, "sample.png")
	createSamplePNG(t, srcPNG, 128, 128)

	res, err := ApplyGCPs(context.Background(), Request{
		SourceRasterPath: srcPNG,
		WorkDir:          filepath.Join(dir, "work"),
		Method:           "affine",
		TargetCRS:        "EPSG:3857",
		GCPs: []GCP{
			{PixelX: 0, PixelY: 0, Lon: 75.70, Lat: 23.20},
			{PixelX: 128, PixelY: 0, Lon: 75.80, Lat: 23.20},
			{PixelX: 0, PixelY: 128, Lon: 75.70, Lat: 23.10},
			{PixelX: 128, PixelY: 128, Lon: 75.80, Lat: 23.10},
		},
	})
	if err != nil {
		t.Fatalf("ApplyGCPs failed: %v", err)
	}
	if res.CRS != "EPSG:3857" || len(res.Bounds) != 4 {
		t.Fatalf("unexpected georeference result: %+v", res)
	}
	if _, err := os.Stat(res.GeoTIFFPath); err != nil {
		t.Fatalf("missing GeoTIFF output: %v", err)
	}
	if _, err := os.Stat(res.PreviewPNGPath); err != nil {
		t.Fatalf("missing preview PNG output: %v", err)
	}
}

func TestApplyGCPsPreservesPalettedFloorPlanTransparencyAndWhite(t *testing.T) {
	dir := t.TempDir()
	srcPNG := filepath.Join(dir, "floorplan_paletted.png")

	pal := color.Palette{
		color.NRGBA{R: 0, G: 0, B: 0, A: 0},         // 0: transparent
		color.NRGBA{R: 0, G: 0, B: 0, A: 255},       // 1: black walls
		color.NRGBA{R: 255, G: 255, B: 255, A: 255}, // 2: white interior
	}
	img := image.NewPaletted(image.Rect(0, 0, 128, 128), pal)
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			switch {
			case x < 16 || y < 16 || x >= 112 || y >= 112:
				img.SetColorIndex(x, y, 0) // transparent border
			case x < 24 || y < 24 || x >= 104 || y >= 104:
				img.SetColorIndex(x, y, 1) // black walls
			default:
				img.SetColorIndex(x, y, 2) // white room
			}
		}
	}
	f, err := os.Create(srcPNG)
	if err != nil {
		t.Fatalf("create paletted PNG: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode paletted PNG: %v", err)
	}
	_ = f.Close()

	res, err := ApplyGCPs(context.Background(), Request{
		SourceRasterPath: srcPNG,
		WorkDir:          filepath.Join(dir, "work"),
		Method:           "affine",
		TargetCRS:        "EPSG:3857",
		GCPs: []GCP{
			{PixelX: 0, PixelY: 0, Lon: 77.15, Lat: 28.65},
			{PixelX: 128, PixelY: 0, Lon: 77.25, Lat: 28.65},
			{PixelX: 0, PixelY: 128, Lon: 77.15, Lat: 28.55},
			{PixelX: 128, PixelY: 128, Lon: 77.25, Lat: 28.55},
		},
	})
	if err != nil {
		t.Fatalf("ApplyGCPs on paletted PNG failed: %v", err)
	}

	pf, err := os.Open(res.PreviewPNGPath)
	if err != nil {
		t.Fatalf("open preview PNG: %v", err)
	}
	defer pf.Close()
	outImg, err := png.Decode(pf)
	if err != nil {
		t.Fatalf("decode preview PNG: %v", err)
	}

	b := outImg.Bounds()
	var hasTransparent, hasWhite bool
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := outImg.At(x, y).RGBA()
			if a == 0 {
				hasTransparent = true
			}
			if a > 60000 && r > 55000 && g > 55000 && bl > 55000 {
				hasWhite = true
			}
		}
	}
	if !hasTransparent || !hasWhite {
		t.Fatalf("floor plan transparency/white lost (hasTransparent=%v, hasWhite=%v)", hasTransparent, hasWhite)
	}
}
