import { expect, test } from "@playwright/test"
import { readFile } from "node:fs/promises"

// Real standalone backend: startup must not require an account or database.
test("opens the anonymous map workspace and import panel", async ({ page }, testInfo) => {
  const pageErrors = []
  page.on("pageerror", (error) => pageErrors.push(error.message))
  await page.goto("/")
  await expect(page.getByRole("button", { name: "Add Dataset (Vector / Raster / Base)", exact: false })).toBeVisible()
  await expect(page.getByRole("heading", { name: /Sign in|Create your account/ })).toHaveCount(0)
  await page.getByRole("button", { name: "Add Dataset (Vector / Raster / Base)", exact: false }).click()
  await expect(page.getByText("Add Datasets & Configure Layers", { exact: true })).toBeVisible()
  await page.getByRole("button", { name: "Close Add Dataset Modal", exact: true }).click()
  await expect(page.getByText("Add Datasets & Configure Layers", { exact: true })).toHaveCount(0)
  await page.getByRole("button", { name: "Export Local Map", exact: true }).click()
  await expect(page.getByRole("heading", { name: "Export Map Tiles", exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "Generate Custom Web Tile URL", exact: true })).toHaveCount(0)
  await page.getByRole("button", { name: "Close export modal", exact: true }).click()
  await page.screenshot({ path: testInfo.outputPath("anonymous-workspace.png"), fullPage: true })
  expect(pageErrors, pageErrors.join("\n")).toEqual([])
})

test("retired account links return to the map workspace", async ({ page }) => {
  await page.goto("/login")
  await expect(page).toHaveURL(/\/$/)
  await expect(page.getByRole("button", { name: "Add Dataset (Vector / Raster / Base)", exact: false })).toBeVisible()
})

test("temporary name, dataset, camera, layer order and records view survive a root reload", async ({ page }) => {
  test.setTimeout(45_000)
  const accountRequests = []
  const pageErrors = []
  page.on("pageerror", (error) => pageErrors.push(error.message))
  page.on("request", (request) => {
    const pathname = new URL(request.url()).pathname
    if (/^\/api\/(auth|profile|projects|invitations|users|share)(\/|$)/.test(pathname) ||
        pathname === "/api/maps" ||
        /^\/api\/maps\/(from-configuration|[^/]+\/(lock|recent|saved|save|revisions|invitations|shares|share-links))(\/|$)/.test(pathname)) {
      accountRequests.push(`${request.method()} ${pathname}`)
    }
  })

  const workspaceResponse = (method) => page.waitForResponse((response) =>
    response.request().method() === method && new URL(response.url()).pathname === "/api/workspace"
  )
  const initialWorkspace = workspaceResponse("GET")
  await page.goto("/")
  const initial = await initialWorkspace
  expect(initial.ok()).toBeTruthy()
  const { session_id: sessionId } = (await initial.json()).data
  const headers = { "X-Session-ID": sessionId }
  const apiOrigin = new URL(initial.url()).origin
  const configuration = async () => {
    const response = await page.request.get(`${apiOrigin}/api/workspace`, { headers })
    expect(response.ok()).toBeTruthy()
    return (await response.json()).data.configuration
  }

  await page.goto("/imports")
  await expect(page.getByText("Ingestion Parameters", { exact: true })).toBeVisible()

  const upload = await page.request.post(`${apiOrigin}/upload`, {
    headers,
    multipart: {
      file: {
        name: "ordinary_grid.png",
        mimeType: "image/png",
        buffer: await readFile(new URL("../../testdata/maptiler-mvp/ordinary_grid.png", import.meta.url)),
      },
    },
  })
  expect(upload.ok(), await upload.text()).toBeTruthy()
  const { id: datasetId } = (await upload.json()).data
  expect(datasetId).toBeTruthy()

  await page.goto(`/datasets/${encodeURIComponent(datasetId)}/workspace?view=records`)
  await expect(page.getByLabel("Dockable Workspace Records Panel")).toBeVisible()
  await expect.poll(configuration).toMatchObject({
    primary_dataset_id: datasetId,
    members: [datasetId],
    active_view: "records",
  })

  let releaseRejectedSave
  const rejectedSave = new Promise((resolve) => { releaseRejectedSave = resolve })
  let interceptFirstSave
  const firstSave = new Promise((resolve) => { interceptFirstSave = resolve })
  let intercepted = false
  await page.route("**/api/workspace", async (route) => {
    const request = route.request()
    if (intercepted || request.method() !== "PATCH" || request.postDataJSON()?.configuration?.name !== "Survey workspace") {
      await route.continue()
      return
    }
    intercepted = true
    interceptFirstSave()
    await rejectedSave
    await route.abort("failed")
  })
  await page.getByRole("button", { name: "Project", exact: true }).click()
  page.once("dialog", (dialog) => dialog.accept("Survey workspace"))
  await page.getByText("Rename Workspace", { exact: true }).click()
  await expect(page.getByRole("heading", { name: "Survey workspace" })).toBeVisible()
  await firstSave
  await page.getByTitle("Swap Vector and Raster stacking order (top group renders above bottom group)").click()
  await expect(page.getByText("Raster Top", { exact: true })).toBeVisible()
  releaseRejectedSave()
  await expect.poll(configuration).toMatchObject({
    name: "Survey workspace",
    layer_order: ["raster", "vector", "base"],
  })

  const zoomStatus = page.getByTitle("Map Zoom Level & Percentage")
  const startingZoom = Number((await zoomStatus.textContent()).match(/[\d.]+/)[0])
  await page.getByRole("button", { name: "Zoom In", exact: true }).click()
  await expect.poll(async () => (await configuration()).camera?.zoom).toBeCloseTo(startingZoom + 1, 1)
  await page.evaluate(() => window.__veracity_map.jumpTo({ center: [200, 20] }))
  await expect.poll(async () => (await configuration()).camera?.longitude).toBeCloseTo(-160)
  const camera = (await configuration()).camera
  const zoomText = await zoomStatus.textContent()

  await page.goto("/")
  await expect(page.getByRole("heading", { name: "Survey workspace" })).toBeVisible()
  const restoredDataset = page.waitForResponse((response) =>
    new URL(response.url()).pathname === `/datasets/${datasetId}/workspace` && response.ok()
  )
  await page.reload()
  await restoredDataset
  await expect(page.getByRole("heading", { name: "Survey workspace" })).toBeVisible()
  await expect(page.getByLabel("Dockable Workspace Records Panel")).toBeVisible()
  await expect(zoomStatus).toHaveText(zoomText)
  expect(await configuration()).toMatchObject({ primary_dataset_id: datasetId, camera })

  // Recreate the history state produced by the Georeferencer's return navigation.
  await page.evaluate((georeferencedDatasetId) => {
    history.replaceState({
      ...history.state,
      usr: {
        georeferencedDatasetId,
        georeferencedBounds: [65, 20, 65, 20],
      },
    }, "")
  }, datasetId)
  await page.reload()
  await expect.poll(async () => (await configuration()).camera?.longitude).toBeCloseTo(65)
  await expect.poll(() => page.evaluate(() => history.state.usr?.georeferencedDatasetId)).toBeUndefined()
  await page.evaluate(() => window.__veracity_map.jumpTo({ center: [100, 25], zoom: 4.5 }))
  await expect.poll(async () => (await configuration()).camera?.longitude).toBeCloseTo(100)
  await page.reload()
  await expect(zoomStatus).toContainText("4.5")
  await expect.poll(() => page.evaluate(() => window.__veracity_map?.getCenter().lng)).toBeCloseTo(100)

  await page.getByRole("button", { name: "Project", exact: true }).click()
  const cleared = workspaceResponse("DELETE")
  const newWorkspace = workspaceResponse("GET")
  page.once("dialog", (dialog) => dialog.accept())
  await page.getByText("Clear Temporary Workspace", { exact: true }).click()
  expect((await cleared).ok()).toBeTruthy()
  const { session_id: newSessionId, configuration: freshConfiguration } = (await (await newWorkspace).json()).data
  expect(newSessionId).not.toBe(sessionId)
  expect(freshConfiguration?.primary_dataset_id || "").toBe("")
  await expect(page.getByRole("heading", { name: "Workspace", exact: true })).toBeVisible()
  await expect(page.getByLabel("Dockable Workspace Records Panel")).toHaveCount(0)
  await expect(page.getByRole("heading", { name: "Survey workspace" })).toHaveCount(0)

  expect(accountRequests).toEqual([])
  expect(pageErrors).toEqual([])
})

test("an older acknowledgement cannot clear a newer edit with the same value", async ({ page }) => {
  const patches = []
  let receiveFirstPatch
  let releaseFirstPatch
  const firstPatch = new Promise((resolve) => { receiveFirstPatch = resolve })
  const holdFirstPatch = new Promise((resolve) => { releaseFirstPatch = resolve })
  await page.route("**/api/workspace", async (route) => {
    const request = route.request()
    const name = request.method() === "PATCH" && request.postDataJSON()?.configuration?.name
    if (!["Survey A", "Survey B"].includes(name)) return route.continue()
    patches.push(name)
    if (patches.length === 1) {
      receiveFirstPatch()
      await holdFirstPatch
    }
    if (patches.length === 3) return route.abort("failed")
    return route.continue()
  })

  await page.goto("/")
  const rename = async (name) => {
    await page.getByRole("button", { name: "Project", exact: true }).click()
    page.once("dialog", (dialog) => dialog.accept(name))
    await page.getByText("Rename Workspace", { exact: true }).click()
    await expect(page.getByRole("heading", { name, exact: true })).toBeVisible()
  }

  await rename("Survey A")
  await firstPatch
  await rename("Survey B")
  await rename("Survey A")
  releaseFirstPatch()
  await expect.poll(() => patches).toEqual(["Survey A", "Survey B", "Survey A"])

  const layerSaved = page.waitForResponse((response) =>
    response.request().method() === "PATCH" &&
    response.request().postDataJSON()?.configuration?.layer_order?.[0] === "raster" &&
    response.ok()
  )
  await page.getByTitle("Swap Vector and Raster stacking order (top group renders above bottom group)").click()
  expect((await (await layerSaved).json()).data.configuration).toMatchObject({
    name: "Survey A",
    layer_order: ["raster", "vector", "base"],
  })
  await page.reload()
  await expect(page.getByRole("heading", { name: "Survey A", exact: true })).toBeVisible()
})
