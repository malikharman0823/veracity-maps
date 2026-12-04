import test from "node:test"
import assert from "node:assert/strict"
import {
  parseMapplsWMSUrl,
  buildMapplsWMSTileUrl,
  loadMapplsWMSBaseLayer,
  removeMapplsWMSBaseLayer,
  validateMapplsWMSService,
  createWmsCustomBaseLayer,
  getWmsCredential,
  clearWmsCredentials,
} from "./mapplsWms.js"
import { CUSTOM_BASE_SOURCE_ID, CUSTOM_BASE_RASTER_LAYER_ID } from "./baseLayerUtils.js"

const REFERENCE_URL =
  "https://mgis-apiv2.mappls.com/map/getMap?service=WMS&request=GetMap&version=1.1.1&layers=ujjain_cctv&styles=ujjain_cctv&format=image%2Fpng&transparent=true&autoZIndex=false&crossOrigin=anonymous&width=779&height=703&srs=EPSG%3A3857&bbox=8430832.236541301%2C2645696.1258116364%2C8445718.34779984%2C2659129.933532754&access_token=Bearer%20test_token_123"

test("parseMapplsWMSUrl extracts normalized WMS 1.1.1 config and ignores transient params", () => {
  const cfg = parseMapplsWMSUrl(REFERENCE_URL)
  assert.equal(cfg.endpoint, "https://mgis-apiv2.mappls.com/map/getMap")
  assert.equal(cfg.service, "WMS")
  assert.equal(cfg.request, "GetMap")
  assert.equal(cfg.version, "1.1.1")
  assert.equal(cfg.layers, "ujjain_cctv")
  assert.equal(cfg.styles, "ujjain_cctv")
  assert.equal(cfg.format, "image/png")
  assert.equal(cfg.transparent, true)
  assert.equal(cfg.srs, "EPSG:3857")
  assert.equal(cfg.crs, "EPSG:3857")
  assert.equal(cfg.access_token, "Bearer test_token_123")
  assert.equal(cfg.autoZIndex, undefined)
  assert.equal(cfg.crossOrigin, undefined)
  assert.equal(cfg.extent.length, 4)
})

test("parseMapplsWMSUrl preserves single Bearer prefix and validates required params", () => {
  const noBearerUrl =
    "https://mgis-apiv2.mappls.com/map/getMap?service=WMS&request=GetMap&version=1.1.1&layers=roads&format=image/png&srs=EPSG:3857&access_token=abc_xyz"
  const cfg = parseMapplsWMSUrl(noBearerUrl)
  assert.equal(cfg.access_token, "Bearer abc_xyz")

  assert.throws(() => parseMapplsWMSUrl("not-a-url"), /Invalid URL/)
  assert.throws(
    () => parseMapplsWMSUrl(REFERENCE_URL.replace("version=1.1.1", "version=1.3.0")),
    /Only WMS 1\.1\.1 is supported/
  )
  assert.throws(
    () => parseMapplsWMSUrl(REFERENCE_URL.replace("EPSG%3A3857", "EPSG%3A4326")),
    /Only EPSG:3857 is supported/
  )
  assert.throws(
    () => parseMapplsWMSUrl(REFERENCE_URL.replace("&access_token=Bearer%20test_token_123", "")),
    /authentication parameter/i
  )
})

test("buildMapplsWMSTileUrl uses dynamic 256x256 template with unencoded BBOX placeholder", () => {
  const cfg = parseMapplsWMSUrl(REFERENCE_URL)
  const tileUrl = buildMapplsWMSTileUrl(cfg)

  assert.ok(tileUrl.startsWith("https://mgis-apiv2.mappls.com/map/getMap?"))
  assert.ok(tileUrl.includes("SERVICE=WMS"))
  assert.ok(tileUrl.includes("REQUEST=GetMap"))
  assert.ok(tileUrl.includes("VERSION=1.1.1"))
  assert.ok(tileUrl.includes("LAYERS=ujjain_cctv"))
  assert.ok(tileUrl.includes("STYLES=ujjain_cctv"))
  assert.ok(tileUrl.includes("WIDTH=256"))
  assert.ok(tileUrl.includes("HEIGHT=256"))
  assert.ok(tileUrl.includes("BBOX={bbox-epsg-3857}"))
  assert.ok(!tileUrl.includes("%7Bbbox-epsg-3857%7D"))
  assert.ok(!tileUrl.includes("width=779"))
  assert.ok(!tileUrl.includes("height=703"))
})

test("createWmsCustomBaseLayer keeps raw access_token out of public layer metadata", () => {
  clearWmsCredentials()
  const cfg = parseMapplsWMSUrl(REFERENCE_URL)
  const layer = createWmsCustomBaseLayer(cfg, "Ujjain CCTV WMS")

  assert.equal(layer.source_type, "wms")
  assert.equal(layer.name, "Ujjain CCTV WMS")
  assert.equal(JSON.stringify(layer).includes("test_token_123"), false)
  assert.equal(getWmsCredential(layer.id), "Bearer test_token_123")
})

test("loadMapplsWMSBaseLayer adds source/layer below workspace layers and removes cleanly", () => {
  const sources = new Map()
  const layers = [
    { id: "workspace-basemap", type: "raster", source: "workspace-basemap-src", paint: {}, layout: {} },
    { id: "gis-layer-vector-1", type: "fill", source: "gis-src-1", paint: {}, layout: {} },
    { id: "control-points-layer", type: "circle", source: "cp-src", paint: {}, layout: {} },
    { id: "icon-points-layer", type: "symbol", source: "icon-src", paint: {}, layout: {} },
  ]
  const mockMap = {
    getStyle: () => ({ layers }),
    getSource: (id) => sources.get(id),
    addSource: (id, spec) => sources.set(id, { ...spec }),
    removeSource: (id) => sources.delete(id),
    getLayer: (id) => layers.find((l) => l.id === id),
    addLayer: (layer, beforeId) => {
      const idx = beforeId ? layers.findIndex((l) => l.id === beforeId) : -1
      const entry = { ...layer, paint: { ...(layer.paint || {}) }, layout: { ...(layer.layout || {}) } }
      if (idx >= 0) layers.splice(idx, 0, entry)
      else layers.push(entry)
    },
    removeLayer: (id) => {
      const idx = layers.findIndex((l) => l.id === id)
      if (idx >= 0) layers.splice(idx, 1)
    },
    setPaintProperty: (id, prop, val) => {
      const l = layers.find((x) => x.id === id)
      if (l) l.paint[prop] = val
    },
    setLayoutProperty: (id, prop, val) => {
      const l = layers.find((x) => x.id === id)
      if (l) l.layout[prop] = val
    },
  }

  const cfg = parseMapplsWMSUrl(REFERENCE_URL)
  loadMapplsWMSBaseLayer(mockMap, cfg, { opacity: 0.75, visible: true })

  assert.ok(sources.has(CUSTOM_BASE_SOURCE_ID))
  const src = sources.get(CUSTOM_BASE_SOURCE_ID)
  assert.equal(src.tileSize, 256)
  assert.ok(src.tiles[0].includes("BBOX={bbox-epsg-3857}"))

  const wmsIdx = layers.findIndex((l) => l.id === CUSTOM_BASE_RASTER_LAYER_ID)
  const gisIdx = layers.findIndex((l) => l.id === "gis-layer-vector-1")
  const cpIdx = layers.findIndex((l) => l.id === "control-points-layer")
  const iconIdx = layers.findIndex((l) => l.id === "icon-points-layer")
  assert.ok(wmsIdx >= 0 && wmsIdx < gisIdx && gisIdx < cpIdx && cpIdx < iconIdx)
  assert.equal(layers[wmsIdx].paint["raster-opacity"], 0.75)
  assert.equal(layers[wmsIdx].layout.visibility, "visible")

  removeMapplsWMSBaseLayer(mockMap)
  assert.equal(sources.has(CUSTOM_BASE_SOURCE_ID), false)
  assert.equal(layers.some((l) => l.id === CUSTOM_BASE_RASTER_LAYER_ID), false)
  assert.ok(layers.some((l) => l.id === "gis-layer-vector-1"))
  assert.ok(layers.some((l) => l.id === "control-points-layer"))
  assert.ok(layers.some((l) => l.id === "icon-points-layer"))
})

test("validateMapplsWMSService handles 401/403, 404, CORS errors, and ServiceException XML", async () => {
  const cfg = parseMapplsWMSUrl(REFERENCE_URL)

  await assert.rejects(
    () => validateMapplsWMSService(cfg, async () => ({ status: 401, ok: false })),
    /authentication failed \(HTTP 401\)/i
  )
  await assert.rejects(
    () => validateMapplsWMSService(cfg, async () => ({ status: 404, ok: false })),
    /HTTP 404/
  )
  await assert.rejects(
    () =>
      validateMapplsWMSService(cfg, async () => {
        throw new TypeError("Failed to fetch")
      }),
    /CORS/
  )
  await assert.rejects(
    () =>
      validateMapplsWMSService(cfg, async () => ({
        status: 200,
        ok: true,
        headers: { get: () => "application/vnd.ogc.se_xml" },
        text: async () => "<ServiceExceptionReport><ServiceException>LayerNotDefined</ServiceException></ServiceExceptionReport>",
      })),
    /LayerNotDefined/
  )

  const okRes = await validateMapplsWMSService(cfg, async () => ({
    status: 200,
    ok: true,
    headers: { get: () => "image/png" },
  }))
  assert.equal(okRes.ok, true)
})
