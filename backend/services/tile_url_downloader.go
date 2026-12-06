package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/services/tileauth"
)

const maxTileResponseSize = 10 * 1024 * 1024 // 10 MB

// ErrTileNotFound indicates the tile server returned HTTP 404 for a coordinate.
var ErrTileNotFound = errors.New("tile not found (HTTP 404)")

// FetchXYZTile downloads and validates one XYZ tile.
func FetchXYZTile(
	ctx context.Context,
	client *http.Client,
	urlTemplate string,
	z, x, y int,
) ([]byte, error) {
	return FetchTileWithOptions(ctx, client, urlTemplate, z, x, y, nil, 0)
}

// FetchTileWithOptions downloads and validates one XYZ or TMS tile with optional auth and retries.
func FetchTileWithOptions(
	ctx context.Context,
	client *http.Client,
	urlTemplate string,
	z, x, y int,
	auth *tileauth.AppliedAuth,
	maxRetries int,
) ([]byte, error) {
	if client == nil {
		return nil, fmt.Errorf("HTTP client is required")
	}

	if z < 0 || x < 0 || y < 0 {
		return nil, fmt.Errorf("tile coordinates cannot be negative")
	}

	urlTemplate = tileauth.NormalizeTemplate(urlTemplate)
	tmsY := (1 << uint(z)) - 1 - y

	tileURL := strings.NewReplacer(
		"{z}", strconv.Itoa(z),
		"{x}", strconv.Itoa(x),
		"{y}", strconv.Itoa(y),
		"{-y}", strconv.Itoa(tmsY),
	).Replace(urlTemplate)

	var err error
	tileURL, err = auth.ApplyToURL(tileURL)
	if err != nil {
		return nil, err
	}

	if err := ValidateTileServerURL(tileURL); err != nil {
		return nil, err
	}

	var lastErr error
	attempts := maxRetries + 1
	if attempts < 1 {
		attempts = 1
	}

	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<uint(attempt-1)) * 250 * time.Millisecond
			if backoff > 4*time.Second {
				backoff = 4 * time.Second
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		data, retryable, err := fetchTileOnce(ctx, client, tileURL, auth)
		if err == nil {
			return data, nil
		}
		lastErr = err
		if !retryable || ctx.Err() != nil {
			break
		}
	}

	return nil, lastErr
}

func fetchTileOnce(
	ctx context.Context,
	client *http.Client,
	tileURL string,
	auth *tileauth.AppliedAuth,
) ([]byte, bool, error) {
	if auth != nil {
		if err := auth.EnsureValidToken(ctx); err != nil {
			return nil, false, fmt.Errorf("authentication refresh failed: %s", auth.Redact(err.Error()))
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tileURL, nil)
	if err != nil {
		return nil, false, fmt.Errorf("could not create tile request: %s", auth.Redact(err.Error()))
	}

	req.Header.Set("Accept", "image/png,image/jpeg,image/*")
	req.Header.Set("User-Agent", "VeracityMaps-TileExporter/1.0")
	auth.ApplyToRequest(req)

	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return nil, ctx.Err() == nil, fmt.Errorf("tile download failed: %s", auth.Redact(urlErr.Err.Error()))
		}
		return nil, ctx.Err() == nil, fmt.Errorf("tile download failed: %s", auth.Redact(err.Error()))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrTileNotFound
	}
	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode >= 500
		return nil, retryable, fmt.Errorf("tile server returned HTTP status %d", resp.StatusCode)
	}

	if resp.ContentLength > maxTileResponseSize {
		return nil, false, fmt.Errorf("tile response exceeds the 10 MB limit")
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxTileResponseSize+1))
	if err != nil {
		return nil, true, fmt.Errorf("could not read tile response: %s", auth.Redact(err.Error()))
	}

	if len(data) == 0 {
		return nil, false, fmt.Errorf("tile server returned an empty response")
	}
	if len(data) > maxTileResponseSize {
		return nil, false, fmt.Errorf("tile response exceeds the 10 MB limit")
	}

	if isVectorTilePayload(tileURL, resp.Header.Get("Content-Type"), data) {
		return data, false, nil
	}

	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("tile response is not a valid PNG: %w", err)
	}

	if config.Width != 256 || config.Height != 256 {
		return nil, false, fmt.Errorf(
			"invalid tile dimensions: expected 256x256, received %dx%d",
			config.Width,
			config.Height,
		)
	}

	if format == "png" {
		if !bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
			return nil, false, fmt.Errorf("tile response is not a valid PNG")
		}
		return data, false, nil
	}

	if format == "jpeg" {
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, false, fmt.Errorf("could not decode JPEG tile: %w", err)
		}
		var pngBuf bytes.Buffer
		if err := png.Encode(&pngBuf, img); err != nil {
			return nil, false, fmt.Errorf("could not convert JPEG tile to PNG: %w", err)
		}
		return pngBuf.Bytes(), false, nil
	}

	return nil, false, fmt.Errorf("only PNG and JPEG tiles are currently supported (got %s)", format)
}

func isVectorTilePayload(tileURL, contentType string, data []byte) bool {
	lowerCT := strings.ToLower(contentType)
	if strings.Contains(lowerCT, "protobuf") || strings.Contains(lowerCT, "mapbox-vector-tile") {
		return !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<"))
	}
	if parsed, err := url.Parse(strings.ToLower(tileURL)); err == nil {
		if strings.HasSuffix(parsed.Path, ".pbf") || strings.HasSuffix(parsed.Path, ".mvt") {
			return !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<"))
		}
	}
	return false
}
