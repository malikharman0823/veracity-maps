/**
 * Shared helpers connecting workspace layers (vectors, raster layers, raster members)
 * with AttributeTablePanel and WorkspaceRecordsView.
 */

const VECTOR_FORMAT_TOKENS = new Set([
  "gpkg",
  "geopackage",
  "shp",
  "shapefile",
  "geojson",
  "json",
  "kml",
  "kmz",
  "osm",
  "dxf",
  "dwg",
  "svf",
  "vector",
])

const RASTER_FORMAT_TOKENS = new Set([
  "tif",
  "tiff",
  "geotiff",
  "png",
  "jpg",
  "jpeg",
  "webp",
  "bmp",
  "mbtiles",
  "raster",
])

function extractFileExtension(name) {
  const match = String(name || "")
    .trim()
    .toLowerCase()
    .match(/\.([a-z0-9]+)$/)
  return match ? match[1] : ""
}

/**
 * Classifies a workspace member or layer entry as "vector" or "raster" based on
 * where it was imported from (overlay/vector/raster origin) and its file format.
 */
export function classifyWorkspaceEntryKind(entry, gisLayers = []) {
  if (!entry) return "raster"
  const raw = entry.raw && typeof entry.raw === "object" ? entry.raw : entry
  const ds = raw.dataset && typeof raw.dataset === "object" ? raw.dataset : null
  const meta = ds?.extracted_metadata || raw.extracted_metadata || raw.metadata || {}

  const formatToken = String(raw.source_format || ds?.source_format || "").trim().toLowerCase()
  const ext = extractFileExtension(raw.name || ds?.filename || entry.name || "")

  if (VECTOR_FORMAT_TOKENS.has(formatToken) || VECTOR_FORMAT_TOKENS.has(ext)) {
    return "vector"
  }
  if (RASTER_FORMAT_TOKENS.has(formatToken) || RASTER_FORMAT_TOKENS.has(ext)) {
    return "raster"
  }

  const importOrigin = String(
    raw.import_source || raw.import_way || meta.import_source || meta.import_way || ""
  )
    .trim()
    .toLowerCase()
  if (importOrigin === "vector" || importOrigin === "overlay" || meta.overlay_workspace === true) {
    return "vector"
  }
  if (importOrigin === "raster") {
    return "raster"
  }

  const explicitType = String(raw.layer_type || entry.layer_type || "").trim().toLowerCase()
  if (explicitType === "vector" || explicitType === "raster") {
    return explicitType
  }

  const dsId = String(raw.dataset_id || entry.dataset_id || entry.id || "").trim()
  if (dsId && Array.isArray(gisLayers) && gisLayers.length > 0) {
    const matched = gisLayers.filter((l) => String(l?.dataset_id || "").trim() === dsId)
    if (matched.length > 0) {
      if (matched.some((l) => String(l.layer_type || "").toLowerCase() === "raster")) return "raster"
      if (matched.some((l) => String(l.layer_type || "").toLowerCase() === "vector" || !l.layer_type)) return "vector"
    }
  }

  return "raster"
}

function normalizeLayerNameKey(name) {
  return String(name || "")
    .trim()
    .toLowerCase()
    .replace(/\.(png|jpe?g|tiff?|webp|bmp|geojson|json|shp|gpkg)$/i, "")
}

/**
 * Normalizes a raster entry from ThreeGroupLayersPanel or a raw member/GIS layer
 * into a uniform layer object consumable by AttributeTablePanel and WorkspacePage.
 */
export function normalizeRasterAttributeLayer(entry) {
  if (!entry) return null
  const raw = entry.raw && typeof entry.raw === "object" ? entry.raw : entry
  const isGisRaster = entry.entryKind === "gis_raster"
  const isMember = entry.entryKind === "member"
  const layerId = isGisRaster
    ? entry.id
    : raw.layer_id || (isMember ? entry.id : entry.layer_id || entry.id)
  const datasetId = isMember
    ? entry.id
    : raw.dataset_id || entry.dataset_id || (!isGisRaster ? entry.id : undefined)
  const layerName =
    entry.name || raw.layer_name || raw.name || raw.dataset?.filename || layerId || datasetId || "Raster Layer"

  return {
    ...raw,
    layer_id: layerId,
    dataset_id: datasetId,
    layer_name: layerName,
    layer_type: "raster",
    bounds: entry.bounds || raw.bounds || raw.dataset?.extracted_metadata?.bounds || null,
    is_visible: entry.visible !== undefined ? entry.visible : raw.is_visible !== false,
  }
}

/**
 * Determines whether an AttributeTablePanel target refers to a raster layer.
 */
export function isRasterAttributeLayer(layer) {
  if (!layer) return false
  if (String(layer.layer_type || "").toLowerCase() === "raster") return true
  return Boolean(layer.dataset_id && !String(layer.layer_id || "").startsWith("lyr_") && !layer.geometry_type)
}

/**
 * Returns the canonical filter identifier used to query workspace records for a layer.
 */
export function resolveLayerRecordFilterValue(layer) {
  if (!layer) return ""
  return String(layer.layer_id || layer.dataset_id || layer.layer_name || "").trim()
}

/**
 * Builds deduplicated layer filter options combining vector/raster GIS layers and
 * workspace manifest raster members for WorkspaceRecordsView.
 */
export function buildWorkspaceLayerFilterOptions(gisLayers = [], members = []) {
  const options = []
  const seenValues = new Set()
  const seenDatasetIds = new Set()
  const seenRasterNames = new Set()

  for (const layer of gisLayers || []) {
    if (!layer) continue
    const value = resolveLayerRecordFilterValue(layer)
    if (!value || seenValues.has(value)) continue
    seenValues.add(value)
    if (layer.dataset_id) seenDatasetIds.add(String(layer.dataset_id))
    const kind = String(layer.layer_type || "").toLowerCase() === "raster" ? "raster" : "vector"
    if (kind === "raster" && layer.layer_name) {
      seenRasterNames.add(normalizeLayerNameKey(layer.layer_name))
    }
    options.push({
      value,
      label: `${layer.layer_name || value} (${kind === "raster" ? "Raster" : "Vector"})`,
      kind,
    })
  }

  for (const member of members || []) {
    if (!member) continue
    const dsId = String(member.dataset_id || "").trim()
    const name = member.name || member.dataset?.filename || dsId
    const nameKey = normalizeLayerNameKey(name)
    if (!dsId) continue
    const memberKind = classifyWorkspaceEntryKind(member, gisLayers)
    if (memberKind === "vector") {
      // Vector datasets are represented by their GIS vector layers in gisLayers
      continue
    }
    if (seenValues.has(dsId) || seenDatasetIds.has(dsId) || (nameKey && seenRasterNames.has(nameKey))) {
      continue
    }
    seenValues.add(dsId)
    seenDatasetIds.add(dsId)
    if (nameKey) seenRasterNames.add(nameKey)
    options.push({
      value: dsId,
      label: `${name} (Raster)`,
      kind: "raster",
    })
  }

  return options
}
