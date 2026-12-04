package services

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
)

const (
	maxTileURLExportTiles = 100000
	maxTileURLExportZoom  = 21
)

var validTileLayerID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// Normalize encoded XYZ placeholders.
func NormalizeTileURLTemplate(template string) string {
	replacer := strings.NewReplacer(
		"%7Bz%7D", "{z}",
		"%7bz%7d", "{z}",
		"%7Bx%7D", "{x}",
		"%7bx%7d", "{x}",
		"%7By%7D", "{y}",
		"%7by%7d", "{y}",
	)

	return replacer.Replace(strings.TrimSpace(template))
}

func ValidateTileURLExportRequest(req TileURLExportRequest) error {
	sourceType := strings.ToLower(strings.TrimSpace(req.SourceType))

	if sourceType != "xyz" && sourceType != "tms" {
		return fmt.Errorf("currently only XYZ and TMS tile sources are supported")
	}

	if strings.TrimSpace(req.Name) == "" {
		return fmt.Errorf("base layer name is required")
	}

	if !validTileLayerID.MatchString(strings.TrimSpace(req.ID)) {
		return fmt.Errorf("ID must contain only letters, numbers, underscores or hyphens")
	}

	template := NormalizeTileURLTemplate(req.URLTemplate)

	if template == "" {
		return fmt.Errorf("tile URL template is required")
	}

	if strings.Count(template, "{z}") != 1 {
		return fmt.Errorf("URL template must contain exactly one {z} placeholder")
	}
	if strings.Count(template, "{x}") != 1 {
		return fmt.Errorf("URL template must contain exactly one {x} placeholder")
	}
	yCount := strings.Count(template, "{y}")
	negYCount := strings.Count(template, "{-y}")
	if yCount+negYCount != 1 {
		return fmt.Errorf("URL template must contain exactly one {y} or {-y} placeholder")
	}

	testURL := strings.NewReplacer(
		"{z}", "10",
		"{x}", "512",
		"{y}", "384",
		"{-y}", "384",
	).Replace(template)

	parsedURL, err := url.Parse(testURL)
	if err != nil {
		return fmt.Errorf("invalid tile URL: %w", err)
	}

	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return fmt.Errorf("tile URL must use HTTP or HTTPS")
	}

	if parsedURL.Hostname() == "" {
		return fmt.Errorf("tile URL must contain a hostname")
	}

	if parsedURL.User != nil {
		return fmt.Errorf("credentials must not be embedded in the URL")
	}

	if parsedURL.Fragment != "" {
		return fmt.Errorf("URL fragments are not supported")
	}

	if len(req.Bounds) != 4 {
		return fmt.Errorf("bounds must contain [west, south, east, north]")
	}

	west, south, east, north := req.Bounds[0], req.Bounds[1], req.Bounds[2], req.Bounds[3]

	for _, value := range req.Bounds {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("bounds must contain valid numeric coordinates")
		}
	}

	if west < -180 || east > 180 || west >= east {
		return fmt.Errorf("longitude bounds must satisfy -180 <= west < east <= 180")
	}

	if south < -85.05112878 || north > 85.05112878 || south >= north {
		return fmt.Errorf("XYZ latitude bounds must satisfy -85.05112878 <= south < north <= 85.05112878")
	}

	minZoom := 0
	maxZoom := 21

	if req.MinZoom != nil {
		minZoom = *req.MinZoom
	}

	if req.MaxZoom != nil {
		maxZoom = *req.MaxZoom
	}

	if minZoom < 0 || maxZoom > maxTileURLExportZoom || minZoom > maxZoom {
		return fmt.Errorf(
			"zoom range must satisfy 0 <= min_zoom <= max_zoom <= %d",
			maxTileURLExportZoom,
		)
	}

	if req.TileSize != 0 && req.TileSize != 256 {
		return fmt.Errorf("tile size must be 256 for the current package format")
	}

	if req.Workers < 0 || req.Workers > 16 {
		return fmt.Errorf("workers must be 0 (default) or between 1 and 16")
	}

	tiles, err := CalculateXYZTilesForBounds(req.Bounds, minZoom, maxZoom)
	if err != nil {
		return fmt.Errorf("could not calculate tile coverage: %w", err)
	}

	if len(tiles) == 0 {
		return fmt.Errorf("no tiles intersect the selected bounds")
	}

	if len(tiles) > maxTileURLExportTiles {
		return fmt.Errorf(
			"export contains %d tiles; maximum allowed is %d",
			len(tiles),
			maxTileURLExportTiles,
		)
	}

	return nil
}
