import React, { useCallback, useEffect, useMemo, useState } from "react"
import { Map as MapIcon, AlertTriangle, Loader2, Code2, ExternalLink } from "lucide-react"
import { API_URL, baseLayerPreviewUrl, getBaseLayerLiveMapViewUrl } from "../../api"
import {
  buildBaseLayerApiConfig,
  normalizeBaseLayerConfig,
  validateProviderConfig,
} from "../../lib/baselayers/baseLayerProvider"
import BaseLayerRenderer from "./BaseLayerRenderer"

export default function BaseLayerPreview({ layer, title = "Selected Base Layer Preview" }) {
  const [liveStatus, setLiveStatus] = useState("idle")
  const [liveError, setLiveError] = useState("")
  const [showApiConfig, setShowApiConfig] = useState(false)

  const config = useMemo(() => normalizeBaseLayerConfig(layer, { apiUrl: API_URL }), [layer])
  const validation = useMemo(() => validateProviderConfig(config), [config])
  const apiConfig = useMemo(() => {
    const baseCfg = buildBaseLayerApiConfig(layer, { apiUrl: API_URL })
    if (!baseCfg) return null
    const base = String(API_URL || "").replace(/\/+$/, "")
    const liveJsonPath = `/api/base-layers/${encodeURIComponent(layer?.id || "")}/live-map`
    return {
      ...baseCfg,
      live_map_api: base ? `${base}${liveJsonPath}` : liveJsonPath,
      live_map_view_url: getBaseLayerLiveMapViewUrl(layer?.id || ""),
    }
  }, [layer])

  useEffect(() => {
    setLiveStatus("idle")
    setLiveError("")
  }, [layer?.id, config?.provider, config?.tileUrl, config?.styleUrl])

  const handleStatusChange = useCallback(({ status, error }) => {
    setLiveStatus(status || "idle")
    setLiveError(error || "")
  }, [])

  if (!layer || !config) {
    return (
      <div className="rounded-[10px] border border-dashed border-neutral-300 dark:border-[#2e2e2e] p-6 text-center text-xs text-neutral-500 dark:text-neutral-400">
        Select a base layer to inspect its geographic reference details and coverage.
      </div>
    )
  }

  const hasLiveMapSource =
    config.provider === "mappls" ||
    config.provider === "maplibre" ||
    config.provider === "xyz" ||
    config.provider === "wmts" ||
    config.provider === "wms" ||
    config.provider === "unsupported" ||
    Boolean(config.tileUrl || config.imageUrl || config.geojsonUrl)

  const fallbackPreviewSrc = !hasLiveMapSource && layer.preview_path ? baseLayerPreviewUrl(layer.preview_path) : null
  const displayError = (!validation.valid ? validation.error : "") || liveError || layer.validation_error || ""
  const effectiveStatus = !validation.valid ? "error" : liveStatus

  return (
    <div className="rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50 dark:bg-[#17191d] overflow-hidden flex flex-col">
      {/* Visual preview area */}
      <div className="relative h-52 w-full bg-[#111317] flex items-center justify-center overflow-hidden">
        {hasLiveMapSource ? (
          <>
            <BaseLayerRenderer layer={layer} onStatusChange={handleStatusChange} />
            {effectiveStatus === "loading" && (
              <div className="absolute inset-0 bg-[#111317]/75 flex flex-col items-center justify-center text-neutral-200 text-xs gap-1.5 pointer-events-none">
                <Loader2 className="w-5 h-5 animate-spin text-[#3ecf8e]" />
                <span>Loading {layer.name} ({config.provider}) preview...</span>
              </div>
            )}
            {effectiveStatus === "error" && (
              <div className="absolute inset-0 bg-[#111317]/90 flex flex-col items-center justify-center px-4 text-center text-xs text-amber-300 gap-1">
                <AlertTriangle className="w-6 h-6 text-amber-400" />
                <span className="font-semibold">Preview Unavailable</span>
                <span className="text-[11px] text-neutral-300 line-clamp-3">{displayError}</span>
              </div>
            )}
          </>
        ) : fallbackPreviewSrc ? (
          <img
            src={fallbackPreviewSrc}
            alt={layer.name}
            loading="lazy"
            className="max-h-full max-w-full object-contain"
            onError={(e) => {
              e.currentTarget.style.display = "none"
            }}
          />
        ) : (
          <div className="flex flex-col items-center text-neutral-400">
            <MapIcon className="w-10 h-10 mb-1" />
            <span className="text-[11px]">Geographic reference preview</span>
          </div>
        )}
      </div>

      {/* Title, provider badge & API configuration */}
      <div className="p-3.5 space-y-2 text-xs">
        {displayError && effectiveStatus !== "loading" && (
          <div className="rounded border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-700 dark:text-amber-300 flex items-start gap-1.5">
            <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
            <span>{displayError}</span>
          </div>
        )}
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="font-bold text-neutral-900 dark:text-white truncate">{layer.name}</div>
            {layer.description && (
              <div className="text-[11px] text-neutral-500 dark:text-neutral-400 mt-0.5">
                {layer.description}
              </div>
            )}
          </div>
          <div className="flex items-center gap-1.5 shrink-0">
            <span
              data-testid="preview-provider-badge"
              className="px-1.5 py-0.5 rounded bg-neutral-200 dark:bg-[#2a2a2a] text-[10px] font-mono uppercase text-neutral-700 dark:text-neutral-200"
            >
              {config.provider}
            </span>
            {apiConfig && (
              <button
                type="button"
                onClick={() => setShowApiConfig((v) => !v)}
                className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-neutral-300 dark:border-[#343434] text-[10px] font-mono text-neutral-600 dark:text-neutral-300 hover:bg-neutral-200/60 dark:hover:bg-[#2a2a2a] cursor-pointer"
                title={title}
              >
                <Code2 className="w-3 h-3" />
                <span>API</span>
              </button>
            )}
          </div>
        </div>
        {showApiConfig && apiConfig && (
          <div className="space-y-1.5">
            {apiConfig.live_map_view_url && (
              <div className="flex items-center justify-between gap-2 px-2 py-1 rounded bg-neutral-100 dark:bg-[#111317] border border-neutral-200 dark:border-[#2a2a2a] text-[10px]">
                <span className="text-neutral-600 dark:text-neutral-300 truncate">
                  Live Mappls API: <code className="font-mono">{apiConfig.live_map_api}</code>
                </span>
                <a
                  href={apiConfig.live_map_view_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 text-[#3ecf8e] hover:underline shrink-0 font-medium"
                >
                  <span>Open Live View</span>
                  <ExternalLink className="w-3 h-3" />
                </a>
              </div>
            )}
            <pre
              data-testid="preview-api-config"
              className="p-2 rounded bg-neutral-100 dark:bg-[#111317] border border-neutral-200 dark:border-[#2a2a2a] text-[10px] font-mono text-neutral-700 dark:text-neutral-300 overflow-x-auto max-h-36"
            >
              {JSON.stringify(apiConfig, null, 2)}
            </pre>
          </div>
        )}
      </div>
    </div>
  )
}
