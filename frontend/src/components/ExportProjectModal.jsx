import React, { useRef, useState } from "react"
import {
  X,
  Globe,
  Loader2,
  AlertCircle,
  Download,
  FolderArchive,
  Share2,
  Copy,
  Check,
  Trash2,
  FolderOpen,
} from "lucide-react"
import {
  exportCustomLocalTilesZip,
  openMTMapPackage,
  publishSharedMap,
  deleteSharedMap,
} from "../api"

export default function ExportProjectModal({
  open,
  onClose,
  manifest,
  datasets = [],
  gisLayers = [],
  primaryDatasetId,
  workspaceId = null,
  layerOrder = ["vector", "raster", "base"],
  error = null,
}) {
  const [exportError, setExportError] = useState("")
  const [downloadingLocal, setDownloadingLocal] = useState(false)
  const [minZoom, setMinZoom] = useState("15")
  const [maxZoom, setMaxZoom] = useState("19")
  const [sharing, setSharing] = useState(false)
  const [sharedLink, setSharedLink] = useState(null)
  const [copied, setCopied] = useState(false)
  const [reopening, setReopening] = useState(false)
  const [reopenMessage, setReopenMessage] = useState("")
  const reopenInputRef = useRef(null)
  const exportAbortRef = useRef(null)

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
