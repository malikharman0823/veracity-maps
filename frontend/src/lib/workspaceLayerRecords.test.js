import { describe, it } from "node:test"
import assert from "node:assert/strict"
import {
  classifyWorkspaceEntryKind,
  normalizeRasterAttributeLayer,
  isRasterAttributeLayer,
  resolveLayerRecordFilterValue,
  buildWorkspaceLayerFilterOptions,
} from "./workspaceLayerRecords.js"
import { formatApiErrorDetails } from "./apiError.js"

describe("workspaceLayerRecords helpers", () => {
  it("normalizes member and gis_raster entries consistently", () => {
    const fromMember = normalizeRasterAttributeLayer({
      entryKind: "member",
      id: "ds_abc123",
      name: "images.png",
      visible: true,
      bounds: [77.1, 28.5, 77.3, 28.7],
      raw: { dataset_id: "ds_abc123" },
    })
    assert.equal(fromMember.layer_type, "raster")
    assert.equal(fromMember.layer_id, "ds_abc123")
    assert.equal(fromMember.dataset_id, "ds_abc123")
    assert.equal(fromMember.layer_name, "images.png")
    assert.equal(isRasterAttributeLayer(fromMember), true)

    const fromGisRaster = normalizeRasterAttributeLayer({
      entryKind: "gis_raster",
      id: "lyr_proc999",
      name: "Raster Calculator (Band Math) Output",
      visible: false,
      bounds: [77.0, 28.0, 78.0, 29.0],
      raw: { layer_id: "lyr_proc999", dataset_id: "ds_proc999", layer_type: "raster" },
    })
    assert.equal(fromGisRaster.layer_type, "raster")
    assert.equal(fromGisRaster.layer_id, "lyr_proc999")
    assert.equal(fromGisRaster.dataset_id, "ds_proc999")
    assert.equal(isRasterAttributeLayer(fromGisRaster), true)
  })

  it("distinguishes vector GIS layers from raster layers", () => {
    const vectorLayer = { layer_id: "lyr_vec1", layer_name: "abc", layer_type: "vector", geometry_type: "Polygon" }
    assert.equal(isRasterAttributeLayer(vectorLayer), false)
    assert.equal(resolveLayerRecordFilterValue(vectorLayer), "lyr_vec1")
  })

  it("merges gisLayers and members without duplicating rasters", () => {
    const gisLayers = [
      { layer_id: "lyr_vec1", layer_name: "abc", layer_type: "vector" },
      { layer_id: "lyr_rst1", dataset_id: "ds_calc", layer_name: "Raster Calculator Output", layer_type: "raster" },
    ]
    const members = [
      { dataset_id: "ds_plan", name: "images.png" },
      { dataset_id: "ds_calc", name: "Raster Calculator Output" },
    ]
    const opts = buildWorkspaceLayerFilterOptions(gisLayers, members)
    assert.deepEqual(opts, [
      { value: "lyr_vec1", label: "abc (Vector)", kind: "vector" },
      { value: "lyr_rst1", label: "Raster Calculator Output (Raster)", kind: "raster" },
      { value: "ds_plan", label: "images.png (Raster)", kind: "raster" },
    ])
  })

  it("classifies vector and raster workspace members by file format and import origin", () => {
    assert.equal(classifyWorkspaceEntryKind({ dataset_id: "ds_1", name: "delhi.gpkg" }), "vector")
    assert.equal(
      classifyWorkspaceEntryKind({ dataset_id: "ds_2", name: "roads", dataset: { source_format: "geojson" } }),
      "vector"
    )
    assert.equal(
      classifyWorkspaceEntryKind({ dataset_id: "ds_3", name: "plan.pdf", import_source: "vector" }),
      "vector"
    )
    assert.equal(
      classifyWorkspaceEntryKind({ dataset_id: "ds_4", name: "campus.tif", dataset: { source_format: "tiff" } }),
      "raster"
    )
    const opts = buildWorkspaceLayerFilterOptions(
      [{ layer_id: "lyr_ulb", dataset_id: "ds_1", layer_name: "ulb_boundaries", layer_type: "vector" }],
      [
        { dataset_id: "ds_1", name: "delhi.gpkg" },
        { dataset_id: "ds_4", name: "campus.tif" },
      ]
    )
    assert.deepEqual(opts, [
      { value: "lyr_ulb", label: "ulb_boundaries (Vector)", kind: "vector" },
      { value: "ds_4", label: "campus.tif (Raster)", kind: "raster" },
    ])
  })

  it("formats object error.details from 409 Conflict into a string for React rendering", () => {
    const formatted = formatApiErrorDetails(
      { dataset_id: "ds_proc_d25eb81b63038318", referenced_layers: 1 },
      "Failed to delete dataset."
    )
    assert.equal(typeof formatted, "string")
    assert.match(formatted, /referenced by 1 active map layer/i)
  })
})
