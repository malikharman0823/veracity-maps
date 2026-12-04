import {
  CUSTOM_BASE_SOURCE_ID,
  CUSTOM_BASE_RASTER_LAYER_ID,
  CUSTOM_BASE_VECTOR_FILL_ID,
  CUSTOM_BASE_VECTOR_LINE_ID,
  findFirstWorkspaceLayerId,
} from "./baseLayerUtils.js"

const TRANSIENT_PARAMS = new Set(["random", "autozindex", "crossorigin"])
const SUPPORTED_IMAGE_FORMATS = new Set(["image/png", "image/jpeg", "image/jpg", "image/webp"])

// In-memory credential vault keyed by WMS base layer ID.
// Credentials are never persisted to public workspace configs or logged.
const wmsCredentialVault = new Map()

export function setWmsCredential(layerId, accessToken) {
  if (!layerId || !accessToken) return
  wmsCredentialVault.set(layerId, accessToken)
}

export function getWmsCredential(layerId) {
  if (!layerId) return ""
  return wmsCredentialVault.get(layerId) || ""
}

export function removeWmsCredential(layerId) {
  if (!layerId) return
  wmsCredentialVault.delete(layerId)
}

export function clearWmsCredentials() {
  wmsCredentialVault.clear()
}

function normalizeBearerToken(rawToken) {
  const trimmed = String(rawToken || "").trim()
  if (!trimmed) return ""
  if (/^bearer\s+/i.test(trimmed)) {
    const tokenPart = trimmed.replace(/^bearer\s+/i, "").trim()
    return tokenPart ? `Bearer ${tokenPart}` : ""
  }
  return `Bearer ${trimmed}`
}

function mercatorToLonLat(x, y) {
  const R = 6378137.0
  const lon = (x / R) * (180 / Math.PI)
  const lat = (2 * Math.atan(Math.exp(y / R)) - Math.PI / 2) * (180 / Math.PI)
  return [
    Math.max(-180, Math.min(180, lon)),
    Math.max(-85.051129, Math.min(85.051129, lat)),
  ]
}

function parseBboxToWgs84Extent(bboxParts) {
  if (!Array.isArray(bboxParts) || bboxParts.length !== 4) return null
  const nums = bboxParts.map(Number)
  if (nums.some((n) => !Number.isFinite(n))) return null
  const [minX, minY, maxX, maxY] = nums
  if (minX >= maxX || minY >= maxY) return null
  const [west, south] = mercatorToLonLat(minX, minY)
  const [east, north] = mercatorToLonLat(maxX, maxY)
  return [west, south, east, north]
}

function getCaseInsensitiveParams(searchParams) {
  const map = new Map()
  for (const [key, value] of searchParams.entries()) {
    const lower = key.toLowerCase()
    if (!TRANSIENT_PARAMS.has(lower) && !map.has(lower)) {
      map.set(lower, value)
    }
  }
  return map
}

/**
 * Parses and validates a Mappls WMS 1.1.1 GetMap URL into a normalized configuration object.
 */
export function parseMapplsWMSUrl(rawUrl) {
  const input = String(rawUrl || "").trim()
  if (!input) {
    throw new Error("Please enter a Mappls WMS GetMap URL.")
  }

  let parsed
  try {
    parsed = new URL(input)
  } catch {
    throw new Error("Invalid URL format. Please provide a complete http(s) WMS GetMap URL.")
  }

  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error("WMS URL must use http:// or https://.")
  }
  if (!parsed.hostname || !parsed.pathname || parsed.pathname === "/") {
    throw new Error("Invalid WMS endpoint URL.")
  }

  const params = getCaseInsensitiveParams(parsed.searchParams)

  const service = String(params.get("service") || "").trim().toUpperCase()
  if (service !== "WMS") {
    throw new Error("Missing or invalid WMS parameter: SERVICE must be WMS.")
  }

  const request = String(params.get("request") || "").trim()
  if (request.toLowerCase() !== "getmap") {
    throw new Error("Missing or invalid WMS parameter: REQUEST must be GetMap.")
  }

  const version = String(params.get("version") || "").trim()
  if (version !== "1.1.1") {
    throw new Error(
      version
        ? `Unsupported WMS version "${version}". Only WMS 1.1.1 is supported.`
        : "Missing required WMS VERSION=1.1.1 parameter."
    )
  }

  const layers = String(params.get("layers") || "").trim()
  if (!layers) {
    throw new Error("Missing required WMS LAYERS parameter.")
  }

  const styles = String(params.get("styles") || "").trim()

  const rawFormat = String(params.get("format") || "image/png").trim().toLowerCase()
  if (!SUPPORTED_IMAGE_FORMATS.has(rawFormat)) {
    throw new Error(`Unsupported WMS image format "${rawFormat}". Expected image/png or image/jpeg.`)
  }

  const rawSrs = String(params.get("srs") || params.get("crs") || "EPSG:3857").trim().toUpperCase()
  if (rawSrs !== "EPSG:3857") {
    throw new Error(`Unsupported CRS "${rawSrs}". Only EPSG:3857 is supported.`)
  }

  const rawToken = params.get("access_token") || ""
  const accessToken = normalizeBearerToken(rawToken)
  if (!accessToken) {
    throw new Error("Missing required authentication parameter (access_token).")
  }

  const transparentRaw = String(params.get("transparent") || "true").trim().toLowerCase()
  const transparent = transparentRaw !== "false"

  const rawBbox = String(params.get("bbox") || "").trim()
  const bboxParts = rawBbox ? rawBbox.split(",").map((v) => Number(v.trim())) : null
  const validBbox =
    bboxParts && bboxParts.length === 4 && bboxParts.every((n) => Number.isFinite(n)) ? bboxParts : null
  const extent = validBbox ? parseBboxToWgs84Extent(validBbox) : null

  const width = Number.parseInt(params.get("width") || "", 10)
  const height = Number.parseInt(params.get("height") || "", 10)

  const endpoint = `${parsed.origin}${parsed.pathname}`

  return {
    endpoint,
    service: "WMS",
    request: "GetMap",
    version: "1.1.1",
    layers,
    styles,
    format: rawFormat,
    transparent,
    srs: "EPSG:3857",
    crs: "EPSG:3857",
    bbox: validBbox,
    extent,
    width: Number.isFinite(width) && width > 0 ? width : null,
    height: Number.isFinite(height) && height > 0 ? height : null,
    access_token: accessToken,
    has_auth: true,
  }
}

/**
 * Generates a dynamic MapLibre raster tile URL template from a parsed Mappls WMS configuration.
 * Leaves the {bbox-epsg-3857} placeholder unencoded as required by MapLibre GL JS.
 */
export function buildMapplsWMSTileUrl(config, overrideToken = "") {
  if (!config || !config.endpoint || !config.layers) {
    throw new Error("Invalid Mappls WMS configuration: endpoint and layers are required.")
  }

  const token = normalizeBearerToken(overrideToken || config.access_token || "")
  const params = new URLSearchParams()
  params.set("SERVICE", "WMS")
  params.set("REQUEST", "GetMap")
  params.set("VERSION", "1.1.1")
  params.set("LAYERS", config.layers)
  params.set("STYLES", config.styles || "")
  params.set("FORMAT", config.format || "image/png")
  params.set("TRANSPARENT", config.transparent === false ? "false" : "true")
  params.set("SRS", "EPSG:3857")
  params.set("WIDTH", "256")
  params.set("HEIGHT", "256")
  if (token) {
    params.set("access_token", token)
  }

  // Append BBOX={bbox-epsg-3857} literally so MapLibre substitutes the tile Mercator bounds.
  return `${config.endpoint}?${params.toString()}&BBOX={bbox-epsg-3857}`
}

/**
 * Builds a non-sensitive customBaseLayer descriptor for WorkspacePage / MapViewSelector.
 * Stores the raw access_token separately in the in-memory credential vault.
 */
export function createWmsCustomBaseLayer(config, customName = "") {
  const id = `wms_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
  if (config.access_token) {
    setWmsCredential(id, config.access_token)
  }
  const layerName = String(customName || config.layers || "Mappls WMS Layer").trim()
  return {
    id,
    name: layerName,
    description: `WMS 1.1.1 (${config.layers}) • EPSG:3857`,
    source_type: "wms",
    source_crs: config.srs || "EPSG:3857",
    crs: config.srs || "EPSG:3857",
    extent: config.extent || null,
    status: "ready",
    is_default: false,
    wms_config: {
      endpoint: config.endpoint,
      service: "WMS",
      request: "GetMap",
      version: "1.1.1",
      layers: config.layers,
      styles: config.styles || "",
      format: config.format || "image/png",
      transparent: config.transparent !== false,
      srs: "EPSG:3857",
      has_auth: Boolean(config.access_token || config.has_auth),
    },
    rendering_source: {
      mode: "wms",
      wms_layer_id: id,
      tile_size: 256,
    },
  }
}

/**
 * Probes a single 256x256 WMS GetMap tile to verify authentication, CORS, and image content
 * before adding it to the workspace. Never logs credentials.
 */
export async function validateMapplsWMSService(config, fetchImpl = typeof fetch === "function" ? fetch : null) {
  if (!fetchImpl) {
    return { ok: true }
  }

  const probeBbox =
    Array.isArray(config.bbox) && config.bbox.length === 4
      ? config.bbox.join(",")
      : "8430832.236541301,2645696.1258116364,8445718.34779984,2659129.933532754"

  const template = buildMapplsWMSTileUrl(config)
  const probeUrl = template.replace("{bbox-epsg-3857}", probeBbox)

  let response
  try {
    response = await fetchImpl(probeUrl, { method: "GET", mode: "cors" })
  } catch {
    throw new Error(
      "Unable to reach the WMS server. Check network connectivity or CORS restrictions on the WMS endpoint."
    )
  }

  if (response.status === 401 || response.status === 403) {
    throw new Error(
      `WMS authentication failed (HTTP ${response.status}). Your access token may be invalid or expired.`
    )
  }
  if (response.status === 404) {
    throw new Error("WMS endpoint or layer not found (HTTP 404).")
  }
  if (!response.ok) {
    throw new Error(`WMS service returned HTTP ${response.status}.`)
  }

  const contentType = String(response.headers?.get?.("content-type") || "").toLowerCase()
  if (contentType && !contentType.startsWith("image/")) {
    let snippet = ""
    try {
      const text = await response.text()
      const match = /<ServiceException[^>]*>([\s\S]*?)<\/ServiceException>/i.exec(text)
      if (match && match[1]) {
        snippet = match[1].trim()
      }
    } catch {}
    throw new Error(
      snippet
        ? `WMS service error: ${snippet}`
        : `Invalid WMS response content-type "${contentType}". Expected an image.`
    )
  }

  return { ok: true, contentType: contentType || config.format || "image/png" }
}

export function removeMapplsWMSBaseLayer(map) {
  if (!map) return
  ;[CUSTOM_BASE_RASTER_LAYER_ID, CUSTOM_BASE_VECTOR_FILL_ID, CUSTOM_BASE_VECTOR_LINE_ID].forEach((lid) => {
    if (map.getLayer(lid)) {
      try {
        map.removeLayer(lid)
      } catch {}
    }
  })
  if (map.getSource(CUSTOM_BASE_SOURCE_ID)) {
    try {
      map.removeSource(CUSTOM_BASE_SOURCE_ID)
    } catch {}
  }
}

/**
 * Loads or updates the Mappls WMS raster base layer on an existing MapLibre map instance,
 * strictly underneath all user GIS layers without replacing the map style.
 */
export function loadMapplsWMSBaseLayer(map, config, { opacity = 1.0, visible = true } = {}) {
  if (!map || typeof map.getStyle !== "function" || !map.getStyle()) return null

  const token = config?.access_token || getWmsCredential(config?.wms_layer_id || config?.id)
  const tileUrl = buildMapplsWMSTileUrl(config, token)
  const safeOpacity = Number.isFinite(Number(opacity)) ? Math.max(0, Math.min(1, Number(opacity))) : 1.0
  const beforeId = findFirstWorkspaceLayerId(map)
  const cacheKey = `wms:${config.endpoint}:${config.layers}:${config.styles || ""}:${config.format || "image/png"}`

  const existing = map.getSource(CUSTOM_BASE_SOURCE_ID)
  if (!existing || existing._currentKey !== cacheKey) {
    removeMapplsWMSBaseLayer(map)
    const sourceOpts = {
      type: "raster",
      tiles: [tileUrl],
      tileSize: 256,
      minzoom: 0,
      maxzoom: 22,
    }
    if (Array.isArray(config.extent) && config.extent.length === 4) {
      sourceOpts.bounds = config.extent.map(Number)
    }
    map.addSource(CUSTOM_BASE_SOURCE_ID, sourceOpts)
    const added = map.getSource(CUSTOM_BASE_SOURCE_ID)
    if (added) added._currentKey = cacheKey

    map.addLayer(
      {
        id: CUSTOM_BASE_RASTER_LAYER_ID,
        type: "raster",
        source: CUSTOM_BASE_SOURCE_ID,
        paint: { "raster-opacity": safeOpacity },
      },
      beforeId
    )
  }

  if (map.getLayer(CUSTOM_BASE_RASTER_LAYER_ID)) {
    try {
      map.setPaintProperty(CUSTOM_BASE_RASTER_LAYER_ID, "raster-opacity", safeOpacity)
      map.setLayoutProperty(CUSTOM_BASE_RASTER_LAYER_ID, "visibility", visible ? "visible" : "none")
    } catch {}
  }

  return tileUrl
}
