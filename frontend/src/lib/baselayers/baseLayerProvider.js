export const DEFAULT_WORLD_TILE_URL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

function resolveUrlWithBase(rawUrl, apiUrl = "") {
  const trimmed = String(rawUrl || "").trim()
  if (!trimmed) return ""
  if (/^https?:\/\//i.test(trimmed)) return trimmed
  if (trimmed.startsWith("/")) {
    const base = String(apiUrl || "").replace(/\/+$/, "")
    return base ? `${base}${trimmed}` : trimmed
  }
  return trimmed
}

function isValidTileOrStyleUrl(rawUrl) {
  const s = String(rawUrl || "").trim()
  if (!s) return false
  if (s.startsWith("/")) return true
  try {
    const parsed = new URL(s.replace(/\{[^}]+\}/g, "0"))
    return parsed.protocol === "http:" || parsed.protocol === "https:"
  } catch {
    return false
  }
}

/**
 * Normalizes the rendering provider strictly from explicit provider/source_type/rendering_source
 * fields — never from display name or hardcoded layer IDs.
 */
export function normalizeBaseLayerProvider(layer) {
  if (!layer || typeof layer !== "object") return ""

  const prov = String(layer.provider || "").trim().toLowerCase()
  const st = String(layer.source_type || "").trim().toLowerCase()
  const rs = layer.rendering_source || {}
  const rsProv = String(rs.provider || "").trim().toLowerCase()
  const rsMode = String(rs.mode || "").trim().toLowerCase()
  const linkType = String(rs.link_source_type || "").trim().toLowerCase()

  if (prov === "mappls" || rsProv === "mappls" || st === "mappls" || st === "composite" || rsMode === "composite") {
    return "mappls"
  }
  if (prov === "maplibre" || rsProv === "maplibre" || st === "maplibre" || st === "world_map" || layer.is_default) {
    return "maplibre"
  }
  if (linkType === "xyz" || linkType === "wmts" || linkType === "wms") {
    return linkType
  }
  if (st === "xyz" || st === "wmts" || st === "wms") {
    return st
  }
  if (prov === "xyz" || prov === "wmts" || prov === "wms") {
    return prov
  }
  if (
    layer.dataset_id ||
    rs.dataset_id ||
    prov === "local" ||
    st === "local" ||
    st === "raster" ||
    st === "geotiff" ||
    st === "tiff" ||
    st === "mbtiles" ||
    st === "tile_archive" ||
    st === "vector" ||
    st === "geopackage" ||
    rsMode === "image" ||
    rsMode === "vector"
  ) {
    return "local"
  }
  if (rsMode === "tiles" && (layer.tile_url || rs.tile_url || rs.tile_url_template)) {
    return "xyz"
  }
  return "unsupported"
}

function resolveCenterAndZoom(layer, provider) {
  const rs = layer?.rendering_source || {}
  if (rs.default_center && Number.isFinite(Number(rs.default_center.lng)) && Number.isFinite(Number(rs.default_center.lat))) {
    return {
      center: { lng: Number(rs.default_center.lng), lat: Number(rs.default_center.lat) },
      zoom: Number.isFinite(Number(rs.default_zoom)) ? Number(rs.default_zoom) : 12,
    }
  }
  if (Array.isArray(layer?.extent) && layer.extent.length === 4) {
    const [w, s, e, n] = layer.extent.map(Number)
    if ([w, s, e, n].every(Number.isFinite)) {
      const span = Math.max(Math.abs(e - w), Math.abs(n - s))
      const defaultZoom = span >= 120 ? 1.5 : span >= 20 ? 5 : span >= 2 ? 9 : 12
      return {
        center: { lng: (w + e) / 2, lat: (s + n) / 2 },
        zoom: Number.isFinite(Number(rs.default_zoom)) ? Number(rs.default_zoom) : defaultZoom,
      }
    }
  }
  if (provider === "mappls") {
    return { center: { lng: 78.9629, lat: 20.5937 }, zoom: 5 }
  }
  return { center: { lng: 0, lat: 20 }, zoom: 1.5 }
}

/**
 * Single source of truth for normalizing a base layer into both renderer config and API config.
 */
export function normalizeBaseLayerConfig(layer, { apiUrl = "" } = {}) {
  if (!layer || typeof layer !== "object") return null

  const provider = normalizeBaseLayerProvider(layer)
  const rs = layer.rendering_source || {}
  const renderer = provider === "mappls" ? "mappls" : provider === "unsupported" ? "unsupported" : "maplibre"
  const { center, zoom } = resolveCenterAndZoom(layer, provider)

  const bounds =
    Array.isArray(layer.extent) && layer.extent.length === 4 && layer.extent.every((v) => Number.isFinite(Number(v)))
      ? layer.extent.map(Number)
      : null

  const rawTileUrl = layer.tile_url || rs.tile_url || rs.tile_url_template || ""
  const resolvedTileUrl =
    rawTileUrl
      ? resolveUrlWithBase(rawTileUrl, apiUrl)
      : provider === "maplibre" && (layer.is_default || layer.source_type === "world_map")
        ? DEFAULT_WORLD_TILE_URL
        : ""

  const rawStyleUrl = layer.style_url || rs.style_url || ""
  const resolvedStyleUrl = rawStyleUrl ? resolveUrlWithBase(rawStyleUrl, apiUrl) : ""

  const dsId = layer.dataset_id || rs.dataset_id || ""
  const rawImageUrl = rs.image_url || (dsId && rs.mode === "image" ? `/datasets/${encodeURIComponent(dsId)}/source-image` : "")
  const rawGeojsonUrl = rs.geojson_url || (dsId && rs.mode === "vector" ? `/datasets/${encodeURIComponent(dsId)}/vectors` : "")

  const includeWMS = Boolean(
    provider === "mappls" &&
      (String(layer.source_type || "").toLowerCase() === "composite" ||
        String(rs.mode || "").toLowerCase() === "composite" ||
        Boolean(rs.wms_tile_url))
  )

  return {
    provider,
    renderer,
    baseLayerId: layer.id || "",
    sourceType: layer.source_type || "",
    sourceCRS: layer.source_crs || "EPSG:3857",
    isDefault: Boolean(layer.is_default || layer.source_type === "world_map"),
    tileUrl: resolvedTileUrl,
    styleUrl: resolvedStyleUrl,
    imageUrl: rawImageUrl ? resolveUrlWithBase(rawImageUrl, apiUrl) : "",
    geojsonUrl: rawGeojsonUrl ? resolveUrlWithBase(rawGeojsonUrl, apiUrl) : "",
    coordinates: Array.isArray(rs.coordinates) && rs.coordinates.length === 4 ? rs.coordinates : null,
    bounds,
    tileSize: Number(layer.tile_size || rs.tile_size || 256),
    minZoom: Number(rs.min_zoom ?? rs.tile_min_zoom ?? 0),
    maxZoom: Number(rs.max_zoom ?? rs.tile_max_zoom ?? 21),
    center,
    zoom,
    includeWMS,
    wmsTileUrl: rs.wms_tile_url ? resolveUrlWithBase(rs.wms_tile_url, apiUrl) : "",
    sdkConfigEndpoint: provider === "mappls" ? resolveUrlWithBase("/api/base-layers/mappls/sdk-config", apiUrl) : "",
    hasCredentials: Boolean(rs.has_credentials),
    credentialKeys: Array.isArray(rs.credential_keys) ? rs.credential_keys : [],
    localMode: String(rs.mode || (dsId ? "tiles" : "")).toLowerCase(),
    previewPath: layer.preview_path || "",
    attribution: rs.attribution || "",
  }
}

export function validateProviderConfig(config) {
  if (!config) {
    return { valid: false, error: "No base layer configuration selected." }
  }
  if (config.provider === "unsupported") {
    return {
      valid: false,
      error: `Unsupported base layer provider "${config.sourceType || "unknown"}".`,
    }
  }
  if (config.provider === "mappls") {
    return { valid: true, error: "" }
  }
  if (config.provider === "maplibre") {
    if (config.styleUrl) {
      return isValidTileOrStyleUrl(config.styleUrl)
        ? { valid: true, error: "" }
        : { valid: false, error: `Invalid MapLibre style URL: ${config.styleUrl}` }
    }
    if (config.tileUrl) {
      return isValidTileOrStyleUrl(config.tileUrl)
        ? { valid: true, error: "" }
        : { valid: false, error: `Invalid MapLibre tile URL: ${config.tileUrl}` }
    }
    return { valid: false, error: "MapLibre base layer is missing style_url or tile_url." }
  }
  if (config.provider === "xyz" || config.provider === "wmts" || config.provider === "wms") {
    if (!config.tileUrl || !isValidTileOrStyleUrl(config.tileUrl)) {
      return {
        valid: false,
        error: `${config.provider.toUpperCase()} base layer has missing or invalid tile URL.`,
      }
    }
    return { valid: true, error: "" }
  }
  if (config.provider === "local") {
    if (config.tileUrl && isValidTileOrStyleUrl(config.tileUrl)) return { valid: true, error: "" }
    if (config.imageUrl && isValidTileOrStyleUrl(config.imageUrl)) return { valid: true, error: "" }
    if (config.geojsonUrl && isValidTileOrStyleUrl(config.geojsonUrl)) return { valid: true, error: "" }
    if (config.previewPath) return { valid: true, error: "" }
    return { valid: false, error: "Local base layer has no tile, image, or vector source." }
  }
  return { valid: false, error: "Unable to validate base layer provider configuration." }
}

/**
 * Generates the API configuration directly from the normalized base layer configuration
 * so the preview renderer and generated API always share the exact same single source of truth.
 */
export function buildBaseLayerApiConfig(layer, options = {}) {
  const cfg = normalizeBaseLayerConfig(layer, options)
  if (!cfg) return null

  const base = {
    provider: cfg.provider,
    renderer: cfg.renderer,
    base_layer_id: cfg.baseLayerId,
    source_type: cfg.sourceType,
    source_crs: cfg.sourceCRS,
    center: cfg.center,
    zoom: cfg.zoom,
    extent: cfg.bounds,
  }

  if (cfg.provider === "mappls") {
    return {
      ...base,
      sdk_config_endpoint: cfg.sdkConfigEndpoint,
      include_wms: cfg.includeWMS,
      ...(cfg.wmsTileUrl ? { wms_tile_url: cfg.wmsTileUrl } : {}),
    }
  }

  return {
    ...base,
    ...(cfg.styleUrl ? { style_url: cfg.styleUrl } : {}),
    ...(cfg.tileUrl ? { tile_url: cfg.tileUrl } : {}),
    ...(cfg.imageUrl ? { image_url: cfg.imageUrl } : {}),
    ...(cfg.geojsonUrl ? { geojson_url: cfg.geojsonUrl } : {}),
    tile_size: cfg.tileSize,
    min_zoom: cfg.minZoom,
    max_zoom: cfg.maxZoom,
    ...(cfg.hasCredentials ? { has_credentials: true, credential_keys: cfg.credentialKeys } : {}),
  }
}
