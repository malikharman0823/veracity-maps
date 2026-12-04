package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const maxTileResponseSize = 10 * 1024 * 1024 // 10 MB

// FetchXYZTile downloads and validates one XYZ tile.
func FetchXYZTile(
	ctx context.Context,
	client *http.Client,
	urlTemplate string,
	z, x, y int,
) ([]byte, error) {

	if client == nil {
		return nil, fmt.Errorf("HTTP client is required")
	}

	if z < 0 || x < 0 || y < 0 {
		return nil, fmt.Errorf("tile coordinates cannot be negative")
	}

	// Normalize encoded placeholders.
	urlTemplate = NormalizeTileURLTemplate(urlTemplate)

	// Replace XYZ placeholders.
	tileURL := strings.NewReplacer(
		"{z}", strconv.Itoa(z),
		"{x}", strconv.Itoa(x),
		"{y}", strconv.Itoa(y),
	).Replace(urlTemplate)

	// Validate the final tile URL.
	if err := ValidateTileServerURL(tileURL); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		tileURL,
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("could not create tile request: %w", err)
	}

	req.Header.Set("Accept", "image/png")
	req.Header.Set("User-Agent", "VeracityMaps-TileExporter/1.0")

	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return nil, fmt.Errorf("tile download failed: %w", urlErr.Err)
		}
		return nil, fmt.Errorf("tile download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"tile server returned HTTP status %d",
			resp.StatusCode,
		)
	}

	if resp.ContentLength > maxTileResponseSize {
		return nil, fmt.Errorf("tile response exceeds the 10 MB limit")
	}

	// Read at most 10 MB + 1 byte to detect oversized responses.
	data, err := io.ReadAll(
		io.LimitReader(resp.Body, maxTileResponseSize+1),
	)
	if err != nil {
		return nil, fmt.Errorf("could not read tile response: %w", err)
	}

	if len(data) == 0 {
		return nil, fmt.Errorf("tile server returned an empty response")
	}

	if len(data) > maxTileResponseSize {
		return nil, fmt.Errorf("tile response exceeds the 10 MB limit")
	}

	// Verify PNG signature.
	if !bytes.HasPrefix(data, []byte{
		0x89, 0x50, 0x4E, 0x47,
		0x0D, 0x0A, 0x1A, 0x0A,
	}) {
		return nil, fmt.Errorf("tile response is not a valid PNG")
	}

	// Read image dimensions without decoding the entire image.
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("could not decode tile image: %w", err)
	}

	if format != "png" {
		return nil, fmt.Errorf("only PNG tiles are currently supported")
	}

	if config.Width != 256 || config.Height != 256 {
		return nil, fmt.Errorf(
			"invalid tile dimensions: expected 256x256, received %dx%d",
			config.Width,
			config.Height,
		)
	}

	return data, nil
}
