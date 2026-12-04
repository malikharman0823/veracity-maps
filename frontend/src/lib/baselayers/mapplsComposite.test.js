import test from "node:test"
import assert from "node:assert/strict"
import {
  MAPPLS_UJJAIN_CENTER,
  MAPPLS_UJJAIN_ZOOM,
  loadMapplsSDK,
  initializeMapplsMap,
  buildUjjainWMSTileURL,
  addUjjainWMSOverlay,
  removeUjjainWMSOverlay,
  initializeMapplsComposite,
  destroyMapplsComposite,
  syncMapplsCameraFromMapLibre,
  setMapplsSdkKey,
  setMapplsWmsToken,
} from "./mapplsComposite.js"

test("buildUjjainWMSTileURL generates proxied EPSG:3857 WMS tile URL without exposing credentials", () => {
  setMapplsWmsToken("")
  const url1 = buildUjjainWMSTileURL("", { location: { origin: "http://localhost:8000" } })
  assert.equal(
    url1,
    "http://localhost:8000/api/base-layers/mappls_ujjain_cctv/wms-tile?bbox={bbox-epsg-3857}&width=256&height=256&srs=EPSG:3857"
  )
  assert.ok(!url1.includes("%7Bbbox-epsg-3857%7D"))
  assert.ok(!url1.includes("access_token"))

  const url2 = buildUjjainWMSTileURL("/custom/wms?bbox={bbox-epsg-3857}", { location: { origin: "http://localhost:5173" } })
  assert.equal(url2, "http://localhost:5173/custom/wms?bbox={bbox-epsg-3857}")
})

test("loadMapplsSDK rejects when backend config fails and deduplicates script insertion", async () => {
  setMapplsSdkKey("")
  await assert.rejects(() => loadMapplsSDK(""), /fetch failed|SDK|not configured/i)

  const appended = []
  const fakeWindow = {}
  const fakeDoc = {
    querySelector: () => (appended.length ? appended[0] : null),
    createElement: () => ({
      attrs: {},
      setAttribute(k, v) {
        this.attrs[k] = v
      },
      addEventListener() {},
      remove() {},
    }),
    head: {
      appendChild(el) {
        appended.push(el)
        fakeWindow.mappls = { Map: function MockMap() {} }
        el.onload?.()
      },
    },
  }

  const sdk1 = await loadMapplsSDK("sdk_test_key", { documentObj: fakeDoc, windowObj: fakeWindow })
  const sdk2 = await loadMapplsSDK("sdk_test_key", { documentObj: fakeDoc, windowObj: fakeWindow })
  assert.equal(sdk1, sdk2)
  assert.equal(appended.length, 1)
  assert.equal(
    appended[0].src,
    "https://apis.mappls.com/advancedmaps/api/sdk_test_key/map_sdk?v=3.0&layer=vector"
  )
})

test("initializeMapplsMap defaults to Ujjain coordinates and handles unmounted container", async () => {
  await assert.rejects(() => initializeMapplsMap(null), /not mounted/i)

  let capturedOpts = null
  const fakeWindow = {
    mappls: {
      Map: function MockMap(container, opts) {
        capturedOpts = opts
        this.container = container
        this.addListener = (ev, cb) => {
          if (ev === "load") cb()
        }
      },
    },
  }

  const map = await initializeMapplsMap({ id: "div" }, { windowObj: fakeWindow })
  assert.ok(map)
  assert.deepEqual(capturedOpts.center, MAPPLS_UJJAIN_CENTER)
  assert.equal(capturedOpts.zoom, MAPPLS_UJJAIN_ZOOM)
})

test("initializeMapplsComposite adds WMS overlay after map ready, supports independent controls, and cleans up", async () => {
  const calls = []
  const overlayObj = {
    id: "ujjain-wms-layer",
    opacity: 1,
    visible: true,
    setOpacity(v) {
      this.opacity = v
    },
    setVisibility(v) {
      this.visible = v
    },
  }
  const fakeWindow = {
    mappls: {
      Map: function MockMap() {
        calls.push("map_init")
        this.addListener = (ev, cb) => {
          if (ev === "load") cb()
        }
        this.remove = () => calls.push("map_remove")
      },
      addTiles: ({ map, tiles }) => {
        calls.push("addTiles")
        assert.ok(map)
        assert.ok(tiles[0].includes("{bbox-epsg-3857}"))
        return overlayObj
      },
      remove: ({ map, layer }) => {
        calls.push("remove_overlay")
        assert.ok(map)
        assert.equal(layer, overlayObj)
      },
    },
  }

  const comp = await initializeMapplsComposite(
    { id: "div" },
    { sdkKey: "sdk_key", wmsToken: "wms_tok", windowObj: fakeWindow }
  )
  assert.deepEqual(calls.slice(0, 2), ["map_init", "addTiles"])
  assert.equal(comp.wmsStatus, "ready")

  comp.setWmsOpacity(0.4)
  assert.equal(overlayObj.opacity, 0.4)

  comp.setWmsVisible(false)
  assert.equal(overlayObj.visible, false)

  comp.destroy()
  assert.ok(calls.includes("remove_overlay"))
  assert.ok(calls.includes("map_remove"))
})

test("addUjjainWMSOverlay preserves Mappls background on addTiles failure", async () => {
  setMapplsWmsToken("")
  const noMap = await addUjjainWMSOverlay(null, { windowObj: { mappls: { addTiles: () => ({}) } } })
  assert.equal(noMap.overlay, null)
  assert.match(noMap.error, /not initialized/i)

  const failAdd = await addUjjainWMSOverlay(
    { id: "map" },
    {
      windowObj: {
        mappls: {
          addTiles: () => {
            throw new Error("WMS 401 Unauthorized")
          },
        },
      },
    }
  )
  assert.equal(failAdd.overlay, null)
  assert.match(failAdd.error, /401/)

  // removeUjjainWMSOverlay safely no-ops on null overlay
  removeUjjainWMSOverlay(null, null)
  destroyMapplsComposite(null)
})

test("syncMapplsCameraFromMapLibre syncs center, zoom, bearing, and pitch", () => {
  let jumped = null
  const mockMappls = {
    jumpTo: (opts) => {
      jumped = opts
    },
  }
  const mockMaplibre = {
    getCenter: () => ({ lng: 75.7885, lat: 23.1765 }),
    getZoom: () => 14.5,
    getBearing: () => 15,
    getPitch: () => 30,
  }
  syncMapplsCameraFromMapLibre(mockMappls, mockMaplibre)
  assert.deepEqual(jumped, {
    center: [75.7885, 23.1765],
    zoom: 14.5,
    bearing: 15,
    pitch: 30,
  })
})
