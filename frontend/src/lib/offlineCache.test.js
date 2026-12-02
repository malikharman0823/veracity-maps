import test from "node:test"
import assert from "node:assert/strict"
import { buildOfflineResourceUrls, formatBytes } from "./offlineCache.js"

test("buildOfflineResourceUrls collects manifest, package, overlay, and raster paths without duplicates", () => {
  const urls = buildOfflineResourceUrls("map_abc123", {
    overlays: [{ resource_path: "overlays/roads.geojson" }, { resource_path: "overlays/roads.geojson" }],
    rasters: [{ resource_path: "resources/rasters/site.png" }],
  })
  assert.deepEqual(urls, [
    "/shared/map_abc123",
    "/shared/map_abc123/package.mtmap",
    "/shared/map_abc123/overlays/roads.geojson",
    "/shared/map_abc123/resources/rasters/site.png",
  ])
})

test("formatBytes formats bytes, KB, and MB cleanly", () => {
  assert.equal(formatBytes(512), "512 B")
  assert.equal(formatBytes(2048), "2.0 KB")
  assert.equal(formatBytes(2 * 1024 * 1024), "2.00 MB")
})
