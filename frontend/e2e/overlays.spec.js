import { expect, test } from "@playwright/test"
import { execFileSync } from "node:child_process"
import { existsSync, mkdirSync } from "node:fs"
import { dirname } from "node:path"
import { fileURLToPath } from "node:url"

const point = (name, coordinates, rank) => ({
  type: "Feature",
  properties: { name, rank },
  geometry: { type: "Point", coordinates },
})
const collection = (features) => ({ type: "FeatureCollection", features })
const points = collection([
  point("Alpha", [77.60, 12.97], 1),
  ...Array.from({ length: 26 }, (_, i) => point(`Point ${String(i + 2).padStart(2, "0")}`, [77.61 + i * 0.001, 12.98], i + 2)),
])
const geojsonUpload = {
  name: "survey.geojson",
  mimeType: "application/geo+json",
  buffer: Buffer.from(JSON.stringify(points)),
}

function pathMatches(response, method, pathname) {
  return response.request().method() === method && new URL(response.url()).pathname === pathname
}

function geopackageFixture(testInfo) {
  const file = testInfo.outputPath("geo-point-proof.gpkg")
  mkdirSync(dirname(file), { recursive: true })
  const script = `
import geopandas as gpd
import sys
from shapely.geometry import Point
gpd.GeoDataFrame({"name": ["GPKG East", "GPKG West"], "rank": [1, 2]},
  geometry=[Point(77.61, 12.97), Point(77.59, 12.97)], crs="EPSG:4326").to_file(
    sys.argv[1], layer="survey_points", driver="GPKG")
`
  const venv = fileURLToPath(new URL(process.platform === "win32"
    ? "../../backend/.venv/Scripts/python.exe"
    : "../../backend/.venv/bin/python", import.meta.url))
  execFileSync(existsSync(venv) ? venv : "python", ["-c", script, file])
  return file
}

async function renderPoints(page, layerId, coordinates, name) {
  return page.evaluate(({ layerId, coordinates, name }) => {
    const map = window.__veracity_map
    const paintLayer = `gis-circle-${layerId}`
    if (!map?.getLayer(paintLayer) || map.isMoving()) return null
    const p = map.project(coordinates)
    return map.queryRenderedFeatures([[p.x - 4, p.y - 4], [p.x + 4, p.y + 4]], { layers: [paintLayer] })
      .find((item) => item.properties.name === name)?.properties.feature_id ?? null
  }, { layerId, coordinates, name })
}

async function pointScreenPosition(page, coordinates) {
  return page.evaluate((geo) => {
    const map = window.__veracity_map
    const p = map.project(geo)
    const canvas = map.getCanvas().getBoundingClientRect()
    return { x: p.x + canvas.left, y: p.y + canvas.top }
  }, coordinates)
}

test("edits real overlays and shares the same rendered layers with Map Workspace", async ({ page, isMobile }, testInfo) => {
  test.setTimeout(135_000)
  const pageErrors = []
  const localConsoleErrors = []
  page.on("pageerror", (error) => pageErrors.push(error.message))
  page.on("console", (message) => {
    if (message.type() !== "error") return
    const url = message.location().url
    if (url.includes("127.0.0.1") || (!url && !message.text().includes("Failed to load resource"))) {
      localConsoleErrors.push(message.text())
    }
  })
  await page.goto("/")
  await page.getByRole("link", { name: "GIS Overlays", exact: true }).click()
  await expect(page).toHaveURL(/\/overlays$/)
  await expect(page.getByRole("heading", { name: "GIS Overlays" })).toBeVisible()
  const input = page.getByLabel("Import overlay")
  await expect(input).toBeEnabled()

  await input.setInputFiles({ ...geojsonUpload, name: "survey.json" })
  await expect(page.getByRole("alert")).toContainText("Choose a GeoJSON")
  await expect(page.getByText("Import a file to start editing.")).toBeVisible()

  const importFile = async (file) => {
    const observed = page.waitForResponse((response) => pathMatches(response, "POST", "/api/overlays/import"))
    await input.setInputFiles(file)
    const response = await observed
    expect(response.status(), await response.text()).toBe(201)
    return { data: (await response.json()).data, origin: new URL(response.url()).origin }
  }
  const { data: survey, origin } = await importFile(geojsonUpload)
  const layer = survey.layers[0]
  const sid = layer.map_id
  expect(layer.layer_id).toBeTruthy()
  expect(sid).toBeTruthy()
  const headers = { "X-Session-ID": sid }
  const read = async (resource) => {
    const response = await page.request.get(`${origin}${resource}`, { headers })
    expect(response.ok(), await response.text()).toBeTruthy()
    return (await response.json()).data
  }
  const mainLayers = () => read(`/api/maps/${sid}/layers`)
  const layerFeatures = () => read(`/api/layers/${layer.layer_id}/features`)
  expect((await mainLayers()).layers.map((item) => item.layer_id)).not.toContain(layer.layer_id)
  await expect.poll(() => renderPoints(page, layer.layer_id, [77.6, 12.97], "Alpha")).toBeTruthy()

  const mapArea = page.getByRole("main", { name: "Overlay map" })
  await mapArea.scrollIntoViewIfNeeded()
  const alpha = await pointScreenPosition(page, [77.6, 12.97])
  if (isMobile) await page.touchscreen.tap(alpha.x, alpha.y)
  else await page.mouse.click(alpha.x, alpha.y)
  await expect(page.getByRole("region", { name: "Selected feature" })).toContainText("Alpha")

  const attributes = page.getByRole("button", { name: "Attributes", exact: true })
  await attributes.click()
  const table = page.getByRole("region", { name: "Overlay attribute table" })
  await expect(table).toContainText("27 records")
  await expect(table).toContainText("(integer)")
  await table.getByRole("button", { name: "rank (integer)", exact: true }).click()
  await expect(table.getByRole("row").nth(1)).toContainText("Alpha")
  await table.getByRole("button", { name: "rank (integer)", exact: true }).click()
  await expect(table.getByRole("row").nth(1)).toContainText("Point 27")
  await table.getByRole("button", { name: "Next page" }).click()
  await expect(table).toContainText("Page 2 of 2")

  const search = table.getByPlaceholder("Search records…")
  await search.fill("Alpha")
  await search.press("Enter")
  await expect(table).toContainText("1 records")
  await table.getByRole("cell", { name: "Alpha", exact: true }).dblclick()
  const editor = table.locator("td input[type=text]")
  await editor.fill("Alpha updated")
  await editor.press("Enter")
  await expect(table.getByRole("cell", { name: "Alpha updated", exact: true })).toBeVisible()
  await search.fill("")
  await search.press("Enter")
  await table.getByRole("button", { name: "Filter", exact: true }).click()
  await table.getByRole("combobox", { name: "Filter field" }).selectOption("name")
  await table.getByPlaceholder("Value…").fill("Alpha updated")
  await table.getByRole("button", { name: "Add Filter", exact: true }).click()
  await expect(table).toContainText("1 records")
  await expect(table.getByRole("cell", { name: "Alpha updated", exact: true })).toBeVisible()
  await attributes.click()

  await expect.poll(() => renderPoints(page, layer.layer_id, [77.6, 12.97], "Alpha updated")).toBeTruthy()
  const featureId = await renderPoints(page, layer.layer_id, [77.6, 12.97], "Alpha updated")
  await mapArea.scrollIntoViewIfNeeded()
  if (!isMobile) {
    await page.getByTitle("Vertex Editor (E)").click()
    const vertex = await pointScreenPosition(page, [77.6, 12.97])
    await expect.poll(() => page.evaluate(() => window.__veracity_map?.getLayer("gis-draft-edit-vertices")?.id)).toBeTruthy()
    await page.mouse.move(vertex.x, vertex.y)
    await page.mouse.down()
    await page.mouse.move(vertex.x + 35, vertex.y + 12, { steps: 6 })
    await page.mouse.up()
    await expect(page.getByText("Resized layer geometry using vertex", { exact: true })).toBeVisible()
    await page.getByRole("button", { name: "Done Editing" }).click()
  } else {
    await page.getByTitle("Move (M)").click()
    const from = await pointScreenPosition(page, [77.6, 12.97])
    await page.touchscreen.tap(from.x + 24, from.y - 12)
  }
  const geometry = async () => (await layerFeatures()).features.find((item) => item.properties.feature_id === featureId)?.geometry
  await expect.poll(geometry).not.toMatchObject({ coordinates: [77.6, 12.97] })
  const edited = await geometry()
  expect(edited?.type).toBe("Point")
  await expect.poll(() => renderPoints(page, layer.layer_id, edited.coordinates, "Alpha updated")).toBe(featureId)

  await page.getByRole("button", { name: "Style", exact: true }).click()
  const style = page.getByRole("complementary", { name: "Overlay style" })
  await style.getByText("Point Color", { exact: true }).locator("..").locator("input").fill("#2563eb")
  await style.getByRole("button", { name: /save/i }).click()
  await expect.poll(() => page.evaluate((id) => window.__veracity_map?.getPaintProperty(`gis-circle-${id}`, "circle-color"), layer.layer_id)).toBe("#2563eb")
  await page.getByRole("button", { name: "Style", exact: true }).click()

  await page.getByRole("button", { name: "Vector Analysis", exact: true }).click()
  const analysis = page.getByRole("complementary", { name: "Vector analysis" })
  await expect(analysis.getByText("Raster Analysis", { exact: true })).toHaveCount(0)
  await analysis.getByRole("button", { name: /^Centroid Generation/ }).click()
  let releaseJobRequest
  const requestGate = new Promise((resolve) => { releaseJobRequest = resolve })
  await page.route("**/api/processing/execute", async (route) => {
    await requestGate
    await route.continue()
  }, { times: 1 })
  const executionStarted = page.waitForRequest((request) =>
    request.method() === "POST" && new URL(request.url()).pathname === "/api/processing/execute"
  )
  const executed = page.waitForResponse((response) => pathMatches(response, "POST", "/api/processing/execute"))
  await analysis.getByRole("button", { name: "Run", exact: true }).click()
  await executionStarted
  await page.getByRole("button", { name: "Vector Analysis", exact: true }).click()
  await expect(analysis).toBeHidden()
  releaseJobRequest()
  const processingResponse = await executed
  expect(processingResponse.ok(), await processingResponse.text()).toBeTruthy()
  expect(processingResponse.request().postDataJSON()).toMatchObject({ output_scope: "overlays" })
  const centroid = page.getByRole("button", { name: /^Centroid Generation Output/ })
  await expect(centroid).toBeVisible({ timeout: 25_000 })
  const analysisOutput = (await read("/api/overlays")).layers.find((item) => /centroid/i.test(item.layer_name))
  expect(analysisOutput.metadata.overlay_workspace_only).toBe(true)
  expect((await mainLayers()).layers.map((item) => item.layer_id)).not.toContain(analysisOutput.layer_id)
  await page.getByRole("button", { name: "Vector Analysis", exact: true }).click()
  await expect(analysis.getByText("Status: completed", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "Vector Analysis", exact: true }).click()

  const fixture = geopackageFixture(testInfo)
  const { data: gpkg } = await importFile(fixture)
  const gpkgLayer = gpkg.layers.find((item) => item.layer_name === "survey_points") || gpkg.layers[0]
  expect(gpkgLayer.geometry_type).toMatch(/Point/i)
  const gpkgCoordinates = [77.59, 12.97]
  const gpkgPoint = () => renderPoints(page, gpkgLayer.layer_id, gpkgCoordinates, "GPKG West")
  await expect.poll(gpkgPoint, { timeout: 20_000 }).toBeTruthy()
  const gpkgFeatureId = await gpkgPoint()
  await mapArea.scrollIntoViewIfNeeded()
  const gpkgMarker = await pointScreenPosition(page, gpkgCoordinates)
  if (isMobile) await page.touchscreen.tap(gpkgMarker.x, gpkgMarker.y)
  else await page.mouse.click(gpkgMarker.x, gpkgMarker.y)
  await expect(page.getByRole("region", { name: "Selected feature" })).toContainText("GPKG West")
  await page.screenshot({ path: testInfo.outputPath("rendered-gpkg-points.png"), fullPage: true })

  const visible = page.getByRole("checkbox", { name: "Visible", exact: true })
  await visible.click()
  await expect(visible).not.toBeChecked()
  await expect.poll(() => page.evaluate((id) => Boolean(window.__veracity_map?.getSource(`gis-src-${id}`)), gpkgLayer.layer_id)).toBe(false)
  await expect(page.getByRole("region", { name: "Selected feature" })).toHaveCount(0)
  await visible.click()
  await expect(visible).toBeChecked()
  await expect.poll(gpkgPoint).toBe(gpkgFeatureId)

  await page.getByRole("button", { name: "Add to Map", exact: true }).click()
  await expect(page.getByRole("button", { name: "Remove from Map", exact: true })).toBeEnabled()
  expect((await mainLayers()).layers.map((item) => item.layer_id)).toContain(gpkgLayer.layer_id)
  await page.getByRole("link", { name: "Map Workspace", exact: true }).click()
  await expect(page).toHaveURL(/\/$/)
  await expect.poll(() => page.evaluate((id) => Boolean(window.__veracity_map?.getSource(`gis-src-${id}`)), gpkgLayer.layer_id)).toBe(true)
  await page.evaluate((center) => window.__veracity_map.jumpTo({ center, zoom: 15 }), gpkgCoordinates)
  await expect.poll(gpkgPoint).toBe(gpkgFeatureId)
  await page.getByRole("button", { name: "Layer", exact: true }).click()
  page.once("dialog", (dialog) => dialog.accept())
  const detached = page.waitForResponse((response) => pathMatches(response, "DELETE", `/api/layers/${gpkgLayer.layer_id}`))
  await page.getByText("Remove Active Layer", { exact: true }).click()
  expect((await detached).ok()).toBeTruthy()
  await expect.poll(() => page.evaluate((id) => Boolean(window.__veracity_map?.getSource(`gis-src-${id}`)), gpkgLayer.layer_id)).toBe(false)

  await page.getByRole("link", { name: "GIS Overlays", exact: true }).click()
  await page.reload()
  await expect(page.getByText(gpkgLayer.layer_name, { exact: true })).toBeVisible()
  const remaining = await read("/api/overlays")
  expect(remaining.layers).toEqual(expect.arrayContaining([
    expect.objectContaining({ layer_id: gpkgLayer.layer_id, metadata: expect.objectContaining({ overlay_workspace_only: true }) }),
    expect.objectContaining({ layer_id: layer.layer_id, style: expect.objectContaining({ style_config: expect.objectContaining({ point_color: "#2563eb" }) }) }),
  ]))
  expect(await geometry()).toEqual(edited)
  const records = await layerFeatures()
  expect(records.features.find((item) => item.properties.feature_id === featureId).properties.name).toBe("Alpha updated")

  page.once("dialog", (dialog) => dialog.accept())
  await page.getByRole("button", { name: "Remove file geo-point-proof.gpkg" }).click()
  await expect(page.getByText(gpkgLayer.layer_name, { exact: true })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Clear Workspace" })).toBeEnabled()
  page.once("dialog", (dialog) => dialog.accept())
  await page.getByRole("button", { name: "Clear Workspace" }).click()
  await expect(page.getByText("Import a file to start editing.")).toBeVisible()
  await expect(input).toBeEnabled()
  await expect.poll(() => page.evaluate(() => Object.keys(window.__veracity_map?.getStyle()?.sources || {}).filter((id) => id.startsWith("gis-src-")))).toEqual([])
  await page.getByRole("link", { name: "Map Workspace", exact: true }).click()
  await expect(page.getByRole("link", { name: "Map Workspace", exact: true })).toHaveAttribute("aria-current", "page")
  expect(pageErrors).toEqual([])
  expect(localConsoleErrors).toEqual([])
})
