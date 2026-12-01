import React, { useEffect, useState } from "react"
import {
  X,
  Globe,
  Copy,
  Check,
  Trash2,
  Loader2,
  AlertCircle,
  Download,
  FolderArchive,
  ArrowUpDown,
} from "lucide-react"
import {
  publishWebTileMap,
  listPublishedMaps,
  revokePublishedMap,
  exportCustomLocalTilesZip,
  API_URL,
} from "../api"

function toAbsoluteUrl(pathOrUrl, baseOrigin = API_URL, token = "") {
  if (!pathOrUrl) return ""
  let url = /^https?:\/\//i.test(pathOrUrl)
    ? pathOrUrl
    : `${(baseOrigin || window.location.origin).replace(/\/+$/, "")}${pathOrUrl.startsWith("/") ? "" : "/"}${pathOrUrl}`
  if (token && !/[?&]token=/.test(url)) {
    url += `${url.includes("?") ? "&" : "?"}token=${encodeURIComponent(token)}`
  }
  return url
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
  layerStack = [],
  onToggleLayerOrder,
  error = null,
}) {
  const [publishedMaps, setPublishedMaps] = useState([])
  const [lanOrigin, setLanOrigin] = useState("")
  const [loadingPublished, setLoadingPublished] = useState(false)
  const [publishing, setPublishing] = useState(false)
  const [publishError, setPublishError] = useState("")
  const [downloadingLocal, setDownloadingLocal] = useState(false)
  const [copiedKey, setCopiedKey] = useState("")

  // Load active published Custom Web Tile URLs when modal opens
  useEffect(() => {
    if (!open) return
    let active = true
    setPublishError("")
    setLoadingPublished(true)
    listPublishedMaps(workspaceId || primaryDatasetId || "")
      .then((res) => {
        if (!active) return
        setPublishedMaps(res?.published_maps || [])
        if (res?.lan_origin) setLanOrigin(res.lan_origin)
      })
      .catch(() => {
        if (active) setPublishedMaps([])
      })
      .finally(() => {
        if (active) setLoadingPublished(false)
      })
    return () => {
      active = false
    }
  }, [open, workspaceId, primaryDatasetId])

  if (!open) return null

  const primaryDs = datasets.find((d) => d.id === primaryDatasetId)
  const projectName = manifest?.name || primaryDs?.name || "Veracity Project"

  const effectiveLayerStack = (() => {
    if (Array.isArray(layerStack) && layerStack.length > 0) {
      return layerStack.map(({ kind, id, name }) => ({ kind, id, name }))
    }
    const items = []
    const seen = new Set()
    const visibleGis = Array.isArray(gisLayers)
      ? gisLayers.filter((l) => l && l.is_visible !== false)
      : []
    for (const l of visibleGis) {
      const kind = l.layer_type === "raster" ? "raster" : "vector"
      const id = kind === "raster" ? (l.dataset_id || l.layer_id || l.id) : (l.layer_id || l.id || l.dataset_id)
      const key = `${kind}:${id || l.layer_name || l.name}`
      if (!seen.has(key)) {
        seen.add(key)
        items.push({ kind, id: id || "", name: l.layer_name || l.name || "" })
      }
    }
    const members = Array.isArray(manifest?.members) ? manifest.members : []
    for (const m of members) {
      if (!m || m.visible === false || !m.dataset_id) continue
      const key = `raster:${m.dataset_id}`
      if (!seen.has(key)) {
        seen.add(key)
        items.push({ kind: "raster", id: m.dataset_id, name: m.name || m.filename || "" })
      }
    }
    if (items.length === 0 && primaryDatasetId) {
      items.push({
        kind: "raster",
        id: primaryDatasetId,
        name: primaryDs?.filename || primaryDs?.name || "",
      })
    }
    return items
  })()

  const copyUrl = (key, text) => {
    if (!text) return
    if (navigator?.clipboard?.writeText) {
      navigator.clipboard.writeText(text).catch(() => undefined)
    }
    setCopiedKey(key)
    setTimeout(() => setCopiedKey(""), 2500)
  }

  const handlePublishWebTile = async () => {
    if (publishing) return
    setPublishing(true)
    setPublishError("")
    try {
      const created = await publishWebTileMap({
        workspace_id: workspaceId || primaryDatasetId,
        project_id: workspaceId || primaryDatasetId,
        dataset_id: primaryDatasetId,
        name: projectName,
        mode: "combined",
        is_public: true,
        layer_order: layerOrder,
        layer_stack: effectiveLayerStack,
      })
      const pubId = created?.map_id || created?.id
      const effectiveOrigin = created?.lan_origin || lanOrigin || API_URL
      if (created?.lan_origin) setLanOrigin(created.lan_origin)
      const compositeUrl =
        created?.composite_tile_url ||
        toAbsoluteUrl(`/tiles/${pubId}/composite/{0}/{1}/{2}.png`, effectiveOrigin)
      if (compositeUrl) {
        copyUrl(`${pubId}-composite`, compositeUrl)
      }
      setPublishedMaps((prev) => [created, ...prev.filter((p) => (p.map_id || p.id) !== pubId)])
    } catch (err) {
      setPublishError(
        err?.response?.data?.error?.details ||
          err?.response?.data?.error?.message ||
          "Failed to generate Custom Web Tile URL."
      )
    } finally {
      setPublishing(false)
    }
  }

  const handleDownloadCustomLocalTiles = async () => {
    if (downloadingLocal) return
    setDownloadingLocal(true)
    setPublishError("")
    try {
      const { blob, filename } = await exportCustomLocalTilesZip({
        workspace_id: workspaceId || primaryDatasetId,
        project_id: workspaceId || primaryDatasetId,
        dataset_id: primaryDatasetId,
        name: projectName,
        mode: "combined",
        layer_order: layerOrder,
        layer_stack: effectiveLayerStack,
      })
      const blobUrl = window.URL.createObjectURL(blob)
      const a = document.createElement("a")
      a.href = blobUrl
      a.download = filename
      document.body.appendChild(a)
      a.click()
      a.remove()
      window.URL.revokeObjectURL(blobUrl)
    } catch (err) {
      setPublishError(
        err?.response?.data?.error?.details ||
          err?.response?.data?.error?.message ||
          "Failed to generate Custom Local Tiles ZIP."
      )
    } finally {
      setDownloadingLocal(false)
    }
  }

  const handleRevoke = async (pubId) => {
    try {
      setPublishError("")
      await revokePublishedMap(pubId)
      setPublishedMaps((prev) => prev.filter((p) => (p.map_id || p.id) !== pubId))
    } catch (err) {
      setPublishError(err?.response?.data?.error?.message || "Failed to revoke URL.")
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
                Export Map Tiles
              </h2>
              <p className="text-[11px] text-neutral-500 dark:text-neutral-400">
                Custom Web Tile URL &amp; Custom Local Tiles (XYZ ZIP)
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
          {(error || publishError) && (
            <div className="p-3 rounded-[8px] bg-red-500/10 border border-red-500/30 text-xs text-red-600 dark:text-red-400 flex items-center gap-2">
              <AlertCircle className="size-4 shrink-0" />
              <span>{publishError || error}</span>
            </div>
          )}

          <div className="p-4 rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#202020] space-y-3">
            <div className="flex items-center gap-2">
              <Globe className="size-4 text-sky-500 shrink-0" />
              <h3 className="text-xs font-bold text-neutral-900 dark:text-white">
                Custom Web Tile
              </h3>
            </div>
            <p className="text-[11px] text-neutral-600 dark:text-neutral-400 leading-relaxed">
              Generate a shareable Custom Web Tile URL (<span className="font-mono">{"{0}/{1}/{2}.png"}</span>) combining all raster and vector layers in this project.
            </p>

            <div className="flex items-center justify-between gap-2 px-2.5 py-2 rounded-[6px] border border-neutral-200 dark:border-[#303030] bg-white dark:bg-[#171717]">
              <div className="text-[11px]">
                <span className="text-neutral-500 dark:text-neutral-400">Layer Stack: </span>
                <span className="font-semibold text-neutral-900 dark:text-white">
                  {layerOrder[0] === "raster" ? "Raster above Vector" : "Vector above Raster"}
                </span>
              </div>
              {onToggleLayerOrder && (
                <button
                  type="button"
                  onClick={onToggleLayerOrder}
                  className="inline-flex items-center gap-1 px-2 py-1 rounded-[5px] border border-neutral-300 dark:border-[#3a3a3a] hover:border-[#3ecf8e] text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-200 cursor-pointer transition-colors"
                >
                  <ArrowUpDown className="size-3 text-[#3ecf8e]" />
                  <span>Swap Order</span>
                </button>
              )}
            </div>

            <button
              type="button"
              disabled={publishing || !hasContent}
              onClick={handlePublishWebTile}
              className="w-full flex items-center justify-center gap-2 py-2 px-3 rounded-[6px] text-xs font-bold bg-[#3ecf8e] hover:bg-[#34b77c] text-[#141414] disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed transition-colors"
            >
              {publishing ? (
                <>
                  <Loader2 className="size-3.5 animate-spin" />
                  <span>Generating URL…</span>
                </>
              ) : (
                <>
                  <Globe className="size-3.5" />
                  <span>Generate Custom Web Tile URL</span>
                </>
              )}
            </button>

            {loadingPublished && (
              <div className="text-[11px] text-neutral-400 flex items-center gap-1.5">
                <Loader2 className="size-3 animate-spin" /> Loading published URLs…
              </div>
            )}

            {!loadingPublished && publishedMaps.length > 0 && (
              <div className="space-y-2 pt-1">
                {publishedMaps.map((pub) => {
                  const pubId = pub.map_id || pub.id
                  const accessToken = !pub.is_public ? pub.access_token || "" : ""
                  const effectiveOrigin = pub.lan_origin || lanOrigin || API_URL
                  const compositeUrl = toAbsoluteUrl(
                    pub.composite_tile_url || `/tiles/${pubId}/composite/{0}/{1}/{2}.png`,
                    effectiveOrigin,
                    accessToken
                  )

                  return (
                    <div
                      key={pubId}
                      className="flex items-center justify-between gap-2 px-2.5 py-2 rounded-[6px] bg-white dark:bg-[#161616] border border-neutral-200 dark:border-[#2c2c2c] text-[11px]"
                    >
                      <span className="font-mono text-neutral-900 dark:text-neutral-200 truncate select-all">
                        {compositeUrl}
                      </span>
                      <div className="flex items-center gap-1 shrink-0">
                        <button
                          type="button"
                          onClick={() => copyUrl(`${pubId}-composite`, compositeUrl)}
                          className="px-2 py-1 rounded bg-[#3ecf8e]/15 hover:bg-[#3ecf8e]/25 text-[#14532d] dark:text-[#3ecf8e] text-[10px] font-semibold flex items-center gap-1 cursor-pointer"
                        >
                          {copiedKey === `${pubId}-composite` ? <Check className="size-3" /> : <Copy className="size-3" />}
                          <span>{copiedKey === `${pubId}-composite` ? "Copied" : "Copy"}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => handleRevoke(pubId)}
                          className="p-1 rounded bg-red-500/10 hover:bg-red-500/20 text-red-500 cursor-pointer"
                          title="Revoke URL"
                        >
                          <Trash2 className="size-3" />
                        </button>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>

          {/* Custom Local Tiles (.zip) — Strict V-Mapplotter / VTAS XYZ Format */}
          <div className="p-4 rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#202020] space-y-3">
            <div className="flex items-center gap-2">
              <FolderArchive className="size-4 text-amber-500 shrink-0" />
              <h3 className="text-xs font-bold text-neutral-900 dark:text-white">
                Custom Local Tiles (.zip)
              </h3>
            </div>
            <p className="text-[11px] text-neutral-600 dark:text-neutral-400 leading-relaxed">
              Combines all rasters and vector polygons/lines (excluding points) in your current layer stack order into a single <span className="font-mono">{"{z}/{x}/{y}.png"}</span> XYZ tile package (<span className="font-mono">metadata.json</span>, <span className="font-mono">tilemapresource.xml</span>, <span className="font-mono">leaflet.html</span>, <span className="font-mono">index.html</span>).
            </p>
            <button
              type="button"
              disabled={downloadingLocal || !hasContent}
              onClick={handleDownloadCustomLocalTiles}
              className="w-full flex items-center justify-center gap-2 py-2 px-3 rounded-[6px] text-xs font-bold bg-sky-500 hover:bg-sky-600 text-white disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed transition-colors"
            >
              {downloadingLocal ? (
                <>
                  <Loader2 className="size-3.5 animate-spin" />
                  <span>Generating XYZ Tile ZIP…</span>
                </>
              ) : (
                <>
                  <Download className="size-3.5" />
                  <span>Download Custom Local Tiles (.zip)</span>
                </>
              )}
            </button>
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
