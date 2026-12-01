/**
 * Shared helpers connecting workspace layers (vectors, raster layers, raster members)
 * with AttributeTablePanel and WorkspaceRecordsView.
 */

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
