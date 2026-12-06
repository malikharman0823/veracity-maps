package tilegeneration

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/malikharman0823/veracity-maps/services"
	"github.com/malikharman0823/veracity-maps/services/raster"
)

const webMercatorHalfCircumference = 20037508.342789244

// GenerateAndExportXtraMapCache reprojects srcRaster to EPSG:3857 via GDAL,
// generates 256x256 PNG tiles for minZoom..maxZoom, and writes the common .xtramapcache archive.
func GenerateAndExportXtraMapCache(
	ctx context.Context,
	srcRaster string,
	req services.TileURLExportRequest,
	outputPath string,
	onProgress func(done, total int),
) (int, error) {
	minZoom := 0
	maxZoom := 18
	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}
	if len(req.Bounds) != 4 {
		return 0, fmt.Errorf("invalid geographic bounds")
	}

	total64, _, err := services.CountXYZTilesForBounds(req.Bounds, minZoom, maxZoom)
	if err != nil {
		return 0, err
	}
	if total64 == 0 {
		return 0, fmt.Errorf("no tiles intersect the raster bounds")
	}
	total := int(total64)

	workDir, err := os.MkdirTemp("", "veracity-tilegen-*")
	if err != nil {
		return 0, fmt.Errorf("failed to create temp tilegen dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	srcInfo, _ := raster.RunGDALInfo(ctx, srcRaster)
	warped3857 := filepath.Join(workDir, "warped_3857.tif")
	wArgs := []string{"-overwrite", "-t_srs", "EPSG:3857", "-r", "bilinear"}
	if srcInfo == nil || !srcInfo.HasAlpha {
		wArgs = append(wArgs, "-dstalpha")
	}
	wArgs = append(wArgs, "-of", "GTiff", srcRaster, warped3857)
	wCmd := exec.CommandContext(ctx, "gdalwarp", wArgs...)
	wCmd.Env = raster.GDALEnv()
	if out, err := wCmd.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("gdalwarp to EPSG:3857 failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}

	tileDir := filepath.Join(workDir, "tiles")
	if err := os.MkdirAll(tileDir, 0o755); err != nil {
		return 0, err
	}

	doneCount := 0
	writtenCount := 0

	for z := minZoom; z <= maxZoom; z++ {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		zTiles, err := services.CalculateXYZTilesForBounds(req.Bounds, z, z)
		if err != nil || len(zTiles) == 0 {
			continue
		}

		minX, maxX := zTiles[0].X, zTiles[0].X
		minY, maxY := zTiles[0].Y, zTiles[0].Y
		for _, tc := range zTiles[1:] {
			if tc.X < minX {
				minX = tc.X
			}
			if tc.X > maxX {
				maxX = tc.X
			}
			if tc.Y < minY {
				minY = tc.Y
			}
			if tc.Y > maxY {
				maxY = tc.Y
			}
		}

		// Process in chunks of at most 16x16 tiles (4096x4096 px) to bound memory usage.
		const chunkSpan = 16
		for cx := minX; cx <= maxX; cx += chunkSpan {
			cxEnd := cx + chunkSpan - 1
			if cxEnd > maxX {
				cxEnd = maxX
			}
			for cy := minY; cy <= maxY; cy += chunkSpan {
				cyEnd := cy + chunkSpan - 1
				if cyEnd > maxY {
					cyEnd = maxY
				}
				if ctx.Err() != nil {
					return 0, ctx.Err()
				}

				n, err := renderTileChunk(ctx, warped3857, tileDir, z, cx, cxEnd, cy, cyEnd)
				if err != nil {
					return 0, err
				}
				writtenCount += n
				doneCount += (cxEnd - cx + 1) * (cyEnd - cy + 1)
				if doneCount > total {
					doneCount = total
				}
				if onProgress != nil {
					onProgress(doneCount, total)
				}
			}
		}
	}

	if writtenCount == 0 {
		return 0, fmt.Errorf("no non-empty tiles were generated for the selected bounds and zoom range")
	}

	req.TileFormat = "png"
	if err := services.PackageTileDirToXtraMapCache(req, tileDir, "png", writtenCount, outputPath); err != nil {
		return 0, err
	}

	return writtenCount, nil
}

func renderTileChunk(ctx context.Context, warped3857, tileDir string, z, minX, maxX, minY, maxY int) (int, error) {
	n := math.Pow(2, float64(z))
	tileSizeMeters := (2.0 * webMercatorHalfCircumference) / n

	teMinX := -webMercatorHalfCircumference + float64(minX)*tileSizeMeters
	teMaxX := -webMercatorHalfCircumference + float64(maxX+1)*tileSizeMeters
	teMaxY := webMercatorHalfCircumference - float64(minY)*tileSizeMeters
	teMinY := webMercatorHalfCircumference - float64(maxY+1)*tileSizeMeters

	gridW := (maxX - minX + 1) * 256
	gridH := (maxY - minY + 1) * 256

	chunkPNG := filepath.Join(tileDir, fmt.Sprintf("chunk_%d_%d_%d.png", z, minX, minY))
	defer os.Remove(chunkPNG)

	cmd := exec.CommandContext(ctx,
		"gdalwarp", "-overwrite",
		"-t_srs", "EPSG:3857",
		"-te",
		fmt.Sprintf("%.6f", teMinX),
		fmt.Sprintf("%.6f", teMinY),
		fmt.Sprintf("%.6f", teMaxX),
		fmt.Sprintf("%.6f", teMaxY),
		"-ts", fmt.Sprintf("%d", gridW), fmt.Sprintf("%d", gridH),
		"-r", "bilinear",
		"-of", "PNG",
		warped3857, chunkPNG,
	)
	cmd.Env = raster.GDALEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("tile chunk render failed at zoom %d: %s (%w)", z, strings.TrimSpace(string(out)), err)
	}

	f, err := os.Open(chunkPNG)
	if err != nil {
		return 0, err
	}
	img, err := png.Decode(f)
	_ = f.Close()
	if err != nil {
		return 0, fmt.Errorf("failed to decode rendered tile chunk: %w", err)
	}

	written := 0
	for x := minX; x <= maxX; x++ {
		for y := minY; y <= maxY; y++ {
			ox := (x - minX) * 256
			oy := (y - minY) * 256
			subRect := image.Rect(ox, oy, ox+256, oy+256)

			tileImg := image.NewNRGBA(image.Rect(0, 0, 256, 256))
			draw.Draw(tileImg, tileImg.Bounds(), img, subRect.Min, draw.Src)

			if isFullyTransparent(tileImg) {
				continue
			}

			outTilePath := filepath.Join(tileDir, fmt.Sprintf("%d", z), fmt.Sprintf("%d", x), fmt.Sprintf("%d.png", y))
			if err := os.MkdirAll(filepath.Dir(outTilePath), 0o755); err != nil {
				return 0, err
			}
			tf, err := os.OpenFile(outTilePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return 0, err
			}
			encErr := png.Encode(tf, tileImg)
			closeErr := tf.Close()
			if encErr != nil {
				return 0, encErr
			}
			if closeErr != nil {
				return 0, closeErr
			}
			written++
		}
	}

	return written, nil
}

func isFullyTransparent(img *image.NRGBA) bool {
	pix := img.Pix
	for i := 3; i < len(pix); i += 4 {
		if pix[i] != 0 {
			return false
		}
	}
	return true
}
