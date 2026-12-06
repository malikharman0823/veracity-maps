package tileauth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// TestTileAccess performs a controlled request to a sample tile coordinate and validates
// HTTP status, content type, image format, and 256x256 dimensions.
func TestTileAccess(ctx context.Context, client *http.Client, urlTemplate string, auth *AppliedAuth) (*AccessTestResult, error) {
	if client == nil {
		return nil, fmt.Errorf("HTTP client is required")
	}

	if auth != nil {
		if err := auth.EnsureValidToken(ctx); err != nil {
			return &AccessTestResult{
				AuthApplied:     true,
				FailureCategory: "token_error",
				ErrorMessage:    auth.Redact(err.Error()),
			}, fmt.Errorf("authentication token error: %s", auth.Redact(err.Error()))
		}
	}

	normalized := NormalizeTemplate(urlTemplate)
	sampleURL := strings.NewReplacer(
		"{z}", "1",
		"{x}", "0",
		"{y}", "0",
		"{-y}", "0",
	).Replace(normalized)

	var err error
	sampleURL, err = auth.ApplyToURL(sampleURL)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sampleURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build tile test request: %w", err)
	}
	req.Header.Set("Accept", "image/png,image/jpeg,image/*")
	req.Header.Set("User-Agent", "VeracityMaps-TileCLI/1.0")
	auth.ApplyToRequest(req)

	res := &AccessTestResult{
		AuthApplied: auth != nil,
	}

	resp, err := client.Do(req)
	if err != nil {
		var urlErr *url.Error
		msg := err.Error()
		if errors.As(err, &urlErr) {
			msg = urlErr.Err.Error()
		}
		res.FailureCategory = "network_error"
		res.ErrorMessage = auth.Redact(msg)
		return res, fmt.Errorf("tile endpoint unreachable: %s", res.ErrorMessage)
	}
	defer resp.Body.Close()

	res.Reachable = true
	res.StatusCode = resp.StatusCode
	res.ContentType = resp.Header.Get("Content-Type")

	data, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		res.FailureCategory = "read_error"
		res.ErrorMessage = auth.Redact(err.Error())
		return res, fmt.Errorf("could not read tile response: %s", res.ErrorMessage)
	}

	if resp.StatusCode != http.StatusOK {
		res.FailureCategory = categorizeHTTPFailure(resp.StatusCode)
		res.ErrorMessage = fmt.Sprintf("tile server returned HTTP %d", resp.StatusCode)
		return res, fmt.Errorf("tile access failed with HTTP %d", resp.StatusCode)
	}

	if strings.Contains(strings.ToLower(res.ContentType), "text/html") {
		res.FailureCategory = "html_response"
		res.ErrorMessage = "server returned HTML instead of a tile (possible login or error page)"
		return res, fmt.Errorf("%s", res.ErrorMessage)
	}

	if isVectorTileResponse(sampleURL, res.ContentType, data) {
		res.ValidImage = true
		res.ImageFormat = "pbf"
		return res, nil
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		res.FailureCategory = "invalid_image"
		res.ErrorMessage = fmt.Sprintf("response is not a valid image: %v", err)
		return res, fmt.Errorf("%s", res.ErrorMessage)
	}

	res.ValidImage = true
	res.ImageFormat = format
	res.Width = cfg.Width
	res.Height = cfg.Height

	if cfg.Width != 256 || cfg.Height != 256 {
		res.ValidImage = false
		res.FailureCategory = "invalid_dimensions"
		res.ErrorMessage = fmt.Sprintf("expected 256x256 tile, got %dx%d", cfg.Width, cfg.Height)
		return res, fmt.Errorf("%s", res.ErrorMessage)
	}

	return res, nil
}

func categorizeHTTPFailure(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusTooManyRequests:
		return "rate_limited"
	default:
		return "http_error"
	}
}

func hasPNGOrJPEGSignature(data []byte) bool {
	if bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}) {
		return true
	}
	return len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF
}

func isVectorTileResponse(sampleURL, contentType string, data []byte) bool {
	if len(data) == 0 {
		return false
	}
	lowerURL := strings.ToLower(sampleURL)
	lowerCT := strings.ToLower(contentType)
	if strings.Contains(lowerCT, "protobuf") || strings.Contains(lowerCT, "mapbox-vector-tile") {
		return true
	}
	if parsed, err := url.Parse(lowerURL); err == nil {
		if strings.HasSuffix(parsed.Path, ".pbf") || strings.HasSuffix(parsed.Path, ".mvt") {
			return !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<"))
		}
	}
	return false
}
