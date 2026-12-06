package tileauth

import (
	"net/url"
	"strings"
)

type providerProfile struct {
	domainSuffix string
	name         string
	defaultAuth  AuthType
	paramName    string
	requiredVars []string
}

var knownProviders = []providerProfile{
	{domainSuffix: "openstreetmap.org", name: "OpenStreetMap", defaultAuth: AuthTypeNone},
	{domainSuffix: "opentopomap.org", name: "OpenTopoMap", defaultAuth: AuthTypeNone},
	{domainSuffix: "arcgisonline.com", name: "ArcGIS Online", defaultAuth: AuthTypeNone},
	{domainSuffix: "arcgis.com", name: "ArcGIS", defaultAuth: AuthTypeAPIKey, paramName: "token", requiredVars: []string{"TILE_API_KEY"}},
	{domainSuffix: "mapbox.com", name: "Mapbox", defaultAuth: AuthTypeOAuth2AccessToken, paramName: "access_token", requiredVars: []string{"MAPBOX_ACCESS_TOKEN"}},
	{domainSuffix: "maptiler.com", name: "MapTiler", defaultAuth: AuthTypeAPIKey, paramName: "key", requiredVars: []string{"TILE_API_KEY"}},
	{domainSuffix: "stadiamaps.com", name: "Stadia Maps", defaultAuth: AuthTypeAPIKey, paramName: "api_key", requiredVars: []string{"TILE_API_KEY"}},
	{domainSuffix: "thunderforest.com", name: "Thunderforest", defaultAuth: AuthTypeAPIKey, paramName: "apikey", requiredVars: []string{"TILE_API_KEY"}},
	{domainSuffix: "googleapis.com", name: "Google Maps", defaultAuth: AuthTypeAPIKey, paramName: "key", requiredVars: []string{"TILE_API_KEY"}},
	{domainSuffix: "virtualearth.net", name: "Bing Maps", defaultAuth: AuthTypeAPIKey, paramName: "key", requiredVars: []string{"TILE_API_KEY"}},
}

var apiKeyQueryNames = []string{"key", "api_key", "apikey", "x-api-key", "subscription-key"}
var tokenQueryNames = []string{"access_token", "token", "auth_token"}

// DetectProvider identifies known tile providers from the hostname.
func DetectProvider(hostname string) string {
	host := strings.ToLower(strings.TrimSpace(hostname))
	for _, p := range knownProviders {
		if host == p.domainSuffix || strings.HasSuffix(host, "."+p.domainSuffix) {
			return p.name
		}
	}
	return "Unknown"
}

func findProviderProfile(hostname string) (providerProfile, bool) {
	host := strings.ToLower(strings.TrimSpace(hostname))
	for _, p := range knownProviders {
		if host == p.domainSuffix || strings.HasSuffix(host, "."+p.domainSuffix) {
			return p, true
		}
	}
	return providerProfile{}, false
}

// DetectTileSchemeAndPlaceholders inspects the URL template for XYZ or TMS placeholders.
func DetectTileSchemeAndPlaceholders(normalizedURL string) (scheme string, placeholders []string) {
	for _, ph := range []string{"{z}", "{x}", "{y}", "{-y}"} {
		if strings.Contains(normalizedURL, ph) {
			placeholders = append(placeholders, ph)
		}
	}

	hasZ := strings.Contains(normalizedURL, "{z}")
	hasX := strings.Contains(normalizedURL, "{x}")
	hasY := strings.Contains(normalizedURL, "{y}")
	hasNegY := strings.Contains(normalizedURL, "{-y}")

	switch {
	case hasZ && hasX && hasNegY:
		return "TMS", placeholders
	case hasZ && hasX && hasY:
		return "XYZ", placeholders
	default:
		return "Unknown", placeholders
	}
}

// DetectImageFormat infers the tile image format from the URL path.
func DetectImageFormat(parsedURL *url.URL) string {
	if parsedURL == nil {
		return "Unknown"
	}
	lowerPath := strings.ToLower(parsedURL.Path)
	switch {
	case strings.HasSuffix(lowerPath, ".png"):
		return "PNG"
	case strings.HasSuffix(lowerPath, ".jpg"), strings.HasSuffix(lowerPath, ".jpeg"):
		return "JPEG"
	case strings.HasSuffix(lowerPath, ".webp"):
		return "WEBP"
	case strings.HasSuffix(lowerPath, ".pbf"), strings.HasSuffix(lowerPath, ".mvt"):
		return "PBF"
	default:
		return "PNG"
	}
}

func detectAuthFromURLStructure(normalizedURL string, parsedURL *url.URL) (AuthType, string, string, []string) {
	query := parsedURL.Query()
	for _, name := range apiKeyQueryNames {
		if query.Has(name) {
			return AuthTypeAPIKey, "query", name, []string{"TILE_API_KEY"}
		}
	}
	for _, name := range tokenQueryNames {
		if query.Has(name) {
			return AuthTypeBearer, "query", name, []string{"TILE_ACCESS_TOKEN"}
		}
	}

	lower := strings.ToLower(normalizedURL)
	for _, ph := range []string{"{api_key}", "{apikey}", "{key}"} {
		if strings.Contains(lower, ph) {
			return AuthTypeAPIKey, "path", ph, []string{"TILE_API_KEY"}
		}
	}
	for _, ph := range []string{"{access_token}", "{token}"} {
		if strings.Contains(lower, ph) {
			return AuthTypeBearer, "path", ph, []string{"TILE_ACCESS_TOKEN"}
		}
	}

	return AuthTypeUnknown, "", "", nil
}
