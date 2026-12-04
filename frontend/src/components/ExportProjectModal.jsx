import React, { useEffect, useMemo, useRef, useState } from "react"
import {
  X,
  Globe,
  Loader2,
  AlertCircle,
  AlertTriangle,
  Download,
  FolderArchive,
  Layers,
  Share2,
  Copy,
  Check,
  Trash2,
  FolderOpen,
} from "lucide-react"
import {
  exportCustomLocalTilesZip,
  exportCustomBaseLayerZip,
  getCustomBaseLayerExportProgress,
  getArcGISBaseLayerTileUrlTemplate,
  testArcGISBaseLayerService,
  openMTMapPackage,
  publishSharedMap,
  deleteSharedMap,
} from "../api"

function lonLatToTileXYZ(lon, lat, z) {
  const latC = Math.max(-85.05112878, Math.min(85.05112878, lat))
  const n = Math.pow(2, z)
  const x = Math.max(0, Math.min(n - 1, Math.floor(((lon + 180) / 360) * n)))
  const latRad = (latC * Math.PI) / 180
  const y = Math.max(
    0,
    Math.min(n - 1, Math.floor(((1 - Math.asinh(Math.tan(latRad)) / Math.PI) / 2) * n))
  )
  return [x, y]
}

function estimateBaseLayerTiles(extent, minZ, maxZ) {
  if (!Array.isArray(extent) || extent.length !== 4) return 0
  if (!Number.isFinite(minZ) || !Number.isFinite(maxZ) || minZ < 0 || maxZ > 21 || minZ > maxZ) return 0
  let [w, s, e, n] = extent.map(Number)
  if (![w, s, e, n].every(Number.isFinite)) return 0
  if (w > e) [w, e] = [e, w]
  if (s > n) [s, n] = [n, s]
  let total = 0
  for (let z = minZ; z <= maxZ; z++) {
    const [x0, y1] = lonLatToTileXYZ(w, s, z)
    const [x1, y0] = lonLatToTileXYZ(e, n, z)
    total += (Math.abs(x1 - x0) + 1) * (Math.abs(y1 - y0) + 1)
  }
  return total
}

function formatExtentSummary(extent) {
  if (!Array.isArray(extent) || extent.length !== 4) return "Extent unavailable"
  const [w, s, e, n] = extent.map(Number)
  if (![w, s, e, n].every(Number.isFinite)) return "Extent unavailable"
  return `${s.toFixed(4)}°–${n.toFixed(4)}°N, ${w.toFixed(4)}°–${e.toFixed(4)}°E`
}

export default function ExportProjectModal({
  open,
  onClose,
  manifest,
  datasets = [],
  gisLayers = [],
  primaryDatasetId,
  workspaceId = null,
  layerOrder = ["vector", "raster", "base"],
  activeBaseLayer = null,
  viewportBounds = null,
  error = null,
}) {
  const [exportError, setExportError] = useState("")
  const [downloadingLocal, setDownloadingLocal] = useState(false)
  const [minZoom, setMinZoom] = useState("15")
  const [maxZoom, setMaxZoom] = useState("19")
  const [downloadingBaseLayer, setDownloadingBaseLayer] = useState(false)
  const [baseLayerMinZoom, setBaseLayerMinZoom] = useState("0")
  const [baseLayerMaxZoom, setBaseLayerMaxZoom] = useState("21")
  const [baseLayerWorkers, setBaseLayerWorkers] = useState("8")
  const [baseLayerUseCache, setBaseLayerUseCache] = useState(true)
  const [baseLayerSkipEmpty, setBaseLayerSkipEmpty] = useState(true)
  const [baseLayerExtentMode, setBaseLayerExtentMode] = useState("full")
  const [baseLayerFormat, setBaseLayerFormat] = useState("custom_local_tiles")
  const [baseLayerExportProgress, setBaseLayerExportProgress] = useState(null)
  const [baseLayerExportError, setBaseLayerExportError] = useState("")
  const [canResumeBaseLayer, setCanResumeBaseLayer] = useState(false)
  const [tileUrlCopied, setTileUrlCopied] = useState(false)
  const [sourceUrlCopied, setSourceUrlCopied] = useState(false)
  const [testingTileUrl, setTestingTileUrl] = useState(false)
  const [tileUrlStatus, setTileUrlStatus] = useState("idle")
  const [tileUrlMessage, setTileUrlMessage] = useState("")
  const [sharing, setSharing] = useState(false)
  const [sharedLink, setSharedLink] = useState(null)
  const [copied, setCopied] = useState(false)
  const [reopening, setReopening] = useState(false)
  const [reopenMessage, setReopenMessage] = useState("")
  const reopenInputRef = useRef(null)
  const exportAbortRef = useRef(null)
  const baseLayerAbortRef = useRef(null)

  const parsedBaseMinZ = Number.parseInt(baseLayerMinZoom, 10)
  const parsedBaseMaxZ = Number.parseInt(baseLayerMaxZoom, 10)
  const validBaseZooms =
    Number.isFinite(parsedBaseMinZ) &&
    Number.isFinite(parsedBaseMaxZ) &&
    parsedBaseMinZ >= 0 &&
    parsedBaseMaxZ >= parsedBaseMinZ &&
    parsedBaseMaxZ <= 21

  const parsedBaseWorkers = Math.max(2, Math.min(16, Number.parseInt(baseLayerWorkers, 10) || 8))
  const effectiveBaseExtent = useMemo(() => {
    if (baseLayerExtentMode === "viewport" && Array.isArray(viewportBounds) && viewportBounds.length === 4) {
      return viewportBounds
    }
    return Array.isArray(activeBaseLayer?.extent) && activeBaseLayer.extent.length === 4
      ? activeBaseLayer.extent
      : null
  }, [baseLayerExtentMode, viewportBounds, activeBaseLayer?.extent])

  const estimatedBaseTiles = useMemo(
    () => estimateBaseLayerTiles(effectiveBaseExtent, parsedBaseMinZ, parsedBaseMaxZ),
    [effectiveBaseExtent, parsedBaseMinZ, parsedBaseMaxZ]
  )

  useEffect(() => {
    if (!open) {
      baseLayerAbortRef.current?.abort()
    }
  }, [open])

  if (!open) return null

  const primaryDs = datasets.find((d) => d.id === primaryDatasetId)
  const projectName = manifest?.name || primaryDs?.name || "Veracity Project"

  const parsedMinZ = Number.parseInt(minZoom, 10)
  const parsedMaxZ = Number.parseInt(maxZoom, 10)
  const validZooms =
    Number.isFinite(parsedMinZ) &&
    Number.isFinite(parsedMaxZ) &&
    parsedMinZ >= 0 &&
    parsedMaxZ >= parsedMinZ &&
    parsedMaxZ <= 22

  const handleDownloadCustomLocalTiles = async () => {
    if (downloadingLocal) return
    setDownloadingLocal(true)
    setExportError("")
    const controller = new AbortController()
    exportAbortRef.current = controller
    try {
      const { blob, filename } = await exportCustomLocalTilesZip(
        {
          format: "custom_local_tiles",
          project_name: projectName,
          workspace_id: workspaceId || primaryDatasetId,
          dataset_id: primaryDatasetId,
          name: projectName,
          layer_order: layerOrder,
          min_zoom: Number.isFinite(parsedMinZ) ? parsedMinZ : undefined,
          max_zoom: Number.isFinite(parsedMaxZ) ? parsedMaxZ : undefined,
          options: {
            min_zoom: Number.isFinite(parsedMinZ) ? parsedMinZ : undefined,
            max_zoom: Number.isFinite(parsedMaxZ) ? parsedMaxZ : undefined,
          },
        },
        { signal: controller.signal }
      )
      const blobUrl = window.URL.createObjectURL(blob)
      const a = document.createElement("a")
      a.href = blobUrl
      a.download = filename || "Custom_Local_Tiles.zip"
      document.body.appendChild(a)
      a.click()
      a.remove()
      window.URL.revokeObjectURL(blobUrl)
    } catch (err) {
      if (err?.name === "CanceledError" || err?.code === "ERR_CANCELED") {
        setExportError("Export cancelled.")
      } else {
        setExportError(
          err?.response?.data?.error?.details ||
            err?.response?.data?.error?.message ||
            "Failed to export Custom Local Tiles ZIP."
        )
      }
    } finally {
      exportAbortRef.current = null
      setDownloadingLocal(false)
    }
  }

  const handleCancelExport = () => {
    exportAbortRef.current?.abort()
  }

  const isCustomBaseLayerSelected = Boolean(
    activeBaseLayer && !activeBaseLayer.is_default && activeBaseLayer.id !== "world_map"
  )

  const tileUrlTemplate = isCustomBaseLayerSelected
    ? getArcGISBaseLayerTileUrlTemplate(activeBaseLayer.id)
    : ""
  const sourceTileUrlTemplate = isCustomBaseLayerSelected
    ? (activeBaseLayer.tile_url || activeBaseLayer.rendering_source?.tile_url || "")
    : ""

  const handleDownloadBaseLayer = async (resume = false) => {
    if (downloadingBaseLayer) return
    if (!isCustomBaseLayerSelected) {
      setBaseLayerExportError("Select a custom base layer before exporting.")
      return
    }
    if (!validBaseZooms) {
      setBaseLayerExportError("Zoom levels must satisfy 0 <= Min Zoom <= Max Zoom <= 21.")
      return
    }

    setDownloadingBaseLayer(true)
    setBaseLayerExportError("")
    setCanResumeBaseLayer(false)
    const exportId = `ble_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
    setBaseLayerExportProgress({
      export_id: exportId,
      status: "preparing",
      current_zoom: parsedBaseMinZ,
      completed_tiles: 0,
      cached_hits: 0,
      total_tiles: estimatedBaseTiles || 0,
      percent: 0,
    })

    const controller = new AbortController()
    baseLayerAbortRef.current = controller
    const pollTimer = window.setInterval(() => {
      getCustomBaseLayerExportProgress(exportId)
        .then((res) => {
          if (res?.progress) {
            setBaseLayerExportProgress(res.progress)
          }
        })
        .catch(() => {})
    }, 600)

    const defaultFilename =
      baseLayerFormat === "xtramapcache"
        ? `${activeBaseLayer.id}_xtramapcache.zip`
        : "Custom_Base_Layer.zip"

    try {
      const { blob, filename } = await exportCustomBaseLayerZip(
        {
          export_id: exportId,
          base_layer_id: activeBaseLayer.id,
          min_zoom: parsedBaseMinZ,
          max_zoom: parsedBaseMaxZ,
          workers: parsedBaseWorkers,
          use_cache: baseLayerUseCache,
          skip_empty_tiles: baseLayerSkipEmpty,
          bounds: effectiveBaseExtent || undefined,
          format: baseLayerFormat,
          resume: Boolean(resume),
        },
        { signal: controller.signal }
      )
      const blobUrl = window.URL.createObjectURL(blob)
      const a = document.createElement("a")
      a.href = blobUrl
      a.download = filename || defaultFilename
      document.body.appendChild(a)
      a.click()
      a.remove()
      window.URL.revokeObjectURL(blobUrl)
      setBaseLayerExportProgress((prev) => ({
        ...(prev || {}),
        status: "completed",
        percent: 100,
      }))
    } catch (err) {
      if (err?.name === "CanceledError" || err?.code === "ERR_CANCELED") {
        setBaseLayerExportError("Base layer export cancelled. Click Resume to continue from cached tiles.")
        setCanResumeBaseLayer(true)
        setBaseLayerExportProgress(null)
      } else {
        let errMsg = "Failed to export Custom Base Layer ZIP."
        const respData = err?.response?.data
        if (respData instanceof Blob) {
          try {
            const text = await respData.text()
            const parsed = JSON.parse(text)
            errMsg = parsed?.error?.details || parsed?.error?.message || errMsg
          } catch {}
        } else {
          errMsg = respData?.error?.details || respData?.error?.message || errMsg
        }
        setBaseLayerExportError(errMsg)
        setCanResumeBaseLayer(true)
        setBaseLayerExportProgress(null)
      }
    } finally {
      window.clearInterval(pollTimer)
      baseLayerAbortRef.current = null
      setDownloadingBaseLayer(false)
    }
  }

  const handleCancelBaseLayerExport = () => {
    baseLayerAbortRef.current?.abort()
  }

  const handleCopyTileUrl = () => {
    if (!tileUrlTemplate) return
    navigator.clipboard?.writeText(tileUrlTemplate)
    setTileUrlCopied(true)
    window.setTimeout(() => setTileUrlCopied(false), 2000)
  }

  const handleCopySourceTileUrl = () => {
    if (!sourceTileUrlTemplate) return
    navigator.clipboard?.writeText(sourceTileUrlTemplate)
    setSourceUrlCopied(true)
    window.setTimeout(() => setSourceUrlCopied(false), 2000)
  }

  const handleTestTileUrl = async () => {
    if (testingTileUrl || !isCustomBaseLayerSelected) return
    setTestingTileUrl(true)
    setTileUrlStatus("testing")
    setTileUrlMessage("")
    try {
      const ext = Array.isArray(activeBaseLayer.extent) && activeBaseLayer.extent.length === 4 ? activeBaseLayer.extent.map(Number) : [-180, -85, 180, 85]
      const cLon = (ext[0] + ext[2]) / 2
      const cLat = (ext[1] + ext[3]) / 2
      const testZ = validBaseZooms ? Math.max(parsedBaseMinZ, Math.min(parsedBaseMaxZ, 12)) : 12
      const [testX, testY] = lonLatToTileXYZ(cLon, cLat, testZ)
      const res = await testArcGISBaseLayerService(activeBaseLayer.id, { z: testZ, y: testY, x: testX })
      setTileUrlStatus("ready")
      setTileUrlMessage(
        `Ready • Metadata OK • Sample tile ${testZ}/${testY}/${testX} (${res.tileBytes.toLocaleString()} bytes, cache ${res.cacheStatus || "MISS"})`
      )
    } catch (err) {
      setTileUrlStatus("error")
      setTileUrlMessage(
        err?.response?.data?.error?.message || err?.message || "Tile URL service check failed."
      )
    } finally {
      setTestingTileUrl(false)
    }
  }

  const handleShareMap = async () => {
    if (sharing) return
    setSharing(true)
    setExportError("")
    try {
      const res = await publishSharedMap({
        workspace_id: workspaceId || primaryDatasetId,
        dataset_id: primaryDatasetId,
        name: projectName,
        layer_order: layerOrder,
      })
      setSharedLink(res)
    } catch (err) {
      setExportError(
        err?.response?.data?.error?.message || "Failed to create shareable map link."
      )
    } finally {
      setSharing(false)
    }
  }

  const handleRevokeShare = async () => {
    if (!sharedLink?.id) return
    await deleteSharedMap(sharedLink.id).catch(() => undefined)
    setSharedLink(null)
  }

  const handleReopenPackage = async (event) => {
    const file = event.target.files?.[0]
    event.target.value = ""
    if (!file || reopening) return
    setReopening(true)
    setExportError("")
    setReopenMessage("")
    try {
      const res = await openMTMapPackage(file)
      setReopenMessage(
        `Restored "${res?.name || file.name}" (${res?.restored_rasters || 0} rasters, ${res?.restored_overlays || 0} overlays). Refreshing…`
      )
      setTimeout(() => window.location.reload(), 600)
    } catch (err) {
      setExportError(
        err?.response?.data?.error?.message || "Failed to open package."
      )
    } finally {
      setReopening(false)
    }
  }

  const hasContent =
    Boolean(primaryDatasetId) ||
    (manifest?.members?.length || 0) > 0 ||
    datasets.length > 0 ||
    gisLayers.length > 0

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 backdrop-blur-xs animate-in fade-in duration-150">
      <div
        className="relative w-full max-w-lg flex flex-col bg-white dark:bg-[#1a1a1a] text-neutral-900 dark:text-white rounded-[12px] shadow-2xl border border-neutral-200 dark:border-[#2e2e2e] overflow-hidden"
        role="dialog"
        aria-modal="true"
        aria-labelledby="export-modal-title"
      >
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-neutral-200 dark:border-[#2a2a2a] bg-neutral-50 dark:bg-[#151515]">
          <div className="flex items-center gap-2.5">
            <div className="flex items-center justify-center size-9 rounded-[8px] bg-sky-500/10 text-sky-500 border border-sky-500/20">
              <Globe className="size-4" />
            </div>
            <div>
              <h2 id="export-modal-title" className="text-sm font-bold text-neutral-900 dark:text-white">
                Export Custom Local Tiles
              </h2>
              <p className="text-[11px] text-neutral-500 dark:text-neutral-400">
                Output format: Custom Local Tiles ZIP (<span className="font-mono">Custom_Local_Tiles.zip</span>)
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 text-neutral-400 hover:text-neutral-700 dark:hover:text-neutral-200 hover:bg-neutral-100 dark:hover:bg-[#252525] rounded-[6px] transition-colors cursor-pointer"
            aria-label="Close export modal"
          >
            <X className="size-4" />
          </button>
        </div>

        {/* Body */}
        <div className="p-5 space-y-4 max-h-[75vh] overflow-y-auto">
          {(error || exportError) && (
            <div className="p-3 rounded-[8px] bg-red-500/10 border border-red-500/30 text-xs text-red-600 dark:text-red-400 flex items-center gap-2">
              <AlertCircle className="size-4 shrink-0" />
              <span>{exportError || error}</span>
            </div>
          )}

          {/* Export Custom Local Tiles ZIP */}
          <div className="p-4 rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#202020] space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <FolderArchive className="size-4 text-amber-500 shrink-0" />
                <h3 className="text-xs font-bold text-neutral-900 dark:text-white">
                  Custom Local Tiles ZIP
                </h3>
              </div>
              <span className="text-[10px] font-mono px-2 py-0.5 rounded bg-sky-500/10 text-sky-600 dark:text-sky-400 border border-sky-500/20">
                custom_local_tiles
              </span>
            </div>
            <p className="text-[11px] text-neutral-600 dark:text-neutral-400 leading-relaxed">
              Exports root-level 256×256 EPSG:3857 PNG XYZ tiles (<span className="font-mono">{"{z}/{x}/{y}.png"}</span>) with <span className="font-mono">metadata.json</span>, <span className="font-mono">tilemapresource.xml</span>, <span className="font-mono">leaflet.html</span>, and <span className="font-mono">index.html</span>.
            </p>

            <div className="grid grid-cols-2 gap-3">
              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-neutral-700 dark:text-neutral-300">
                  Min Zoom
                </span>
                <input
                  type="number"
                  min={0}
                  max={22}
                  value={minZoom}
                  onChange={(e) => setMinZoom(e.target.value)}
                  disabled={downloadingLocal}
                  className="w-full px-2.5 py-1.5 rounded-[6px] bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-xs"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-neutral-700 dark:text-neutral-300">
                  Max Zoom
                </span>
                <input
                  type="number"
                  min={0}
                  max={22}
                  value={maxZoom}
                  onChange={(e) => setMaxZoom(e.target.value)}
                  disabled={downloadingLocal}
                  className="w-full px-2.5 py-1.5 rounded-[6px] bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-xs"
                />
              </label>
            </div>

            <div className="flex gap-2">
              <button
                type="button"
                disabled={downloadingLocal || !hasContent || !validZooms}
                onClick={handleDownloadCustomLocalTiles}
                className="flex-1 flex items-center justify-center gap-2 py-2 px-3 rounded-[6px] text-xs font-bold bg-sky-500 hover:bg-sky-600 text-white disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed transition-colors"
              >
                {downloadingLocal ? (
                  <>
                    <Loader2 className="size-3.5 animate-spin" />
                    <span>Generating Custom_Local_Tiles.zip…</span>
                  </>
                ) : (
                  <>
                    <Download className="size-3.5" />
                    <span>Download Custom_Local_Tiles.zip</span>
                  </>
                )}
              </button>
              {downloadingLocal ? (
                <button
                  type="button"
                  onClick={handleCancelExport}
                  className="px-3 py-2 rounded-[6px] text-xs font-semibold border border-red-400/50 text-red-600 dark:text-red-400 hover:bg-red-500/10 cursor-pointer"
                >
                  Cancel
                </button>
              ) : (
                <>
                  <input
                    ref={reopenInputRef}
                    type="file"
                    accept=".mtmap,.zip"
                    onChange={handleReopenPackage}
                    className="hidden"
                  />
                  <button
                    type="button"
                    disabled={reopening}
                    onClick={() => reopenInputRef.current?.click()}
                    className="px-3 py-2 rounded-[6px] text-xs font-semibold border border-neutral-300 dark:border-[#333] hover:bg-neutral-200 dark:hover:bg-[#282828] flex items-center gap-1.5 cursor-pointer"
                  >
                    <FolderOpen className="size-3.5" />
                    <span>{reopening ? "Opening…" : "Open Package"}</span>
                  </button>
                </>
              )}
            </div>
            {reopenMessage && (
              <div className="text-[11px] text-emerald-600 dark:text-emerald-400">
                {reopenMessage}
              </div>
            )}
          </div>

          {/* A. Download Local Tiles (Custom Base Layer ZIP) */}
          <div className="p-4 rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#202020] space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Layers className="size-4 text-[#3ecf8e] shrink-0" />
                <h3 className="text-xs font-bold text-neutral-900 dark:text-white">
                  Download Local Tiles
                </h3>
              </div>
              <span className="text-[10px] font-mono px-2 py-0.5 rounded bg-[#3ecf8e]/10 text-[#24b47e] dark:text-[#3ecf8e] border border-[#3ecf8e]/25">
                {baseLayerFormat === "xtramapcache"
                  ? `${activeBaseLayer?.id || "layer"}_xtramapcache.zip`
                  : "Custom_Base_Layer.zip"}
              </span>
            </div>

            {isCustomBaseLayerSelected ? (
              <div className="rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-white dark:bg-[#151515] p-2.5 grid grid-cols-2 gap-x-3 gap-y-1.5 text-[11px]">
                <div>
                  <span className="text-[10px] uppercase text-neutral-400 block">Base Layer</span>
                  <span className="font-semibold text-neutral-900 dark:text-white truncate block" title={activeBaseLayer.name}>
                    {activeBaseLayer.name}
                  </span>
                </div>
                <div>
                  <span className="text-[10px] uppercase text-neutral-400 block">Provider / Source</span>
                  <span className="font-semibold uppercase text-neutral-800 dark:text-neutral-200">
                    {activeBaseLayer.provider || "custom"} &bull; {activeBaseLayer.source_type || "raster"}
                  </span>
                </div>
                <div>
                  <span className="text-[10px] uppercase text-neutral-400 block">CRS</span>
                  <span className="font-mono font-semibold text-neutral-800 dark:text-neutral-200">
                    {activeBaseLayer.source_crs || "EPSG:3857"}
                  </span>
                </div>
                <div>
                  <span className="text-[10px] uppercase text-neutral-400 block">Output</span>
                  <span className="font-mono text-neutral-800 dark:text-neutral-200">
                    {baseLayerFormat === "xtramapcache"
                      ? `${activeBaseLayer.id}_xtramapcache.zip`
                      : "Custom_Base_Layer.zip"}
                  </span>
                </div>
                <div className="col-span-2">
                  <span className="text-[10px] uppercase text-neutral-400 block">Geographic Coverage</span>
                  <span className="font-mono text-[10px] text-neutral-700 dark:text-neutral-300">
                    {formatExtentSummary(activeBaseLayer.extent)}
                  </span>
                </div>
              </div>
            ) : (
              <div className="p-2.5 rounded-[8px] border border-dashed border-neutral-300 dark:border-[#333] text-[11px] text-neutral-500 dark:text-neutral-400">
                No custom base layer is currently selected. Select a custom base layer (such as a composite or WMS layer) to export offline base-layer tiles.
              </div>
            )}

            <div className="grid grid-cols-3 gap-2.5">
              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-neutral-700 dark:text-neutral-300">
                  Min Zoom
                </span>
                <input
                  type="number"
                  min={0}
                  max={21}
                  value={baseLayerMinZoom}
                  onChange={(e) => setBaseLayerMinZoom(e.target.value)}
                  disabled={downloadingBaseLayer}
                  className="w-full px-2.5 py-1.5 rounded-[6px] bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-xs"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-neutral-700 dark:text-neutral-300">
                  Max Zoom
                </span>
                <input
                  type="number"
                  min={0}
                  max={21}
                  value={baseLayerMaxZoom}
                  onChange={(e) => setBaseLayerMaxZoom(e.target.value)}
                  disabled={downloadingBaseLayer}
                  className="w-full px-2.5 py-1.5 rounded-[6px] bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-xs"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-[11px] font-medium text-neutral-700 dark:text-neutral-300">
                  Workers (2–16)
                </span>
                <input
                  type="number"
                  min={2}
                  max={16}
                  value={baseLayerWorkers}
                  onChange={(e) => setBaseLayerWorkers(e.target.value)}
                  disabled={downloadingBaseLayer}
                  className="w-full px-2.5 py-1.5 rounded-[6px] bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-xs"
                />
              </label>
            </div>

            {isCustomBaseLayerSelected && (
              <div className="space-y-2 text-[11px]">
                <label className="flex items-center justify-between gap-2">
                  <span className="text-neutral-600 dark:text-neutral-300">Export Format</span>
                  <select
                    value={baseLayerFormat}
                    onChange={(e) => setBaseLayerFormat(e.target.value)}
                    disabled={downloadingBaseLayer}
                    className="px-2 py-1 rounded bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-[11px]"
                  >
                    <option value="custom_local_tiles">Viewscape Local Tiles (.zip)</option>
                    <option value="xtramapcache">XtraMap Cache (.xtramapcache)</option>
                  </select>
                </label>
                {Array.isArray(viewportBounds) && viewportBounds.length === 4 && (
                  <label className="flex items-center justify-between gap-2">
                    <span className="text-neutral-600 dark:text-neutral-300">Geographic Extent</span>
                    <select
                      value={baseLayerExtentMode}
                      onChange={(e) => setBaseLayerExtentMode(e.target.value)}
                      disabled={downloadingBaseLayer}
                      className="px-2 py-1 rounded bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-[11px]"
                    >
                      <option value="full">Full Base Layer Coverage</option>
                      <option value="viewport">Current Map Viewport</option>
                    </select>
                  </label>
                )}
                <div className="flex flex-wrap items-center gap-4">
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-neutral-700 dark:text-neutral-300">
                    <input
                      type="checkbox"
                      checked={baseLayerUseCache}
                      onChange={(e) => setBaseLayerUseCache(e.target.checked)}
                      disabled={downloadingBaseLayer}
                      className="accent-[#3ecf8e]"
                    />
                    <span>Use existing tile cache</span>
                  </label>
                  <label className="inline-flex items-center gap-1.5 cursor-pointer text-neutral-700 dark:text-neutral-300">
                    <input
                      type="checkbox"
                      checked={baseLayerSkipEmpty}
                      onChange={(e) => setBaseLayerSkipEmpty(e.target.checked)}
                      disabled={downloadingBaseLayer}
                      className="accent-[#3ecf8e]"
                    />
                    <span>Skip empty/transparent tiles</span>
                  </label>
                </div>
              </div>
            )}

            {isCustomBaseLayerSelected && validBaseZooms && estimatedBaseTiles > 0 && (
              <div
                className={`p-2.5 rounded-[8px] border text-[11px] flex items-start gap-2 ${
                  estimatedBaseTiles > 2000
                    ? "border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300"
                    : "border-neutral-200 dark:border-[#2e2e2e] bg-white/60 dark:bg-[#151515] text-neutral-600 dark:text-neutral-300"
                }`}
              >
                {estimatedBaseTiles > 2000 && <AlertTriangle className="size-3.5 shrink-0 mt-0.5" />}
                <div>
                  <span className="font-semibold">
                    Estimated tiles: {estimatedBaseTiles.toLocaleString()}
                  </span>{" "}
                  (~{Math.max(1, Math.round((estimatedBaseTiles * 22) / 1024)).toLocaleString()} MB est. for zoom {parsedBaseMinZ}–{parsedBaseMaxZ}).
                  {estimatedBaseTiles > 2000 && (
                    <span className="block text-[10px] mt-0.5 opacity-90">
                      Large zoom ranges (such as 0–21) take longer and may hit upstream provider rate limits; adjust Max Zoom if you only need neighborhood detail.
                    </span>
                  )}
                </div>
              </div>
            )}

            {baseLayerExportError && (
              <div className="p-2.5 rounded-[8px] bg-red-500/10 border border-red-500/30 text-[11px] text-red-600 dark:text-red-400 flex items-start gap-2">
                <AlertCircle className="size-3.5 shrink-0 mt-0.5" />
                <span>{baseLayerExportError}</span>
              </div>
            )}

            {baseLayerExportProgress && (
              <div className="p-2.5 rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-white/70 dark:bg-[#151515] space-y-1.5">
                <div className="flex items-center justify-between text-[11px] text-neutral-700 dark:text-neutral-200">
                  <span className="font-medium truncate pr-2">
                    {activeBaseLayer?.name || "Custom Base Layer"} •{" "}
                    {baseLayerExportProgress.status === "completed"
                      ? "Export complete"
                      : baseLayerExportProgress.status === "packaging"
                        ? "Finalizing Custom_Base_Layer.zip…"
                        : `Zoom ${baseLayerExportProgress.current_zoom ?? parsedBaseMinZ} • ${(baseLayerExportProgress.completed_tiles || 0).toLocaleString()} / ${(baseLayerExportProgress.total_tiles || 0).toLocaleString()} tiles`}
                  </span>
                  <span className="font-mono font-semibold shrink-0">{baseLayerExportProgress.percent || 0}%</span>
                </div>
                <div className="w-full h-1.5 rounded-full bg-neutral-200 dark:bg-[#2a2a2a] overflow-hidden">
                  <div
                    className="h-full bg-[#3ecf8e] transition-all duration-300"
                    style={{ width: `${Math.max(2, Math.min(100, baseLayerExportProgress.percent || 0))}%` }}
                  />
                </div>
                {(() => {
                  const active = baseLayerExportProgress.active_workers ?? baseLayerExportProgress.active_requests ?? 0;
                  const retrying = baseLayerExportProgress.retrying_requests || 0;
                  const bps = baseLayerExportProgress.bytes_per_second || 0;
                  const tps = baseLayerExportProgress.tiles_per_second || 0;
                  const completed = baseLayerExportProgress.completed_tiles || 0;
                  const eta = baseLayerExportProgress.estimated_remaining_sec || 0;
                  const avgLat = baseLayerExportProgress.avg_latency_ms || 0;
                  const zipBytes = baseLayerExportProgress.zip_bytes_written || 0;
                  const isWMTS =
                    baseLayerExportProgress.source_mode === "wmts" ||
                    activeBaseLayer?.id === "uscl_kumbh_mela" ||
                    activeBaseLayer?.source_type === "wmts";
                  const waiting =
                    bps === 0 &&
                    (active > 0 || retrying > 0) &&
                    baseLayerExportProgress.status !== "completed" &&
                    baseLayerExportProgress.status !== "packaging" &&
                    baseLayerExportProgress.status !== "cancelled" &&
                    baseLayerExportProgress.status !== "failed";
                  const mbPerSec = bps / (1024 * 1024);
                  const speedText = waiting
                    ? "Waiting for responses"
                    : bps > 0
                      ? `${mbPerSec >= 0.01 ? mbPerSec.toFixed(2) : (bps / 1024).toFixed(1) + " KB/s -> " + mbPerSec.toFixed(3)} MB/s (${tps}/s)`
                      : tps > 0
                        ? `${tps}/s`
                        : "—";
                  const etaText = eta > 0 && completed >= 4 ? `~${eta}s` : "—";
                  const zipSizeText =
                    zipBytes >= 1024 * 1024
                      ? `${(zipBytes / (1024 * 1024)).toFixed(2)} MB`
                      : zipBytes > 0
                        ? `${Math.round(zipBytes / 1024)} KB`
                        : "0 KB";
                  return (
                    <>
                      <div className="grid grid-cols-3 gap-1.5 text-[10px] text-neutral-500 dark:text-neutral-400 font-mono">
                        <span>Total: {(baseLayerExportProgress.total_tiles || 0).toLocaleString()}</span>
                        <span>Downloaded: {(baseLayerExportProgress.downloaded_tiles || 0).toLocaleString()}</span>
                        <span>Cached: {(baseLayerExportProgress.cached_hits || 0).toLocaleString()}</span>
                        <span>Rem: {(baseLayerExportProgress.remaining_tiles ?? Math.max(0, (baseLayerExportProgress.total_tiles || 0) - completed)).toLocaleString()}</span>
                        <span>Skipped: {(baseLayerExportProgress.skipped_tiles || 0).toLocaleString()}</span>
                        <span>Failed: {(baseLayerExportProgress.failed_tiles || 0).toLocaleString()}</span>
                        <span>Workers: {active}</span>
                        <span>Avg Lat: {avgLat > 0 ? `${avgLat} ms` : "—"}</span>
                        <span>ETA: {etaText}</span>
                      </div>
                      <div className="flex flex-wrap items-center justify-between gap-2 text-[10px] text-neutral-500 dark:text-neutral-400 font-mono">
                        <span>Speed: {speedText}</span>
                        <span>
                          ZIP: {(baseLayerExportProgress.zip_entries_written || 0).toLocaleString()} tiles ({zipSizeText})
                        </span>
                      </div>
                      <div className="text-[10px] text-neutral-500 dark:text-neutral-400 font-mono">
                        {isWMTS ? (
                          <span>
                            SGI WMTS (Direct PNG): {baseLayerExportProgress.sgi_latency_ms || 0} ms • Cap{" "}
                            {baseLayerExportProgress.sgi_concurrency || "—"}
                          </span>
                        ) : (
                          <span>
                            Composite (Mappls + WMS): Mappls {baseLayerExportProgress.mappls_latency_ms || 0} ms (cap{" "}
                            {baseLayerExportProgress.mappls_concurrency || "—"}) • WMS{" "}
                            {baseLayerExportProgress.wms_latency_ms || 0} ms (cap{" "}
                            {baseLayerExportProgress.wms_concurrency || "—"})
                          </span>
                        )}
                      </div>
                      {(baseLayerExportProgress.stalled || waiting) && baseLayerExportProgress.stall_message && (
                        <div className="text-[10px] text-amber-600 dark:text-amber-400">
                          {baseLayerExportProgress.stall_message}
                        </div>
                      )}
                    </>
                  );
                })()}
              </div>
            )}

            <div className="flex gap-2">
              <button
                type="button"
                disabled={downloadingBaseLayer || !isCustomBaseLayerSelected || !validBaseZooms}
                onClick={() => handleDownloadBaseLayer(false)}
                className="flex-1 flex items-center justify-center gap-2 py-2 px-3 rounded-[6px] text-xs font-bold bg-[#3ecf8e] hover:bg-[#34b87d] text-[#171717] disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed transition-colors"
              >
                {downloadingBaseLayer ? (
                  <>
                    <Loader2 className="size-3.5 animate-spin" />
                    <span>
                      Exporting {baseLayerFormat === "xtramapcache" ? ".xtramapcache" : "Custom_Base_Layer.zip"}…
                    </span>
                  </>
                ) : (
                  <>
                    <Download className="size-3.5" />
                    <span>{baseLayerFormat === "xtramapcache" ? "Download XtraMap Cache" : "Download ZIP"}</span>
                  </>
                )}
              </button>
              {downloadingBaseLayer ? (
                <button
                  type="button"
                  onClick={handleCancelBaseLayerExport}
                  className="px-3 py-2 rounded-[6px] text-xs font-semibold border border-red-400/50 text-red-600 dark:text-red-400 hover:bg-red-500/10 cursor-pointer"
                >
                  Cancel
                </button>
              ) : canResumeBaseLayer ? (
                <button
                  type="button"
                  disabled={!isCustomBaseLayerSelected || !validBaseZooms}
                  onClick={() => handleDownloadBaseLayer(true)}
                  className="px-3 py-2 rounded-[6px] text-xs font-semibold border border-[#3ecf8e]/60 text-[#24b47e] dark:text-[#3ecf8e] hover:bg-[#3ecf8e]/10 cursor-pointer"
                >
                  Resume
                </button>
              ) : null}
            </div>
          </div>

          {/* B. Export as Tile URL (ArcGIS REST MapServer) */}
          <div className="p-4 rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#202020] space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <Globe className="size-4 text-sky-500 shrink-0" />
                <h3 className="text-xs font-bold text-neutral-900 dark:text-white">
                  Export as Tile URL
                </h3>
              </div>
              <span
                className={`text-[10px] font-semibold px-2 py-0.5 rounded-full ${
                  tileUrlStatus === "ready"
                    ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
                    : tileUrlStatus === "error"
                      ? "bg-red-500/15 text-red-600 dark:text-red-400"
                      : tileUrlStatus === "testing"
                        ? "bg-sky-500/15 text-sky-600 dark:text-sky-400"
                        : "bg-neutral-200 dark:bg-[#2a2a2a] text-neutral-600 dark:text-neutral-300"
                }`}
              >
                {tileUrlStatus === "ready"
                  ? "Service Ready"
                  : tileUrlStatus === "error"
                    ? "Service Error"
                    : tileUrlStatus === "testing"
                      ? "Testing…"
                      : "ArcGIS REST"}
              </span>
            </div>

            {isCustomBaseLayerSelected ? (
              <>
                <div className="rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-white dark:bg-[#151515] p-2.5 grid grid-cols-2 gap-x-3 gap-y-1.5 text-[11px]">
                  <div>
                    <span className="text-[10px] uppercase text-neutral-400 block">Base Layer</span>
                    <span className="font-semibold text-neutral-900 dark:text-white truncate block">
                      {activeBaseLayer.name}
                    </span>
                  </div>
                  <div>
                    <span className="text-[10px] uppercase text-neutral-400 block">CRS / Zoom</span>
                    <span className="font-mono font-semibold text-neutral-800 dark:text-neutral-200">
                      {activeBaseLayer.source_crs || "EPSG:3857"} &bull; {baseLayerMinZoom}–{baseLayerMaxZoom}
                    </span>
                  </div>
                  <div className="col-span-2">
                    <span className="text-[10px] uppercase text-neutral-400 block">Geographic Extent</span>
                    <span className="font-mono text-[10px] text-neutral-700 dark:text-neutral-300">
                      {formatExtentSummary(activeBaseLayer.extent)}
                    </span>
                  </div>
                </div>

                {sourceTileUrlTemplate && (
                  <div className="space-y-1">
                    <span className="text-[10px] uppercase text-neutral-400 block">
                      Source WMTS / XYZ Tile URL Template
                    </span>
                    <div className="flex items-center gap-2">
                      <input
                        type="text"
                        readOnly
                        value={sourceTileUrlTemplate}
                        className="flex-1 px-2.5 py-1.5 rounded bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-[11px] font-mono text-neutral-800 dark:text-neutral-200"
                      />
                      <button
                        type="button"
                        onClick={handleCopySourceTileUrl}
                        className="px-2.5 py-1.5 rounded bg-neutral-800 hover:bg-neutral-700 text-white text-xs flex items-center gap-1 cursor-pointer shrink-0"
                      >
                        {sourceUrlCopied ? <Check className="size-3.5 text-emerald-400" /> : <Copy className="size-3.5" />}
                        <span>{sourceUrlCopied ? "Copied" : "Copy URL"}</span>
                      </button>
                    </div>
                  </div>
                )}

                <div className="space-y-1">
                  <span className="text-[10px] uppercase text-neutral-400 block">
                    ArcGIS REST Tile URL Template ({"{0}=Z, {2}=Y, {1}=X"})
                  </span>
                  <div className="flex items-center gap-2">
                    <input
                      type="text"
                      readOnly
                      value={tileUrlTemplate}
                      className="flex-1 px-2.5 py-1.5 rounded bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-[11px] font-mono text-neutral-800 dark:text-neutral-200"
                    />
                    <button
                      type="button"
                      onClick={handleCopyTileUrl}
                      className="px-2.5 py-1.5 rounded bg-neutral-800 hover:bg-neutral-700 text-white text-xs flex items-center gap-1 cursor-pointer shrink-0"
                    >
                      {tileUrlCopied ? <Check className="size-3.5 text-emerald-400" /> : <Copy className="size-3.5" />}
                      <span>{tileUrlCopied ? "Copied" : "Copy URL"}</span>
                    </button>
                    <button
                      type="button"
                      disabled={testingTileUrl}
                      onClick={handleTestTileUrl}
                      className="px-2.5 py-1.5 rounded bg-sky-500 hover:bg-sky-600 text-white text-xs font-semibold flex items-center gap-1 cursor-pointer disabled:opacity-40 shrink-0"
                    >
                      {testingTileUrl && <Loader2 className="size-3.5 animate-spin" />}
                      <span>Test URL</span>
                    </button>
                  </div>
                </div>

                {tileUrlMessage && (
                  <div
                    className={`text-[11px] px-2.5 py-1.5 rounded border ${
                      tileUrlStatus === "error"
                        ? "border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400"
                        : "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300"
                    }`}
                  >
                    {tileUrlMessage}
                  </div>
                )}
              </>
            ) : (
              <div className="p-2.5 rounded-[8px] border border-dashed border-neutral-300 dark:border-[#333] text-[11px] text-neutral-500 dark:text-neutral-400">
                Select a custom base layer to generate its ArcGIS REST MapServer Tile URL.
              </div>
            )}
          </div>

          {/* Shareable Public Read-Only Link */}
          <div className="p-4 rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#202020] space-y-3">
            <div className="flex items-center gap-2">
              <Share2 className="size-4 text-emerald-500 shrink-0" />
              <h3 className="text-xs font-bold text-neutral-900 dark:text-white">
                Share Map (Public Read-Only Link)
              </h3>
            </div>
            <p className="text-[11px] text-neutral-600 dark:text-neutral-400 leading-relaxed">
              Creates a read-only shareable map link that anyone can open online or offline without logging in.
            </p>
            {sharedLink ? (
              <div className="space-y-2">
                <div className="flex items-center gap-2">
                  <input
                    type="text"
                    readOnly
                    value={sharedLink.share_url || sharedLink.share_path || ""}
                    className="flex-1 px-2.5 py-1.5 rounded bg-white dark:bg-[#151515] border border-neutral-300 dark:border-[#333] text-[11px] font-mono"
                  />
                  <button
                    type="button"
                    onClick={() => {
                      navigator.clipboard?.writeText(sharedLink.share_url || sharedLink.share_path || "")
                      setCopied(true)
                      setTimeout(() => setCopied(false), 2000)
                    }}
                    className="px-2.5 py-1.5 rounded bg-neutral-800 text-white text-xs flex items-center gap-1 cursor-pointer"
                  >
                    {copied ? <Check className="size-3.5 text-emerald-400" /> : <Copy className="size-3.5" />}
                    <span>{copied ? "Copied" : "Copy"}</span>
                  </button>
                  <button
                    type="button"
                    onClick={handleRevokeShare}
                    title="Remove shared map"
                    className="px-2 py-1.5 rounded bg-red-600/15 hover:bg-red-600/25 text-red-500 text-xs cursor-pointer"
                  >
                    <Trash2 className="size-3.5" />
                  </button>
                </div>
              </div>
            ) : (
              <button
                type="button"
                disabled={sharing || !hasContent}
                onClick={handleShareMap}
                className="w-full flex items-center justify-center gap-2 py-2 px-3 rounded-[6px] text-xs font-bold bg-emerald-600 hover:bg-emerald-500 text-white disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed transition-colors"
              >
                {sharing ? (
                  <>
                    <Loader2 className="size-3.5 animate-spin" />
                    <span>Publishing Share Link…</span>
                  </>
                ) : (
                  <>
                    <Share2 className="size-3.5" />
                    <span>Share Map</span>
                  </>
                )}
              </button>
            )}
          </div>
        </div>

        {/* Footer */}
        <div className="flex justify-end px-5 py-3 border-t border-neutral-200 dark:border-[#2a2a2a] bg-neutral-50 dark:bg-[#151515]">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-1.5 text-xs font-semibold text-neutral-700 dark:text-neutral-300 hover:bg-neutral-200 dark:hover:bg-[#252525] rounded-[6px] transition-colors cursor-pointer"
          >
            Close
          </button>
        </div>
      </div>
    </div>
  )
}
