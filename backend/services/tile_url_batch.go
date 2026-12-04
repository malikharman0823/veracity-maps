package services

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
)

const (
	defaultTileWorkers = 8
	maxTileWorkers     = 16
	maxTotalTileBytes  = 256 * 1024 * 1024 // 256 MB
)

// DownloadedTile represents one downloaded tile and its ZIP path.
type DownloadedTile struct {
	Path string
	Data []byte
}

// DownloadXYZTiles downloads all requested tiles concurrently using the SSRF-safe HTTP client.
func DownloadXYZTiles(
	ctx context.Context,
	req TileURLExportRequest,
) ([]DownloadedTile, error) {
	return downloadXYZTilesWithClient(ctx, req, NewSafeTileHTTPClient())
}

func downloadXYZTilesWithClient(
	ctx context.Context,
	req TileURLExportRequest,
	client *http.Client,
) ([]DownloadedTile, error) {

	if err := ValidateTileURLExportRequest(req); err != nil {
		return nil, err
	}

	minZoom := 0
	maxZoom := 21

	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}
	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}

	tiles, err := CalculateXYZTilesForBounds(
		req.Bounds,
		minZoom,
		maxZoom,
	)
	if err != nil {
		return nil, fmt.Errorf("tile calculation failed: %w", err)
	}

	workers := req.Workers
	if workers == 0 {
		workers = defaultTileWorkers
	}
	if workers > maxTileWorkers {
		return nil, fmt.Errorf("maximum %d workers allowed", maxTileWorkers)
	}
	if workers > len(tiles) {
		workers = len(tiles)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	downloadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	if client == nil {
		client = NewSafeTileHTTPClient()
	}

	jobs := make(chan xyzTileCoord)
	results := make(chan DownloadedTile, workers)
	errors := make(chan error, 1)

	var wg sync.WaitGroup
	var totalBytes atomic.Int64

	// Start workers.
	for i := 0; i < workers; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for tile := range jobs {
				if downloadCtx.Err() != nil {
					return
				}

				data, err := FetchXYZTile(
					downloadCtx,
					client,
					req.URLTemplate,
					tile.z,
					tile.x,
					tile.y,
				)

				if err != nil {
					select {
					case errors <- fmt.Errorf(
						"failed to download tile %d/%d/%d: %w",
						tile.z, tile.x, tile.y, err,
					):
					default:
					}

					cancel()
					return
				}

				size := totalBytes.Add(int64(len(data)))
				if size > maxTotalTileBytes {
					select {
					case errors <- fmt.Errorf(
						"total tile download exceeds the 256 MB limit",
					):
					default:
					}

					cancel()
					return
				}

				results <- DownloadedTile{
					Path: fmt.Sprintf(
						"%d/%d/%d.png",
						tile.z,
						tile.x,
						tile.y,
					),
					Data: data,
				}
			}
		}()
	}

	// Feed tile coordinates to workers.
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

	// Close results after all workers finish.
	go func() {
		wg.Wait()
		close(results)
	}()

	downloaded := make([]DownloadedTile, 0, len(tiles))

	for result := range results {
		downloaded = append(downloaded, result)
	}

	select {
	case err := <-errors:
		return nil, err
	default:
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if len(downloaded) != len(tiles) {
		return nil, fmt.Errorf(
			"incomplete download: received %d of %d tiles",
			len(downloaded),
			len(tiles),
		)
	}

	return downloaded, nil
}
