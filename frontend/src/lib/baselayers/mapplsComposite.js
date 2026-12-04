function resolveApiBaseUrl(windowObj = typeof window !== "undefined" ? window : null) {
  try {
    const configured = String(import.meta.env?.VITE_API_URL || "").trim()
    if (configured && configured.toLowerCase() !== "same-origin") {
      return configured.replace(/\/$/, "")
    }
  } catch {}
  if (windowObj?.location?.origin) {
    return String(windowObj.location.origin).replace(/\/$/, "")
  }
  return "http://localhost:8000"
}

async function fetchMapplsSDKConfig(windowObj = typeof window !== "undefined" ? window : null) {
  if (typeof fetch !== "function") {
    throw new Error("Mappls SDK key is not configured.")
  }
  const baseUrl = resolveApiBaseUrl(windowObj)
  const resp = await fetch(`${baseUrl}/api/base-layers/mappls/sdk-config`)
  if (!resp.ok) {
    throw new Error(`Mappls SDK config request failed (HTTP ${resp.status}).`)
  }
  const json = await resp.json()
  return json?.data?.config || json?.data || json?.config || json
}

export const MAPPLS_UJJAIN_CENTER = { lat: 23.1765, lng: 75.7885 }
export const MAPPLS_UJJAIN_ZOOM = 12
export const UJJAIN_WMS_PROXY_PATH = "/api/base-layers/mappls_ujjain_cctv/wms-tile?bbox={bbox-epsg-3857}&width=256&height=256&srs=EPSG:3857"

const MAPPLS_SDK_SCRIPT_ATTR = "data-mappls-sdk-v3"

let sdkLoadPromise = null
let loadedSdkKey = ""
let mapplsContainerSeq = 0

// In-memory runtime credential overrides (never logged or persisted to public workspace configs)
let runtimeSdkKey = ""
let runtimeWmsToken = ""

export function setMapplsSdkKey(key) {
  runtimeSdkKey = String(key || "").trim()
}

export function setMapplsWmsToken(token) {
  runtimeWmsToken = String(token || "").trim()
}

export function getMapplsSdkKey() {
  if (runtimeSdkKey) return runtimeSdkKey
  try {
    return String(import.meta.env.VITE_MAPPLS_SDK_KEY || import.meta.env.VITE_MAPPLS_API_KEY || "").trim()
  } catch {
    return ""
  }
}

export function getUjjainWMSToken() {
  if (runtimeWmsToken) return runtimeWmsToken
  try {
    return String(import.meta.env.VITE_MAPPLS_WMS_TOKEN || "").trim()
  } catch {
    return ""
  }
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

/**
 * Dynamically loads the official Mappls Web Maps JS SDK v3.0 once.
 * Prevents duplicate script tags and waits until window.mappls.Map is ready.
 */
export async function loadMapplsSDK(
  sdkKeyOrUrl = "",
  { documentObj = typeof document !== "undefined" ? document : null, windowObj = typeof window !== "undefined" ? window : null } = {}
) {
  if (windowObj?.mappls && typeof windowObj.mappls.Map === "function") {
    return windowObj.mappls
  }

  let raw = String(sdkKeyOrUrl || getMapplsSdkKey() || "").trim()
  if (!raw) {
    const cfg = await fetchMapplsSDKConfig(windowObj)
    if (!cfg?.sdk_script_url) {
      throw new Error(cfg?.mappls_error || "Mappls SDK key is not configured on backend or .env.")
    }
    raw = String(cfg.sdk_script_url).trim()
  }

  const scriptSrc = /^https?:\/\//i.test(raw)
    ? raw
    : `https://apis.mappls.com/advancedmaps/api/${encodeURIComponent(raw)}/map_sdk?v=3.0&layer=vector`

  if (sdkLoadPromise && loadedSdkKey === scriptSrc) {
    return sdkLoadPromise
  }

  if (!documentObj || !windowObj) {
    throw new Error("Mappls SDK requires a browser DOM environment.")
  }

  loadedSdkKey = scriptSrc
  sdkLoadPromise = new Promise((resolve, reject) => {
    const existing = documentObj.querySelector(`script[${MAPPLS_SDK_SCRIPT_ATTR}="true"]`)
    if (existing) {
      if (windowObj.mappls && typeof windowObj.mappls.Map === "function") {
        resolve(windowObj.mappls)
        return
      }
      existing.addEventListener("load", () => {
        if (windowObj.mappls && typeof windowObj.mappls.Map === "function") {
          resolve(windowObj.mappls)
        } else {
          sdkLoadPromise = null
          reject(new Error("Mappls SDK loaded but mappls.Map is unavailable. Check SDK key."))
        }
      })
      existing.addEventListener("error", () => {
        sdkLoadPromise = null
        reject(new Error("Failed to load Mappls SDK v3.0. Verify network access and SDK credentials."))
      })
      return
    }

    const script = documentObj.createElement("script")
    script.setAttribute(MAPPLS_SDK_SCRIPT_ATTR, "true")
    script.async = true
    script.defer = true
    script.src = scriptSrc

    script.onload = () => {
      if (windowObj.mappls && typeof windowObj.mappls.Map === "function") {
        resolve(windowObj.mappls)
      } else {
        sdkLoadPromise = null
        reject(new Error("Mappls SDK authentication failed or mappls.Map failed to initialize."))
      }
    }

    script.onerror = () => {
      sdkLoadPromise = null
      script.remove()
      reject(new Error("Failed to load Mappls Web Maps SDK v3.0. Check SDK key or network."))
    }

    documentObj.head.appendChild(script)
  })

  return sdkLoadPromise
}

/**
 * Initializes a Mappls Map instance on a mounted container, defaulting to Ujjain.
 */
export function initializeMapplsMap(
  container,
  { center = MAPPLS_UJJAIN_CENTER, zoom = MAPPLS_UJJAIN_ZOOM, windowObj = typeof window !== "undefined" ? window : null } = {}
) {
  if (!container) {
    return Promise.reject(new Error("Mappls container element is not mounted."))
  }
  const mappls = windowObj?.mappls
  if (!mappls || typeof mappls.Map !== "function") {
    return Promise.reject(new Error("Mappls SDK is not loaded yet."))
  }

  let mapTarget = container
  if (typeof container === "object" && container !== null) {
    if (!container.id) {
      mapplsContainerSeq += 1
      container.id = `mappls-container-${mapplsContainerSeq}`
    }
    const doc = windowObj?.document || (typeof document !== "undefined" ? document : null)
    if (doc && typeof doc.getElementById === "function" && doc.getElementById(container.id)) {
      mapTarget = container.id
    }
  }

  return new Promise((resolve, reject) => {
    let settled = false
    let mapInstance
    try {
      mapInstance = new mappls.Map(mapTarget, {
        center: {
          lat: Number.isFinite(Number(center?.lat)) ? Number(center.lat) : MAPPLS_UJJAIN_CENTER.lat,
          lng: Number.isFinite(Number(center?.lng)) ? Number(center.lng) : MAPPLS_UJJAIN_CENTER.lng,
        },
        zoom: Number.isFinite(Number(zoom)) ? Number(zoom) : MAPPLS_UJJAIN_ZOOM,
        geolocation: false,
      })
    } catch (err) {
      reject(new Error(err?.message || "Failed to construct Mappls.Map instance."))
      return
    }

    const done = () => {
      if (settled) return
      settled = true
      resolve(mapInstance)
    }

    if (typeof mapInstance.addListener === "function") {
      mapInstance.addListener("load", done)
      mapInstance.addListener("error", (err) => {
        if (!settled) {
          settled = true
          reject(new Error(err?.message || "Mappls map initialization failed (check credentials)."))
        }
      })
    } else if (typeof mapInstance.on === "function") {
      mapInstance.on("load", done)
    }

    // Fallback in case SDK fires load synchronously before listener registration
    setTimeout(done, 3500)
  })
}

/**
 * Builds the dynamic Ujjain CCTV WMS 1.1.1 GetMap tile URL template.
 * Uses MapLibre/Mappls {bbox-epsg-3857} dynamic BBOX substitution (256x256 transparent PNG).
 */
export function buildUjjainWMSTileURL(wmsTileUrlOverride = "", windowObj = typeof window !== "undefined" ? window : null) {
  const raw = String(wmsTileUrlOverride || "").trim()
  const baseUrl = resolveApiBaseUrl(windowObj)
  if (raw) {
    if (/^https?:\/\//i.test(raw)) {
      return raw
    }
    if (raw.startsWith("/")) {
      return `${baseUrl}${raw}`
    }
  }
  return `${baseUrl}${UJJAIN_WMS_PROXY_PATH}`
}

function resolveGLMap(map) {
  if (!map) return null
  if (typeof map.addSource === "function" && typeof map.addLayer === "function") {
    return map
  }
  if (map.map && typeof map.map.addSource === "function" && typeof map.map.addLayer === "function") {
    return map.map
  }
  return null
}

function applyMapplsOverlayOpacity(map, overlay, opacity) {
  const safeOpacity = Number.isFinite(Number(opacity)) ? Math.max(0, Math.min(1, Number(opacity))) : 1.0
  if (!overlay) return
  try {
    if (typeof overlay.setOpacity === "function") {
      overlay.setOpacity(safeOpacity)
      return
    }
    const targetMap = overlay.glMap || resolveGLMap(map)
    const layerId = overlay.id || overlay.layerId
    if (layerId && typeof targetMap?.setPaintProperty === "function" && targetMap?.getLayer?.(layerId)) {
      targetMap.setPaintProperty(layerId, "raster-opacity", safeOpacity)
    }
  } catch {}
}

function applyMapplsOverlayVisibility(map, overlay, visible) {
  if (!overlay) return
  try {
    if (typeof overlay.setVisibility === "function") {
      overlay.setVisibility(Boolean(visible))
      return
    }
    const targetMap = overlay.glMap || resolveGLMap(map)
    const layerId = overlay.id || overlay.layerId
    if (layerId && typeof targetMap?.setLayoutProperty === "function" && targetMap?.getLayer?.(layerId)) {
      targetMap.setLayoutProperty(layerId, "visibility", visible ? "visible" : "none")
    }
  } catch {}
}

const UJJAIN_WMS_GL_SOURCE_ID = "ujjain-cctv-wms-source"
const UJJAIN_WMS_GL_LAYER_ID = "ujjain-cctv-wms-layer"

/**
 * Adds the Ujjain CCTV WMS raster tile overlay on top of a ready Mappls background map
 * using mappls.addTiles when available, or falling back to Mappls/MapLibre GL raster source/layer.
 */
export async function addUjjainWMSOverlay(
  map,
  {
    wmsTileUrl = "",
    wmsToken = "",
    opacity = 1.0,
    visible = true,
    fallbackGLMap = null,
    windowObj = typeof window !== "undefined" ? window : null,
  } = {}
) {
  if (!map) {
    return { overlay: null, error: "Mappls background map is not initialized." }
  }

  const tileUrl = buildUjjainWMSTileURL(wmsTileUrl, windowObj)
  const safeOpacity = Number.isFinite(Number(opacity)) ? Math.max(0, Math.min(1, Number(opacity))) : 1.0
  const mappls = windowObj?.mappls

  if (mappls && typeof mappls.addTiles === "function") {
    try {
      const overlay = await Promise.resolve(
        mappls.addTiles({
          map,
          tiles: [tileUrl],
          tileSize: 256,
          opacity: safeOpacity,
        })
      )
      if (overlay) {
        applyMapplsOverlayOpacity(map, overlay, safeOpacity)
        applyMapplsOverlayVisibility(map, overlay, visible)
        return { overlay, error: null, tileUrl }
      }
    } catch (err) {
      return {
        overlay: null,
        error: err?.message || "Failed to add Ujjain CCTV WMS overlay to Mappls.",
      }
    }
  }

  const glMap = resolveGLMap(map) || resolveGLMap(fallbackGLMap)
  if (glMap) {
    try {
      if (glMap.getLayer?.(UJJAIN_WMS_GL_LAYER_ID)) {
        glMap.removeLayer(UJJAIN_WMS_GL_LAYER_ID)
      }
      if (glMap.getSource?.(UJJAIN_WMS_GL_SOURCE_ID)) {
        glMap.removeSource(UJJAIN_WMS_GL_SOURCE_ID)
      }
      glMap.addSource(UJJAIN_WMS_GL_SOURCE_ID, {
        type: "raster",
        tiles: [tileUrl],
        tileSize: 256,
      })
      let beforeId
      try {
        const layers = glMap.getStyle?.()?.layers || []
        const firstWorkspaceLayer = layers.find(
          (l) => l?.id && !l.id.startsWith("base") && l.id !== "osm-basemap" && l.id !== "background"
        )
        beforeId = firstWorkspaceLayer?.id
      } catch {}
      glMap.addLayer(
        {
          id: UJJAIN_WMS_GL_LAYER_ID,
          type: "raster",
          source: UJJAIN_WMS_GL_SOURCE_ID,
          paint: {
            "raster-opacity": safeOpacity,
          },
          layout: {
            visibility: visible ? "visible" : "none",
          },
        },
        beforeId
      )
      const overlay = { id: UJJAIN_WMS_GL_LAYER_ID, sourceId: UJJAIN_WMS_GL_SOURCE_ID, glMap }
      return { overlay, error: null, tileUrl }
    } catch (err) {
      return {
        overlay: null,
        error: err?.message || "Failed to add Ujjain CCTV WMS raster layer.",
      }
    }
  }

  return {
    overlay: null,
    error: "Mappls SDK raster overlay method (mappls.addTiles) is unavailable.",
  }
}

/**
 * Removes the Ujjain CCTV WMS overlay using mappls.remove or GL layer/source cleanup.
 */
export function removeUjjainWMSOverlay(
  map,
  overlay,
  { windowObj = typeof window !== "undefined" ? window : null } = {}
) {
  if (!overlay) return
  try {
    if (overlay.glMap) {
      const glMap = overlay.glMap
      const layerId = overlay.id || UJJAIN_WMS_GL_LAYER_ID
      const sourceId = overlay.sourceId || UJJAIN_WMS_GL_SOURCE_ID
      if (typeof glMap.removeLayer === "function" && glMap.getLayer?.(layerId)) {
        glMap.removeLayer(layerId)
      }
      if (typeof glMap.removeSource === "function" && glMap.getSource?.(sourceId)) {
        glMap.removeSource(sourceId)
      }
      return
    }
    if (!map) return
    const mappls = windowObj?.mappls
    if (mappls && typeof mappls.remove === "function") {
      mappls.remove({ map, layer: overlay })
      return
    }
    const layerId = overlay.id || overlay.layerId
    if (layerId && typeof map.removeLayer === "function" && map.getLayer?.(layerId)) {
      map.removeLayer(layerId)
    }
  } catch {}
}

/**
 * Synchronizes Mappls camera to match MapLibre camera (center, zoom, bearing, pitch)
 * without triggering recursive updates.
 */
export function syncMapplsCameraFromMapLibre(mapplsMap, maplibreMap) {
  if (!mapplsMap || !maplibreMap) return
  try {
    const c = maplibreMap.getCenter?.()
    const z = maplibreMap.getZoom?.()
    const b = maplibreMap.getBearing?.()
    const p = maplibreMap.getPitch?.()
    if (!c || !Number.isFinite(c.lat) || !Number.isFinite(c.lng) || !Number.isFinite(z)) return

    if (typeof mapplsMap.jumpTo === "function") {
      mapplsMap.jumpTo({
        center: [c.lng, c.lat],
        zoom: z,
        ...(Number.isFinite(b) ? { bearing: b } : {}),
        ...(Number.isFinite(p) ? { pitch: p } : {}),
      })
      return
    }
    if (typeof mapplsMap.setCenter === "function") {
      mapplsMap.setCenter({ lat: c.lat, lng: c.lng })
    }
    if (typeof mapplsMap.setZoom === "function") {
      mapplsMap.setZoom(z)
    }
    if (Number.isFinite(b) && typeof mapplsMap.setBearing === "function") {
      mapplsMap.setBearing(b)
    }
    if (Number.isFinite(p) && typeof mapplsMap.setPitch === "function") {
      mapplsMap.setPitch(p)
    }
  } catch {}
}

/**
 * Destroys the composite provider cleanly (WMS overlay + Mappls map instance).
 */
export function destroyMapplsComposite(instance, opts = {}) {
  if (!instance) return
  if (instance.wmsOverlay && instance.map) {
    removeUjjainWMSOverlay(instance.map, instance.wmsOverlay, opts)
    instance.wmsOverlay = null
  }
  if (instance.map) {
    try {
      if (typeof instance.map.remove === "function") {
        instance.map.remove()
      }
    } catch {}
    instance.map = null
  }
}

/**
 * Initializes the Mappls background map first, then adds the Ujjain CCTV WMS overlay.
 * If WMS fails, the Mappls background is preserved and partial-load status is reported.
 */
export async function initializeMapplsComposite(
  container,
  {
    sdkKey = "",
    sdkScriptUrl = "",
    wmsTileUrl = "",
    wmsToken = "",
    includeWMS = true,
    center = null,
    zoom = null,
    wmsOpacity = 1.0,
    wmsVisible = true,
    fallbackGLMap = null,
    documentObj = typeof document !== "undefined" ? document : null,
    windowObj = typeof window !== "undefined" ? window : null,
  } = {}
) {
  let backendConfig = null
  if (!sdkScriptUrl && !sdkKey) {
    backendConfig = await fetchMapplsSDKConfig(windowObj)
    if (backendConfig?.mappls_ready === false) {
      throw new Error(backendConfig.mappls_error || "Mappls SDK credentials failed OAuth initialization.")
    }
  }

  const resolvedSdkTarget = sdkScriptUrl || sdkKey || backendConfig?.sdk_script_url || ""
  const resolvedWmsTileUrl = wmsTileUrl || backendConfig?.wms_tile_url || ""
  const resolvedCenter = center || backendConfig?.default_center || MAPPLS_UJJAIN_CENTER
  const resolvedZoom = zoom ?? backendConfig?.default_zoom ?? MAPPLS_UJJAIN_ZOOM

  await loadMapplsSDK(resolvedSdkTarget, { documentObj, windowObj })
  const map = await initializeMapplsMap(container, { center: resolvedCenter, zoom: resolvedZoom, windowObj })

  const state = {
    map,
    wmsOverlay: null,
    wmsStatus: includeWMS ? "loading" : "disabled",
    wmsError: null,
    setWmsOpacity: (nextOpacity) => {
      applyMapplsOverlayOpacity(state.map, state.wmsOverlay, nextOpacity)
    },
    setWmsVisible: (nextVisible) => {
      if (!state.map) return
      if (nextVisible && !state.wmsOverlay && includeWMS) {
        return state.reloadWms({ wmsOpacity, wmsVisible: true })
      }
      applyMapplsOverlayVisibility(state.map, state.wmsOverlay, nextVisible)
    },
    reloadWms: async (override = {}) => {
      if (!state.map) return { overlay: null, error: "Mappls map not ready." }
      if (state.wmsOverlay) {
        removeUjjainWMSOverlay(state.map, state.wmsOverlay, { windowObj })
        state.wmsOverlay = null
      }
      const res = await addUjjainWMSOverlay(state.map, {
        wmsTileUrl: override.wmsTileUrl ?? resolvedWmsTileUrl,
        wmsToken: override.wmsToken ?? wmsToken,
        opacity: override.wmsOpacity ?? wmsOpacity,
        visible: override.wmsVisible ?? wmsVisible,
        fallbackGLMap: override.fallbackGLMap ?? fallbackGLMap,
        windowObj,
      })
      state.wmsOverlay = res.overlay
      state.wmsError = res.error
      state.wmsStatus = res.error ? "error" : "ready"
      return res
    },
    destroy: () => destroyMapplsComposite(state, { windowObj }),
  }

  if (includeWMS) {
    if (backendConfig && backendConfig.wms_ready === false) {
      state.wmsOverlay = null
      state.wmsStatus = "error"
      state.wmsError = backendConfig.wms_error || "Ujjain CCTV WMS layer is unavailable."
    } else {
      const res = await addUjjainWMSOverlay(map, {
        wmsTileUrl: resolvedWmsTileUrl,
        wmsToken,
        opacity: wmsOpacity,
        visible: wmsVisible,
        fallbackGLMap,
        windowObj,
      })
      state.wmsOverlay = res.overlay
      state.wmsError = res.error
      state.wmsStatus = res.error ? "error" : "ready"
    }
  }

  return state
}
