package services

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/malikharman0823/veracity-maps/services/tileauth"
)

// TileExportOptions configures tile downloading and .xtramapcache export.
type TileExportOptions struct {
	Client     *http.Client
	Auth       *tileauth.AppliedAuth
	MaxRetries int
	OnProgress func(completed, total int)
}

// ExportTilesToXtraMapCache downloads tiles concurrently to temporary storage,
// builds the .xtramapcache archive via a temporary file, and atomically moves it to outputPath.
func ExportTilesToXtraMapCache(
	ctx context.Context,
	req TileURLExportRequest,
	outputPath string,
	opts TileExportOptions,
) (int, error) {
	if err := ValidateTileURLExportRequest(req); err != nil {
		return 0, err
	}
	if strings.TrimSpace(outputPath) == "" {
		return 0, fmt.Errorf("output path is required")
	}

	minZoom := 0
	maxZoom := maxTileURLExportZoom
	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}

	tiles, err := CalculateXYZTilesForBounds(req.Bounds, minZoom, maxZoom)
	if err != nil {
		return 0, fmt.Errorf("tile calculation failed: %w", err)
	}

	workers := req.Workers
	if workers == 0 {
		workers = defaultTileWorkers
	}
	if workers > maxTileWorkers {
		return 0, fmt.Errorf("maximum %d workers allowed", maxTileWorkers)
	}
	if workers > len(tiles) {
		workers = len(tiles)
	}

	client := opts.Client
	if client == nil {
		client = NewSafeTileHTTPClient()
	}

	tempTileDir, err := os.MkdirTemp("", "veracity-tiles-*")
	if err != nil {
		return 0, fmt.Errorf("failed to create temporary tile directory: %w", err)
	}
	defer os.RemoveAll(tempTileDir)

	downloadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan XYZTileCoord)
	errCh := make(chan error, 1)

	var wg sync.WaitGroup
	var totalBytes atomic.Int64
	var completedCount atomic.Int64
	var writtenCount atomic.Int64
	totalCount := len(tiles)

	tileExt := "png"
	if strings.EqualFold(strings.TrimSpace(req.TileFormat), "pbf") ||
		strings.Contains(strings.ToLower(req.URLTemplate), ".pbf") ||
		strings.Contains(strings.ToLower(req.URLTemplate), ".mvt") {
		tileExt = "pbf"
		req.TileFormat = "pbf"
	}

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for tile := range jobs {
				if downloadCtx.Err() != nil {
					return
				}

				data, err := FetchTileWithOptions(
					downloadCtx,
					client,
					req.URLTemplate,
					tile.Z,
					tile.X,
					tile.Y,
					opts.Auth,
					opts.MaxRetries,
				)
				if err != nil {
					if errors.Is(err, ErrTileNotFound) {
						done := int(completedCount.Add(1))
						if opts.OnProgress != nil {
							opts.OnProgress(done, totalCount)
						}
						continue
					}
					select {
					case errCh <- fmt.Errorf("failed to download tile %d/%d/%d: %s", tile.Z, tile.X, tile.Y, opts.Auth.Redact(err.Error())):
					default:
					}
					cancel()
					return
				}

				if totalBytes.Add(int64(len(data))) > maxTotalTileBytes {
					select {
					case errCh <- fmt.Errorf("total tile download exceeds the 256 MB limit"):
					default:
					}
					cancel()
					return
				}

				tileRel := filepath.Join(
					fmt.Sprintf("%d", tile.Z),
					fmt.Sprintf("%d", tile.X),
					fmt.Sprintf("%d.%s", tile.Y, tileExt),
				)
				tileFullPath := filepath.Join(tempTileDir, tileRel)
				if err := os.MkdirAll(filepath.Dir(tileFullPath), 0o755); err != nil {
					select {
					case errCh <- fmt.Errorf("failed to create tile directory: %w", err):
					default:
					}
					cancel()
					return
				}
				if err := os.WriteFile(tileFullPath, data, 0o600); err != nil {
					select {
					case errCh <- fmt.Errorf("failed to write temporary tile %d/%d/%d: %w", tile.Z, tile.X, tile.Y, err):
					default:
					}
					cancel()
					return
				}

				writtenCount.Add(1)
				done := int(completedCount.Add(1))
				if opts.OnProgress != nil {
					opts.OnProgress(done, totalCount)
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, tile := range tiles {
			select {
			case jobs <- tile:
			case <-downloadCtx.Done():
				return
			}
		}
	}()

	wg.Wait()

	select {
	case err := <-errCh:
		return 0, err
	default:
	}

	if err := ctx.Err(); err != nil {
		return 0, err
	}

	actualWritten := int(writtenCount.Load())
	if actualWritten == 0 {
		return 0, fmt.Errorf("no tiles found in the requested bounds (all %d tiles returned HTTP 404)", totalCount)
	}

	if err := PackageTileDirToXtraMapCache(req, tempTileDir, tileExt, actualWritten, outputPath); err != nil {
		return 0, err
	}

	return actualWritten, nil
}

// PackageTileDirToXtraMapCache writes metadata, XML, HTML viewers, and all tiles under tileDir
// into a Viewscape-compatible .xtramapcache archive atomically via a .tmp file.
func PackageTileDirToXtraMapCache(req TileURLExportRequest, tileDir, tileExt string, actualWritten int, outputPath string) error {
	if actualWritten <= 0 {
		return fmt.Errorf("no tiles available to package")
	}

	minZoom := 0
	maxZoom := maxTileURLExportZoom
	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	tmpArchivePath := outputPath + ".tmp"
	_ = os.Remove(tmpArchivePath)

	outFile, err := os.OpenFile(tmpArchivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("failed to create temporary archive: %w", err)
	}

	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = outFile.Close()
			_ = os.Remove(tmpArchivePath)
		}
	}()

	zw := zip.NewWriter(outFile)
	if err := writeXtraMapCacheAssets(zw, req, actualWritten); err != nil {
		return err
	}

	for z := minZoom; z <= maxZoom; z++ {
		zTiles, err := CalculateXYZTilesForBounds(req.Bounds, z, z)
		if err != nil {
			return err
		}
		for _, tile := range zTiles {
			zipEntry := fmt.Sprintf("%d/%d/%d.%s", tile.Z, tile.X, tile.Y, tileExt)
			diskPath := filepath.Join(
				tileDir,
				fmt.Sprintf("%d", tile.Z),
				fmt.Sprintf("%d", tile.X),
				fmt.Sprintf("%d.%s", tile.Y, tileExt),
			)
			if _, statErr := os.Stat(diskPath); os.IsNotExist(statErr) {
				continue
			}
			if err := streamTileFileToZipWriter(zw, zipEntry, diskPath); err != nil {
				return err
			}
		}
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("could not finalize .xtramapcache archive: %w", err)
	}
	if err := outFile.Sync(); err != nil {
		return fmt.Errorf("could not flush .xtramapcache archive: %w", err)
	}
	if err := outFile.Close(); err != nil {
		return fmt.Errorf("could not close .xtramapcache archive: %w", err)
	}

	if err := os.Rename(tmpArchivePath, outputPath); err != nil {
		return fmt.Errorf("could not save final .xtramapcache file: %w", err)
	}

	cleanupTmp = false
	return nil
}

func streamTileFileToZipWriter(zw *zip.Writer, zipEntry, diskPath string) error {
	if !validTileZipPath.MatchString(zipEntry) {
		return fmt.Errorf("invalid tile ZIP path: %q", zipEntry)
	}

	f, err := os.Open(diskPath)
	if err != nil {
		return fmt.Errorf("failed to open temporary tile %s: %w", zipEntry, err)
	}
	defer f.Close()

	header := &zip.FileHeader{
		Name:     zipEntry,
		Method:   zip.Store,
		Modified: time.Now().UTC(),
	}
	w, err := zw.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("could not create ZIP entry %s: %w", zipEntry, err)
	}
	if _, err := io.Copy(w, f); err != nil {
		return fmt.Errorf("could not write tile %s: %w", zipEntry, err)
	}
	return nil
}

// ExtractXtraMapCachePreview unpacks a .xtramapcache archive safely into previewDir
// and returns the path to the offline index.html viewer.
func ExtractXtraMapCachePreview(cachePath, previewDir string) (string, error) {
	if strings.TrimSpace(cachePath) == "" {
		return "", fmt.Errorf(".xtramapcache file path is required")
	}

	zr, err := zip.OpenReader(cachePath)
	if err != nil {
		return "", fmt.Errorf("could not open .xtramapcache file: %w", err)
	}
	defer zr.Close()

	if previewDir == "" {
		previewDir, err = os.MkdirTemp("", "veracity-preview-*")
		if err != nil {
			return "", fmt.Errorf("could not create preview directory: %w", err)
		}
	} else if err := os.MkdirAll(previewDir, 0o755); err != nil {
		return "", fmt.Errorf("could not create preview directory: %w", err)
	}

	cleanRoot := filepath.Clean(previewDir) + string(os.PathSeparator)

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		targetPath := filepath.Join(previewDir, filepath.FromSlash(f.Name))
		cleanTarget := filepath.Clean(targetPath)
		if !strings.HasPrefix(cleanTarget, cleanRoot) {
			return "", fmt.Errorf("unsafe path in .xtramapcache archive: %q", f.Name)
		}

		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
			return "", fmt.Errorf("failed to create preview subdirectory: %w", err)
		}

		rc, err := f.Open()
		if err != nil {
			return "", fmt.Errorf("failed to read archive entry %s: %w", f.Name, err)
		}
		out, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return "", fmt.Errorf("failed to write preview file %s: %w", f.Name, err)
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, maxTileResponseSize+1024))
		closeOutErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return "", fmt.Errorf("failed to extract %s: %w", f.Name, copyErr)
		}
		if closeOutErr != nil {
			return "", fmt.Errorf("failed to close %s: %w", f.Name, closeOutErr)
		}
	}

	indexPath := filepath.Join(previewDir, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		return "", fmt.Errorf("archive does not contain index.html preview")
	}
	return indexPath, nil
}
