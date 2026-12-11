import React, { useEffect, useState } from "react"
import { Share2, Copy, Check, ExternalLink, Trash2, X, Loader2 } from "lucide-react"
import {
  listUnifiedPublications,
  publishUnifiedMap,
  revokeUnifiedPublication,
} from "../api"

const EXPIRY_OPTIONS = [
  { label: "No expiry", seconds: 0 },
  { label: "1 hour", seconds: 3600 },
  { label: "24 hours", seconds: 86400 },
  { label: "7 days", seconds: 604800 },
]

export default function PublishMapModal({
  open,
  onClose,
  sessionId,
  workspaceId,
  baseLayerName,
  rasterCount = 0,
  vectorCount = 0,
  viewport = null,
}) {
  const [mapName, setMapName] = useState("Published GIS Map")
  const [expirySeconds, setExpirySeconds] = useState(0)
  const [publishing, setPublishing] = useState(false)
  const [error, setError] = useState("")
  const [latestResult, setLatestResult] = useState(null)
  const [publications, setPublications] = useState([])
  const [copiedUrl, setCopiedUrl] = useState(false)

  useEffect(() => {
    if (!open || !sessionId) return
    setError("")
    listUnifiedPublications(sessionId)
      .then((res) => setPublications(res?.publications || []))
      .catch(() => {})
  }, [open, sessionId])

  if (!open) return null

  const handlePublish = async (e) => {
    e.preventDefault()
    if (!sessionId) {
      setError("Active session is not initialized yet.")
      return
    }
    setPublishing(true)
    setError("")
    try {
      const payload = {
        name: mapName.trim() || "Published GIS Map",
        workspace_id: workspaceId || sessionId,
        ...(expirySeconds > 0 ? { expires_in_seconds: expirySeconds } : {}),
        ...(viewport ? { viewport } : {}),
      }
      const res = await publishUnifiedMap(sessionId, payload)
      setLatestResult(res)
      const listRes = await listUnifiedPublications(sessionId)
      setPublications(listRes?.publications || [])
    } catch (err) {
      setError(err?.response?.data?.error?.message || err?.message || "Failed to publish map")
    } finally {
      setPublishing(false)
    }
  }

  const handleCopy = async (text) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedUrl(true)
      setTimeout(() => setCopiedUrl(false), 1800)
    } catch {}
  }

  const handleRevoke = async (mapId) => {
    try {
      await revokeUnifiedPublication(sessionId, mapId)
      setPublications((prev) => prev.filter((p) => p.map_id !== mapId))
      if (latestResult?.map_id === mapId) {
        setLatestResult(null)
      }
    } catch (err) {
      setError(err?.response?.data?.error?.message || err?.message || "Failed to revoke publication")
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-sm p-4">
      <div className="w-full max-w-lg rounded-xl border border-neutral-200 dark:border-[#2e2e2e] bg-white dark:bg-[#17191d] text-neutral-900 dark:text-neutral-100 shadow-2xl overflow-hidden">
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-neutral-200 dark:border-[#2a2a2a]">
          <div className="flex items-center gap-2 font-semibold text-sm">
            <Share2 className="w-4 h-4 text-[#3ecf8e]" />
            <span>Publish Unified Map API</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close publish modal"
            className="p-1 rounded hover:bg-neutral-100 dark:hover:bg-[#2a2a2a] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <form onSubmit={handlePublish} className="p-5 space-y-4 text-xs">
          <div className="rounded-lg border border-neutral-200 dark:border-[#2a2a2a] bg-neutral-50 dark:bg-[#111317] p-3 space-y-1">
            <div className="font-semibold text-neutral-700 dark:text-neutral-200">Included Snapshot Resources</div>
            <div className="text-neutral-500 dark:text-neutral-400">
              Base Layer: <span className="font-medium text-neutral-800 dark:text-neutral-200">{baseLayerName || "Default World Map"}</span> · Raster: {rasterCount} · Vector: {vectorCount}
            </div>
            <div className="text-[11px] text-neutral-500">
              Published snapshots remain accessible even after this temporary tab session closes.
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block font-medium mb-1">Map Name</label>
              <input
                type="text"
                value={mapName}
                onChange={(e) => setMapName(e.target.value)}
                className="w-full px-3 py-2 rounded-md border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#111317] text-xs"
                placeholder="Ujjain GIS Map"
              />
            </div>
            <div>
              <label className="block font-medium mb-1">Expiration</label>
              <select
                value={expirySeconds}
                onChange={(e) => setExpirySeconds(Number(e.target.value))}
                className="w-full px-3 py-2 rounded-md border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#111317] text-xs"
              >
                {EXPIRY_OPTIONS.map((opt) => (
                  <option key={opt.seconds} value={opt.seconds}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>
          </div>

          {error && (
            <div className="rounded border border-red-500/40 bg-red-500/10 px-3 py-2 text-red-400">
              {error}
            </div>
          )}

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={publishing}
              className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md bg-[#3ecf8e] text-[#090b0d] font-semibold hover:opacity-90 disabled:opacity-60 cursor-pointer"
            >
              {publishing && <Loader2 className="w-3.5 h-3.5 animate-spin" />}
              <span>{publishing ? "Publishing..." : "Publish Map"}</span>
            </button>
          </div>

          {latestResult?.share_url && (
            <div className="rounded-lg border border-[#3ecf8e]/40 bg-[#3ecf8e]/10 p-3 space-y-2">
              <div className="font-semibold text-[#3ecf8e]">Shareable Unified Map API URL</div>
              <div className="flex items-center gap-2">
                <input
                  type="text"
                  readOnly
                  value={latestResult.share_url}
                  className="flex-1 px-2.5 py-1.5 rounded border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#111317] font-mono text-[11px]"
                />
                <button
                  type="button"
                  onClick={() => handleCopy(latestResult.share_url)}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded border border-neutral-300 dark:border-[#343434] hover:bg-neutral-100 dark:hover:bg-[#2a2a2a] cursor-pointer"
                >
                  {copiedUrl ? <Check className="w-3.5 h-3.5 text-[#3ecf8e]" /> : <Copy className="w-3.5 h-3.5" />}
                  <span>{copiedUrl ? "Copied" : "Copy"}</span>
                </button>
              </div>
              <div className="flex items-center gap-3 text-[11px]">
                <a
                  href={latestResult.share_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 text-[#3ecf8e] hover:underline"
                >
                  <span>Preview Config</span>
                  <ExternalLink className="w-3 h-3" />
                </a>
                {latestResult.style_url && (
                  <a
                    href={latestResult.style_url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="inline-flex items-center gap-1 text-[#3ecf8e] hover:underline"
                  >
                    <span>MapLibre style.json</span>
                    <ExternalLink className="w-3 h-3" />
                  </a>
                )}
              </div>
            </div>
          )}

          {publications.length > 0 && (
            <div className="border-t border-neutral-200 dark:border-[#2a2a2a] pt-3 space-y-2">
              <div className="font-semibold text-neutral-600 dark:text-neutral-300">
                Active Publications ({publications.length})
              </div>
              <div className="max-h-36 overflow-y-auto space-y-1.5">
                {publications.map((pub) => (
                  <div
                    key={pub.map_id}
                    className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded border border-neutral-200 dark:border-[#2a2a2a] bg-neutral-50 dark:bg-[#111317]"
                  >
                    <div className="min-w-0">
                      <div className="font-medium truncate">{pub.name}</div>
                      <div className="text-[10px] text-neutral-500 font-mono">{pub.map_id}</div>
                    </div>
                    <button
                      type="button"
                      onClick={() => handleRevoke(pub.map_id)}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded text-red-400 hover:bg-red-500/10 cursor-pointer"
                      title="Revoke share link"
                    >
                      <Trash2 className="w-3 h-3" />
                      <span>Revoke</span>
                    </button>
                  </div>
                ))}
              </div>
            </div>
          )}
        </form>
      </div>
    </div>
  )
}
