import { describe, it } from "node:test"
import assert from "node:assert/strict"
import {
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

  it("formats object error.details from 409 Conflict into a string for React rendering", () => {
    const formatted = formatApiErrorDetails(
      { dataset_id: "ds_proc_d25eb81b63038318", referenced_layers: 1 },
      "Failed to delete dataset."
    )
    assert.equal(typeof formatted, "string")
    assert.match(formatted, /referenced by 1 active map layer/i)
  })
})
