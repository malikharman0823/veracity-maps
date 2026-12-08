import React, { useEffect, useMemo, useState } from "react"
import {
  analyzeBaseLayerLink,
  validateBaseLayerLink,
  registerBaseLayerLink,
  selectWorkspaceBaseLayer,
  readableApiError,
} from "../../api"
import BaseLayerPreview from "./BaseLayerPreview"

function errorText(err, fallback) {
  const res = readableApiError(err, fallback)
  if (typeof res === "string") return res
  if (res && typeof res === "object") {
    return res.details ? `${res.message} ${res.details}` : res.message || fallback
  }
  return fallback
}
import {
  X,
  Link2,
  Search,
  KeyRound,
  ShieldCheck,
  Map as MapIcon,
  CheckCircle2,
  AlertCircle,
  Loader2,
} from "lucide-react"

export default function RegisterLinkModal({
  open,
  workspaceId,
  activeBaseLayer = null,
  onClose,
  onRegistered,
}) {
  const [sourceMode, setSourceMode] = useState("workspace") // "workspace" | "url"
  const [urlInput, setUrlInput] = useState("")
  const [layerName, setLayerName] = useState("")
  const [credentialsJson, setCredentialsJson] = useState("")
  const [refreshIntervalSec, setRefreshIntervalSec] = useState(0)
  const [analysis, setAnalysis] = useState(null)
  const [selectedLayerName, setSelectedLayerName] = useState("")
  const [selectedMatrixSet, setSelectedMatrixSet] = useState("")
  const [validation, setValidation] = useState(null)
  const [analyzing, setAnalyzing] = useState(false)
  const [validating, setValidating] = useState(false)
  const [registering, setRegistering] = useState(false)
  const [error, setError] = useState("")

  useEffect(() => {
    if (!open) return undefined
    const onKeyDown = (e) => {
      if (e.key === "Escape") onClose?.()
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [open, onClose])

  const previewLayer = useMemo(() => {
    if (!validation?.is_valid || !validation?.preview_token) return null
    const bounds = Array.isArray(analysis?.bounds) && analysis.bounds.length === 4
      ? analysis.bounds
      : [-180, -85.05112878, 180, 85.05112878]
    const centerLng = (Number(bounds[0]) + Number(bounds[2])) / 2
    const centerLat = (Number(bounds[1]) + Number(bounds[3])) / 2
    const minZoom = analysis?.min_zoom ?? 0
    const maxZoom = analysis?.max_zoom ?? 19
    const defaultZoom = maxZoom >= 12 && minZoom <= 12 ? 12 : Math.max(minZoom, 2)
    const tileUrl = `/api/base-layers/links/preview/${encodeURIComponent(validation.preview_token)}/tiles/{z}/{x}/{y}.png`
    return {
      id: validation.preview_token,
      name: layerName.trim() || analysis?.default_name || "Link Preview",
      source_type: validation.source_type || analysis?.source_type || "xyz",
      source_crs: analysis?.supported_crs?.[0] || "EPSG:3857",
      tile_url: tileUrl,
      tile_size: 256,
      extent: bounds,
      status: "ready",
      rendering_source: {
        mode: "tiles",
        tile_url: tileUrl,
        min_zoom: minZoom,
        max_zoom: maxZoom,
        default_center: { lat: centerLat, lng: centerLng },
        default_zoom: defaultZoom,
      },
    }
  }, [validation, analysis, layerName])

  const handleRegister = async () => {
    if (!validation?.is_valid || registering) return
    let creds
    try {
      creds = parseCredentialsInput()
    } catch (jsonErr) {
      setError(jsonErr.message || "Invalid credentials JSON.")
      return
    }
    setRegistering(true)
    setError("")
    try {
      const regRes = await registerBaseLayerLink({
        url: sourceMode === "workspace" ? "" : urlInput.trim(),
        source_base_layer_id: sourceMode === "workspace" ? effectiveSourceLayerId : undefined,
        name: layerName.trim() || analysis?.default_name || undefined,
        source_type: validation.source_type || analysis?.source_type,
        layer_name: selectedLayerName || undefined,
        tile_matrix_set: selectedMatrixSet || undefined,
        format: analysis?.supported_formats?.[0] || undefined,
        crs: analysis?.supported_crs?.[0] || undefined,
        min_zoom: analysis?.min_zoom ?? undefined,
        max_zoom: analysis?.max_zoom ?? undefined,
        bounds: Array.isArray(analysis?.bounds) && analysis.bounds.length === 4 ? analysis.bounds : undefined,
        credentials: creds,
        preview_token: validation.preview_token,
        refresh_interval_seconds: refreshIntervalSec,
      })
      const baseLayer = regRes?.base_layer
      if (!baseLayer?.id) {
        throw new Error("Base layer registration did not return a valid layer.")
      }
      if (workspaceId) {
        await selectWorkspaceBaseLayer(workspaceId, {
          base_layer_type: "custom",
          base_layer_id: baseLayer.id,
        }).catch(() => undefined)
      }
      onRegistered?.({ baseLayer, baseLayerType: "custom" })
    } catch (err) {
      setError(errorText(err, "Failed to register link base layer."))
    } finally {
      setRegistering(false)
    }
  }

  if (!open) return null

  const parseCredentialsInput = () => {
    const trimmed = credentialsJson.trim()
    if (!trimmed) return undefined
    const parsed = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      throw new Error('Credentials must be a JSON object, e.g. {"API_KEY":"your-key"}.')
    }
    return parsed
  }

  const effectiveSourceLayerId = activeBaseLayer?.id || "world_map"
  const effectiveSourceLayerName = activeBaseLayer?.name || "Default World Map"

  const handleAnalyze = async (e) => {
    e?.preventDefault()
    if (sourceMode === "url" && !urlInput.trim()) {
      setError("Enter a tile service URL (XYZ, WMTS, or WMS) to analyze.")
      return
    }
    let creds
    try {
      creds = parseCredentialsInput()
    } catch (jsonErr) {
      setError(jsonErr.message || "Invalid credentials JSON.")
      return
    }
    setAnalyzing(true)
    setError("")
    setValidation(null)
    try {
      const data = await analyzeBaseLayerLink(
        sourceMode === "workspace"
          ? { url: "", source_base_layer_id: effectiveSourceLayerId, credentials: creds }
          : { url: urlInput.trim(), credentials: creds }
      )
      const next = data?.analysis || null
      setAnalysis(next)
      setSelectedLayerName(next?.layers?.[0]?.name || next?.layers?.[0]?.id || "")
      setSelectedMatrixSet(next?.tile_matrix_sets?.[0]?.identifier || "")
      if (next?.default_name && !layerName.trim()) {
        setLayerName(next.default_name)
      }
    } catch (err) {
      setAnalysis(null)
      setError(errorText(err, "Failed to analyze tile service URL."))
    } finally {
      setAnalyzing(false)
    }
  }

  const handleValidate = async () => {
    if (!analysis || validating) return
    let creds
    try {
      creds = parseCredentialsInput()
    } catch (jsonErr) {
      setError(jsonErr.message || "Invalid credentials JSON.")
      return
    }
    setValidating(true)
    setError("")
    try {
      const data = await validateBaseLayerLink({
        url: sourceMode === "workspace" ? "" : urlInput.trim(),
        source_base_layer_id: sourceMode === "workspace" ? effectiveSourceLayerId : undefined,
        source_type: analysis.source_type,
        layer_name: selectedLayerName || undefined,
        tile_matrix_set: selectedMatrixSet || undefined,
        format: analysis.supported_formats?.[0] || undefined,
        crs: analysis.supported_crs?.[0] || undefined,
        min_zoom: analysis.min_zoom ?? undefined,
        max_zoom: analysis.max_zoom ?? undefined,
        bounds: Array.isArray(analysis.bounds) && analysis.bounds.length === 4 ? analysis.bounds : undefined,
        credentials: creds,
      })
      const val = data?.validation || null
      setValidation(val)
      if (val && !val.is_valid && val.error) {
        setError(val.error)
      }
    } catch (err) {
      setValidation(null)
      setError(errorText(err, "Failed to validate tile source."))
    } finally {
      setValidating(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px] p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="register-link-modal-title"
    >
      <div className="w-full max-w-2xl max-h-[90vh] flex flex-col rounded-[10px] border border-neutral-300 dark:border-[#2e2e2e] bg-white dark:bg-[#1c1c1c] text-neutral-900 dark:text-neutral-100 shadow-2xl overflow-hidden">
        {/* Header */}
        <div className="flex items-center justify-between px-4 py-3 border-b border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50 dark:bg-[#222222]">
          <div className="flex items-center gap-2">
            <div className="size-7 rounded-[6px] bg-[#3ecf8e]/15 text-[#24b47e] dark:text-[#3ecf8e] flex items-center justify-center">
              <Link2 className="size-4" />
            </div>
            <div>
              <h2 id="register-link-modal-title" className="text-sm font-bold leading-tight">
                Register Link
              </h2>
              <p className="text-[11px] text-neutral-500 dark:text-neutral-400">
                Analyze, validate, preview, and register an external XYZ, WMTS, or WMS tile source.
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close Register Link modal"
            className="size-7 rounded-[6px] inline-flex items-center justify-center text-neutral-500 hover:text-neutral-900 dark:text-neutral-400 dark:hover:text-white hover:bg-neutral-200/70 dark:hover:bg-[#2f2f2f] cursor-pointer"
          >
            <X className="size-4" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-4 space-y-4">
          {error && (
            <div className="p-2.5 rounded-[8px] border border-red-500/30 bg-red-500/10 text-[11px] text-red-600 dark:text-red-400 flex items-start gap-2">
              <AlertCircle className="size-3.5 shrink-0 mt-0.5" />
              <span>{error}</span>
            </div>
          )}

          {/* 1. Source URL */}
          <form
            onSubmit={handleAnalyze}
            className="p-3 rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#171717] space-y-2.5"
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 text-xs font-semibold">
                <Search className="size-3.5 text-[#3ecf8e]" />
                <span>1. Base Layer Source</span>
              </div>
              <div className="inline-flex rounded-[6px] border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414] p-0.5 text-[10px]">
                <button
                  type="button"
                  onClick={() => {
                    setSourceMode("workspace")
                    setAnalysis(null)
                    setValidation(null)
                    setError("")
                  }}
                  className={`px-2 py-0.5 rounded-[4px] font-semibold cursor-pointer ${
                    sourceMode === "workspace"
                      ? "bg-[#3ecf8e] text-[#141414]"
                      : "text-neutral-600 dark:text-neutral-300 hover:text-neutral-900 dark:hover:text-white"
                  }`}
                >
                  Current Workspace Layer
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setSourceMode("url")
                    setAnalysis(null)
                    setValidation(null)
                    setError("")
                  }}
                  className={`px-2 py-0.5 rounded-[4px] font-semibold cursor-pointer ${
                    sourceMode === "url"
                      ? "bg-[#3ecf8e] text-[#141414]"
                      : "text-neutral-600 dark:text-neutral-300 hover:text-neutral-900 dark:hover:text-white"
                  }`}
                >
                  External URL
                </button>
              </div>
            </div>

            {sourceMode === "workspace" ? (
              <div className="flex items-center justify-between gap-2 p-2 rounded-[6px] border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414]">
                <div className="min-w-0">
                  <div className="text-xs font-semibold truncate">{effectiveSourceLayerName}</div>
                  <div className="text-[10px] font-mono text-neutral-500 dark:text-neutral-400 truncate">
                    ID: {effectiveSourceLayerId} • Type: {activeBaseLayer?.source_type || "world_map"}
                  </div>
                </div>
                <button
                  type="submit"
                  disabled={analyzing}
                  className="h-8 px-3 rounded-[6px] bg-[#3ecf8e] hover:bg-[#34b87d] text-[#141414] text-xs font-bold inline-flex items-center gap-1.5 disabled:opacity-40 cursor-pointer shrink-0"
                >
                  {analyzing ? <Loader2 className="size-3.5 animate-spin" /> : <Search className="size-3.5" />}
                  <span>Analyze</span>
                </button>
              </div>
            ) : (
              <div className="space-y-1">
                <label htmlFor="register-link-url" className="block text-[11px] font-medium text-neutral-600 dark:text-neutral-300">
                  Tile Service URL (XYZ, WMTS, or WMS)
                </label>
                <div className="flex gap-2">
                  <input
                    id="register-link-url"
                    type="url"
                    value={urlInput}
                    onChange={(e) => setUrlInput(e.target.value)}
                    placeholder="https://example.com/tiles/{z}/{x}/{y}.png?key=${API_KEY}"
                    className="flex-1 h-8 px-2.5 rounded-[6px] border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414] text-xs font-mono focus:outline-none focus:border-[#3ecf8e]"
                  />
                  <button
                    type="submit"
                    disabled={analyzing || !urlInput.trim()}
                    className="h-8 px-3 rounded-[6px] bg-[#3ecf8e] hover:bg-[#34b87d] text-[#141414] text-xs font-bold inline-flex items-center gap-1.5 disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed"
                  >
                    {analyzing ? <Loader2 className="size-3.5 animate-spin" /> : <Search className="size-3.5" />}
                    <span>Analyze</span>
                  </button>
                </div>
              </div>
            )}

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div className="space-y-1">
                <label htmlFor="register-link-name" className="block text-[11px] font-medium text-neutral-600 dark:text-neutral-300">
                  Layer Name <span className="text-neutral-400 font-normal">(optional)</span>
                </label>
                <input
                  id="register-link-name"
                  type="text"
                  value={layerName}
                  onChange={(e) => setLayerName(e.target.value)}
                  placeholder="e.g. City Orthophoto WMTS"
                  className="w-full h-8 px-2.5 rounded-[6px] border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414] text-xs focus:outline-none focus:border-[#3ecf8e]"
                />
              </div>
              <div className="space-y-1">
                <label htmlFor="register-link-refresh" className="block text-[11px] font-medium text-neutral-600 dark:text-neutral-300">
                  Auto-Refresh Check
                </label>
                <select
                  id="register-link-refresh"
                  value={refreshIntervalSec}
                  onChange={(e) => setRefreshIntervalSec(Number(e.target.value) || 0)}
                  className="w-full h-8 px-2 rounded-[6px] border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414] text-xs focus:outline-none focus:border-[#3ecf8e]"
                >
                  <option value={0}>Manual refresh only</option>
                  <option value={60}>Every 60 seconds (ETag/Last-Modified)</option>
                  <option value={300}>Every 5 minutes (ETag/Last-Modified)</option>
                </select>
              </div>
            </div>
          </form>

          {/* 2. Analysis */}
          <section className="p-3 rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#171717] space-y-2">
            <div className="flex items-center justify-between text-xs font-semibold">
              <span>2. Source Analysis</span>
              <span className="text-[10px] font-mono uppercase px-1.5 py-0.5 rounded bg-neutral-200 dark:bg-[#2a2a2a] text-neutral-700 dark:text-neutral-200">
                {analysis ? analysis.source_type : "Not analyzed"}
              </span>
            </div>
            {!analysis ? (
              <p className="text-[11px] text-neutral-500 dark:text-neutral-400">
                Detected service type (XYZ, WMTS, WMS), formats, layers, CRS, zoom range, and bounds will appear here.
              </p>
            ) : (
              <div className="space-y-1.5 text-[11px]">
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <span className="text-neutral-500 dark:text-neutral-400">Formats:</span>{" "}
                    <span className="font-mono">{(analysis.supported_formats || []).join(", ") || "—"}</span>
                  </div>
                  <div>
                    <span className="text-neutral-500 dark:text-neutral-400">CRS:</span>{" "}
                    <span className="font-mono">{(analysis.supported_crs || []).join(", ") || "—"}</span>
                  </div>
                  <div>
                    <span className="text-neutral-500 dark:text-neutral-400">Zoom Range:</span>{" "}
                    <span className="font-mono">
                      {analysis.min_zoom != null && analysis.max_zoom != null
                        ? `${analysis.min_zoom}–${analysis.max_zoom}`
                        : "—"}
                    </span>
                  </div>
                  <div>
                    <span className="text-neutral-500 dark:text-neutral-400">Probe:</span>{" "}
                    <span className="font-mono">
                      {analysis.probe_status ? `HTTP ${analysis.probe_status}` : "Pending"}
                      {analysis.probe_content_type ? ` (${analysis.probe_content_type})` : ""}
                    </span>
                  </div>
                </div>
                {Array.isArray(analysis.bounds) && analysis.bounds.length === 4 && (
                  <div>
                    <span className="text-neutral-500 dark:text-neutral-400">Bounds:</span>{" "}
                    <span className="font-mono">
                      [{analysis.bounds.map((v) => Number(v).toFixed(4)).join(", ")}]
                    </span>
                  </div>
                )}
                {Array.isArray(analysis.layers) && analysis.layers.length > 0 && (
                  <div className="space-y-1">
                    <span className="text-neutral-500 dark:text-neutral-400">Layer ({analysis.layers.length}):</span>{" "}
                    {analysis.layers.length === 1 ? (
                      <span className="font-mono">{analysis.layers[0].name || analysis.layers[0].id}</span>
                    ) : (
                      <select
                        value={selectedLayerName}
                        onChange={(e) => {
                          setSelectedLayerName(e.target.value)
                          setValidation(null)
                        }}
                        className="ml-1 h-6 px-1.5 rounded border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414] text-[11px] font-mono"
                      >
                        {analysis.layers.map((l) => (
                          <option key={l.id || l.name} value={l.name || l.id}>
                            {l.title || l.name || l.id}
                          </option>
                        ))}
                      </select>
                    )}
                  </div>
                )}
                {Array.isArray(analysis.tile_matrix_sets) && analysis.tile_matrix_sets.length > 0 && (
                  <div>
                    <span className="text-neutral-500 dark:text-neutral-400">TileMatrixSets:</span>{" "}
                    <span className="font-mono">
                      {analysis.tile_matrix_sets.map((t) => t.identifier).join(", ")}
                    </span>
                  </div>
                )}
                {analysis.requires_auth && (
                  <div className="p-2 rounded bg-amber-500/10 border border-amber-500/30 text-amber-700 dark:text-amber-300">
                    {analysis.auth_hint || "Authentication or unresolved variables required."}
                  </div>
                )}
                {Array.isArray(analysis.warnings) && analysis.warnings.length > 0 && (
                  <div className="text-amber-600 dark:text-amber-400 space-y-0.5">
                    {analysis.warnings.map((w, idx) => (
                      <div key={idx}>• {w}</div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </section>

          {/* 3. Authentication */}
          <section className="p-3 rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#171717] space-y-2">
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <KeyRound className="size-3.5 text-amber-500" />
              <span>3. Authentication &amp; Variables</span>
            </div>
            <label htmlFor="register-link-creds" className="block text-[11px] text-neutral-500 dark:text-neutral-400">
              Optional JSON object for unresolved <code className="font-mono">${"{VAR}"}</code> placeholders or API credentials (stored on backend only, never exposed to browser).
            </label>
            <textarea
              id="register-link-creds"
              rows={2}
              value={credentialsJson}
              onChange={(e) => setCredentialsJson(e.target.value)}
              placeholder='{"API_KEY":"your-key","TOKEN":"your-token"}'
              className="w-full p-2 rounded-[6px] border border-neutral-300 dark:border-[#343434] bg-white dark:bg-[#141414] text-xs font-mono focus:outline-none focus:border-[#3ecf8e]"
            />
          </section>

          {/* 4. Validation */}
          <section className="p-3 rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#171717] space-y-1.5">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-1.5 text-xs font-semibold">
                <ShieldCheck className="size-3.5 text-[#3ecf8e]" />
                <span>4. Tile Validation</span>
              </div>
              <button
                type="button"
                disabled={validating || !analysis}
                onClick={handleValidate}
                className="h-7 px-2.5 rounded-[5px] border border-neutral-300 dark:border-[#363636] text-[11px] font-medium hover:bg-neutral-200/60 dark:hover:bg-[#2a2a2a] disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed"
              >
                {validating ? "Validating…" : "Validate Source"}
              </button>
            </div>
            {!validation ? (
              <p className="text-[11px] text-neutral-500 dark:text-neutral-400">
                Tests HTTP status, content type, tile payload validity, CRS, and zoom compatibility before preview.
              </p>
            ) : (
              <div className={`p-2 rounded text-[11px] border ${
                validation.is_valid
                  ? "border-[#3ecf8e]/40 bg-[#3ecf8e]/10 text-[#1d9d68] dark:text-[#3ecf8e]"
                  : "border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400"
              }`}>
                <div className="font-semibold">
                  {validation.is_valid
                    ? `Validated (${validation.source_type?.toUpperCase()} • HTTP ${validation.http_status} • ${validation.content_type || "image"} • ${validation.image_width || 256}×${validation.image_height || 256})`
                    : validation.error || "Validation failed."}
                </div>
              </div>
            )}
          </section>

          {/* 5. Preview */}
          <section className="p-3 rounded-[8px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50/70 dark:bg-[#171717] space-y-1.5">
            <div className="flex items-center gap-1.5 text-xs font-semibold">
              <MapIcon className="size-3.5 text-[#3ecf8e]" />
              <span>5. MapLibre Preview</span>
            </div>
            {previewLayer ? (
              <BaseLayerPreview layer={previewLayer} title="Link Source Preview" />
            ) : (
              <div className="h-32 rounded-[6px] border border-dashed border-neutral-300 dark:border-[#343434] flex items-center justify-center text-[11px] text-neutral-500 dark:text-neutral-400">
                Validate a source to preview it in the existing MapLibre preview component.
              </div>
            )}
          </section>
        </div>

        {/* Footer — 6. Registration */}
        <div className="flex items-center justify-between px-4 py-3 border-t border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50 dark:bg-[#222222]">
          <span className="text-[11px] text-neutral-500 dark:text-neutral-400">
            Workspace: <code className="font-mono">{workspaceId || "temporary"}</code>
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="h-8 px-3 rounded-[6px] border border-neutral-300 dark:border-[#343434] text-xs font-medium hover:bg-neutral-200/60 dark:hover:bg-[#2e2e2e] cursor-pointer"
            >
              Cancel
            </button>
            <button
              type="button"
              disabled={registering || !validation?.is_valid}
              onClick={handleRegister}
              className="h-8 px-3.5 rounded-[6px] bg-[#3ecf8e] hover:bg-[#34b87d] text-[#141414] text-xs font-bold inline-flex items-center gap-1.5 disabled:opacity-40 cursor-pointer disabled:cursor-not-allowed"
            >
              {registering ? <Loader2 className="size-3.5 animate-spin" /> : <CheckCircle2 className="size-3.5" />}
              <span>Register Base Layer</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
