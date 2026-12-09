import test from "node:test"
import assert from "node:assert/strict"
import {
  DEFAULT_WORLD_TILE_URL,
  normalizeBaseLayerProvider,
  normalizeBaseLayerConfig,
  validateProviderConfig,
  buildBaseLayerApiConfig,
} from "./baseLayerProvider.js"

test("detects providers from explicit fields and ignores display name", () => {
  assert.equal(
    normalizeBaseLayerProvider({
      id: "layer_1",
      name: "MapLibre Looking Name",
      provider: "mappls",
      source_type: "mappls",
    }),
    "mappls"
  )
  assert.equal(
    normalizeBaseLayerProvider({
      id: "layer_2",
      name: "Mappls Looking Name",
      provider: "maplibre",
      source_type: "maplibre",
    }),
    "maplibre"
  )
  assert.equal(
    normalizeBaseLayerProvider({
      id: "world_map",
      name: "World Map",
      source_type: "world_map",
      is_default: true,
    }),
    "maplibre"
  )
  assert.equal(
    normalizeBaseLayerProvider({
      id: "layer_3",
      source_type: "xyz",
      tile_url: "https://tiles.example.com/{z}/{x}/{y}.png",
    }),
    "xyz"
  )
  assert.equal(
    normalizeBaseLayerProvider({
      id: "layer_4",
      source_type: "wmts",
      tile_url: "https://wmts.example.com/{z}/{x}/{y}.png",
    }),
    "wmts"
  )
  assert.equal(
    normalizeBaseLayerProvider({
      id: "layer_5",
      dataset_id: "ds_123",
      source_type: "raster",
      rendering_source: { mode: "tiles", tile_url_template: "/datasets/ds_123/tiles/{z}/{x}/{y}.png" },
    }),
    "local"
  )
})

test("Mappls layer selects mappls renderer and matching API config without MapLibre fallback", () => {
  const mapplsLayer = {
    id: "custom_mappls",
    name: "India Vector",
    provider: "mappls",
    source_type: "composite",
    source_crs: "EPSG:3857",
    extent: [75.72, 23.12, 75.85, 23.23],
    rendering_source: {
      mode: "composite",
      provider: "mappls",
      wms_tile_url: "/api/base-layers/mappls_ujjain_cctv/wms-tile?bbox={bbox-epsg-3857}",
      default_center: { lat: 23.1765, lng: 75.7885 },
      default_zoom: 12,
    },
  }

  const cfg = normalizeBaseLayerConfig(mapplsLayer, { apiUrl: "http://localhost:8000" })
  const apiCfg = buildBaseLayerApiConfig(mapplsLayer, { apiUrl: "http://localhost:8000" })

  assert.equal(cfg.provider, "mappls")
  assert.equal(cfg.renderer, "mappls")
  assert.equal(cfg.includeWMS, true)
  assert.equal(cfg.tileUrl, "")
  assert.equal(validateProviderConfig(cfg).valid, true)

  assert.equal(apiCfg.provider, "mappls")
  assert.equal(apiCfg.renderer, "mappls")
  assert.equal(apiCfg.sdk_config_endpoint, "http://localhost:8000/api/base-layers/mappls/sdk-config")
  assert.equal(apiCfg.include_wms, true)
  assert.deepEqual(apiCfg.center, { lat: 23.1765, lng: 75.7885 })
  assert.equal(apiCfg.zoom, 12)
})

test("MapLibre layer selects maplibre renderer and matching style/tile API config", () => {
  const maplibreLayer = {
    id: "custom_ml",
    name: "Custom Vector Style",
    provider: "maplibre",
    source_type: "maplibre",
    source_crs: "EPSG:3857",
    extent: [-180, -85.05, 180, 85.05],
    rendering_source: {
      style_url: "https://demotiles.maplibre.org/style.json",
      default_center: { lat: 20, lng: 0 },
      default_zoom: 3,
    },
  }

  const cfg = normalizeBaseLayerConfig(maplibreLayer)
  const apiCfg = buildBaseLayerApiConfig(maplibreLayer)

  assert.equal(cfg.provider, "maplibre")
  assert.equal(cfg.renderer, "maplibre")
  assert.equal(cfg.styleUrl, "https://demotiles.maplibre.org/style.json")
  assert.equal(validateProviderConfig(cfg).valid, true)
  assert.equal(apiCfg.provider, "maplibre")
  assert.equal(apiCfg.style_url, "https://demotiles.maplibre.org/style.json")
})

test("Invalid or missing XYZ/WMTS/MapLibre tile URLs fail validation and never fall back to default world map", () => {
  const brokenXYZ = {
    id: "broken_xyz",
    name: "Broken XYZ",
    source_type: "xyz",
    tile_url: "",
  }
  const cfg1 = normalizeBaseLayerConfig(brokenXYZ)
  assert.notEqual(cfg1.tileUrl, DEFAULT_WORLD_TILE_URL)
  assert.equal(validateProviderConfig(cfg1).valid, false)

  const badProtocol = {
    id: "bad_proto",
    name: "Bad Protocol",
    source_type: "wmts",
    tile_url: "ftp://example.com/{z}/{x}/{y}.png",
  }
  const cfg2 = normalizeBaseLayerConfig(badProtocol)
  assert.equal(validateProviderConfig(cfg2).valid, false)

  const unsupported = {
    id: "unknown_1",
    name: "Unknown",
    source_type: "proprietary_xyz_99",
  }
  const cfg3 = normalizeBaseLayerConfig(unsupported)
  assert.equal(cfg3.provider, "unsupported")
  assert.equal(validateProviderConfig(cfg3).valid, false)
})

test("Switching selected base layer updates both preview config and API config consistently without leaking secrets", () => {
  const registeredLink = {
    id: "bl_link_abc",
    name: "Authenticated XYZ",
    provider: "XYZ Link",
    source_type: "xyz",
    source_crs: "EPSG:3857",
    tile_url: "/api/base-layers/bl_link_abc/tiles/{z}/{x}/{y}.png?v=1",
    extent: [77.1, 28.5, 77.3, 28.7],
    rendering_source: {
      mode: "tiles",
      link_source_type: "xyz",
      tile_url: "/api/base-layers/bl_link_abc/tiles/{z}/{x}/{y}.png?v=1",
      has_credentials: true,
      credential_keys: ["API_KEY"],
    },
  }

  const cfg = normalizeBaseLayerConfig(registeredLink, { apiUrl: "http://localhost:8000" })
  const apiCfg = buildBaseLayerApiConfig(registeredLink, { apiUrl: "http://localhost:8000" })

  assert.equal(cfg.provider, "xyz")
  assert.equal(cfg.tileUrl, "http://localhost:8000/api/base-layers/bl_link_abc/tiles/{z}/{x}/{y}.png?v=1")
  assert.equal(apiCfg.provider, "xyz")
  assert.equal(apiCfg.tile_url, cfg.tileUrl)
  assert.equal(apiCfg.has_credentials, true)
  assert.deepEqual(apiCfg.credential_keys, ["API_KEY"])
})
