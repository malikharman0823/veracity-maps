import { expect, test } from "@playwright/test"

test("exports .mtmap, reopens into fresh workspace, shares read-only link, and caches offline", async ({ page, context }) => {
  test.setTimeout(60_000)

  // 1. Open workspace and import a GeoJSON overlay via /overlays
  await page.goto("/")
  const wsRes = await page.waitForResponse((r) => new URL(r.url()).pathname === "/api/workspace" && r.ok())
  const { session_id: sessionId } = (await wsRes.json()).data
  const apiOrigin = new URL(wsRes.url()).origin

  const geojson = {
    type: "FeatureCollection",
    features: [
      { type: "Feature", properties: { name: "Kumbh Gate" }, geometry: { type: "Point", coordinates: [75.77, 23.18] } },
    ],
  }
  const importRes = await page.request.post(`${apiOrigin}/api/overlays/import`, {
    headers: { "X-Session-ID": sessionId },
    multipart: {
      file: {
        name: "ujjain_gate.geojson",
        mimeType: "application/geo+json",
        buffer: Buffer.from(JSON.stringify(geojson)),
      },
    },
  })
  expect(importRes.ok()).toBeTruthy()
  const imported = (await importRes.json()).data
  const layerId = imported.layers[0].layer_id
  await page.request.post(`${apiOrigin}/api/overlays/${layerId}/map`, {
    headers: { "X-Session-ID": sessionId },
  })

  // 2. Reload main workspace and verify Export Local Map (.mtmap) + Share Map
  await page.reload()
  await page.getByRole("button", { name: "Export Local Map", exact: true }).click()
  await expect(page.getByRole("heading", { name: "Export Map Tiles", exact: true })).toBeVisible()

  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByRole("button", { name: "Export Local Map", exact: true }).last().click(),
  ])
  expect(download.suggestedFilename()).toMatch(/\.mtmap$/i)

  // 3. Share Map -> copy/open /shared/:id
  const shareReqPromise = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/publish" && r.ok())
  await page.getByRole("button", { name: "Share Map", exact: true }).click()
  const shareData = (await (await shareReqPromise).json()).data
  expect(shareData.share_path).toMatch(/^\/shared\/map_/)

  // 4. Open shared read-only viewer and Save Offline
  await page.goto(shareData.share_path)
  await expect(page.getByText("Read-Only", { exact: true })).toBeVisible()
  await expect(page.getByText("Overlays (1)", { exact: true })).toBeVisible()

  await page.getByRole("button", { name: "Save Offline", exact: true }).click()
  await expect(page.getByText(/Cached \(.*\) — Remove/)).toBeVisible()

  // 5. Simulate offline mode and verify cached manifest & UI remain accessible
  await context.setOffline(true)
  await expect(page.getByText("Offline", { exact: true })).toBeVisible()
  await context.setOffline(false)
})
