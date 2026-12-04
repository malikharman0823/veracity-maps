import React, { useEffect, useRef, useState } from "react"
import { Map as MapLibreMap } from "maplibre-gl"
import { Globe, Map as MapIcon, CheckCircle2, AlertTriangle, Compass, Loader2 } from "lucide-react"
import { baseLayerPreviewUrl } from "../../api"
import { initializeMapplsComposite } from "../../lib/baselayers/mapplsComposite"

export default function BaseLayerPreview({ layer, title = "Selected Base Layer Preview" }) {
  const previewContainerRef = useRef(null)
  const [liveStatus, setLiveStatus] = useState("idle")
  const [liveError, setLiveError] = useState("")

  const isComposite = Boolean(layer && (layer.source_type === "composite" || layer.id === "mappls_ujjain_cctv"))
  const isWMTS = Boolean(layer && (layer.source_type === "wmts" || layer.id === "uscl_kumbh_mela"))
  const isLivePreview = isComposite || isWMTS

  useEffect(() => {
    if (!isLivePreview || !previewContainerRef.current) {
      setLiveStatus("idle")
      setLiveError("")
      return
    }

    let cancelled = false
    let compositeInstance = null
    let wmtsMap = null
    setLiveStatus("loading")
    setLiveError("")

    const center = layer?.rendering_source?.default_center || { lat: 23.1765, lng: 75.7885 }
    const zoom = layer?.rendering_source?.default_zoom || 12

    if (isWMTS) {
      const tileUrl = layer?.tile_url || layer?.rendering_source?.tile_url || ""
      if (!tileUrl) {
        setLiveStatus("error")
        setLiveError("WMTS tile URL is missing.")
        return undefined
      }
      try {
        const sourceOpts = {
          type: "raster",
          tiles: [tileUrl],
          tileSize: layer?.tile_size || 256,
          minzoom: 10,
          maxzoom: 21,
        }
        if (Array.isArray(layer?.extent) && layer.extent.length === 4) {
          sourceOpts.bounds = layer.extent.map(Number)
        }
        wmtsMap = new MapLibreMap({
          container: previewContainerRef.current,
          center: [Number(center.lng) || 75.7885, Number(center.lat) || 23.1765],
          zoom: Number(zoom) || 12,
          attributionControl: false,
          style: {
            version: 8,
            sources: {
              "osm-preview": {
                type: "raster",
                tiles: ["https://tile.openstreetmap.org/{z}/{x}/{y}.png"],
                tileSize: 256,
              },
              "wmts-preview": sourceOpts,
            },
            layers: [
              { id: "osm-preview-layer", type: "raster", source: "osm-preview" },
              { id: "wmts-preview-layer", type: "raster", source: "wmts-preview" },
            ],
          },
        })
        wmtsMap.on("load", () => {
          if (!cancelled) {
            setLiveStatus("ready")
            setLiveError("")
          }
        })
        wmtsMap.on("error", (e) => {
          if (!cancelled && e?.error?.message) {
            setLiveStatus("error")
            setLiveError(e.error.message)
          }
        })
      } catch (err) {
        setLiveStatus("error")
        setLiveError(err?.message || "Failed to initialize WMTS preview.")
      }
      return () => {
        cancelled = true
        if (wmtsMap) {
          try {
            wmtsMap.remove()
          } catch {}
          wmtsMap = null
        }
      }
    }

    initializeMapplsComposite(previewContainerRef.current, {
      center,
      zoom,
      includeWMS: true,
    })
      .then((instance) => {
        if (cancelled) {
          instance.destroy?.()
          return
        }
        compositeInstance = instance
        if (instance.wmsStatus === "error") {
          setLiveStatus("partial")
          setLiveError(instance.wmsError || "Ujjain CCTV WMS overlay failed to load.")
        } else {
          setLiveStatus("ready")
          setLiveError("")
        }
      })
      .catch((err) => {
        if (cancelled) return
        setLiveStatus("error")
        setLiveError(err?.message || "Failed to load Mappls composite preview.")
      })

    return () => {
      cancelled = true
      if (compositeInstance) {
        compositeInstance.destroy?.()
        compositeInstance = null
      }
    }
  }, [isLivePreview, isWMTS, layer?.id])

  if (!layer) {
    return (
      <div className="rounded-[10px] border border-dashed border-neutral-300 dark:border-[#2e2e2e] p-6 text-center text-xs text-neutral-500 dark:text-neutral-400">
        Select a base layer to inspect its geographic reference details and coverage.
      </div>
    )
  }

  const isDefault = Boolean(layer.is_default || layer.id === "world_map")
  const previewSrc = !isDefault && !isLivePreview && layer.preview_path ? baseLayerPreviewUrl(layer.preview_path) : null
  const ext = Array.isArray(layer.extent) && layer.extent.length === 4 ? layer.extent.map(Number) : null
  const isReady = isLivePreview ? liveStatus === "ready" : (layer.status === "ready" || isDefault)
  const displayError = liveError || layer.validation_error || ""
  const statusLabel = isLivePreview
    ? liveStatus === "loading"
      ? "Validating..."
      : liveStatus === "ready"
        ? "Ready"
        : liveStatus === "partial"
          ? "WMS Error"
          : liveStatus === "error"
            ? "Error"
            : layer.status || "unvalidated"
    : isReady
      ? "Ready"
      : layer.status

  return (
    <div className="rounded-[10px] border border-neutral-200 dark:border-[#2e2e2e] bg-neutral-50 dark:bg-[#17191d] overflow-hidden flex flex-col">
      <div className="px-3.5 py-2 border-b border-neutral-200 dark:border-[#2a2d34] flex items-center justify-between">
        <span className="text-[11px] font-semibold uppercase tracking-wide text-neutral-500 dark:text-neutral-400">
          {title}
        </span>
        <span
          className={`inline-flex items-center gap-1 text-[10px] font-semibold px-2 py-0.5 rounded-full ${
            isReady
              ? "bg-emerald-500/15 text-emerald-600 dark:text-emerald-400"
              : "bg-amber-500/15 text-amber-600 dark:text-amber-400"
          }`}
        >
          {isLivePreview && liveStatus === "loading" ? (
            <Loader2 className="w-3 h-3 animate-spin" />
          ) : isReady ? (
            <CheckCircle2 className="w-3 h-3" />
          ) : (
            <AlertTriangle className="w-3 h-3" />
          )}
          {statusLabel}
        </span>
      </div>

      {/* Visual preview area */}
      <div className="relative h-44 w-full bg-[#111317] flex items-center justify-center overflow-hidden">
        {isDefault ? (
          <div className="w-full h-full bg-gradient-to-br from-[#0d2233] via-[#13384a] to-[#1a4b38] flex flex-col items-center justify-center px-4 text-center">
            <Globe className="w-12 h-12 text-[#3ecf8e] mb-2" />
            <div className="text-sm font-bold text-white">Default World Map</div>
            <div className="text-[11px] text-emerald-200/80 mt-0.5">
              OpenStreetMap global geographic reference (EPSG:3857)
            </div>
          </div>
        ) : isLivePreview ? (
          <>
            <div ref={previewContainerRef} className="w-full h-full" />
            {liveStatus === "loading" && (
              <div className="absolute inset-0 bg-[#111317]/75 flex flex-col items-center justify-center text-neutral-200 text-xs gap-1.5 pointer-events-none">
                <Loader2 className="w-5 h-5 animate-spin text-[#3ecf8e]" />
                <span>Loading {layer.name} preview...</span>
              </div>
            )}
            {liveStatus === "error" && (
              <div className="absolute inset-0 bg-[#111317]/90 flex flex-col items-center justify-center px-4 text-center text-xs text-amber-300 gap-1">
                <AlertTriangle className="w-6 h-6 text-amber-400" />
                <span className="font-semibold">Preview Unavailable</span>
                <span className="text-[11px] text-neutral-300 line-clamp-3">{displayError}</span>
              </div>
            )}
          </>
        ) : previewSrc ? (
          <img
            src={previewSrc}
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

      {/* Structured geographic metadata */}
      <div className="p-3.5 space-y-2 text-xs">
        {isLivePreview && displayError && liveStatus !== "loading" && (
          <div className="rounded border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-700 dark:text-amber-300 flex items-start gap-1.5">
            <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
            <span>{displayError}</span>
          </div>
        )}
        <div>
          <div className="font-bold text-neutral-900 dark:text-white">{layer.name}</div>
          {layer.description && (
            <div className="text-[11px] text-neutral-500 dark:text-neutral-400 mt-0.5">
              {layer.description}
            </div>
          )}
        </div>

        <dl className="grid grid-cols-2 gap-2 pt-2 border-t border-neutral-200 dark:border-[#2a2d34] text-[11px]">
          <div>
            <dt className="text-[10px] uppercase text-neutral-400">Source CRS</dt>
            <dd className="font-mono font-semibold text-neutral-800 dark:text-neutral-200">
              {layer.source_crs || "Unassigned"}
            </dd>
          </div>
          <div>
            <dt className="text-[10px] uppercase text-neutral-400">Source Type</dt>
            <dd className="font-semibold uppercase text-neutral-800 dark:text-neutral-200">
              {isDefault ? "World Map" : (layer.source_type || "raster")}
            </dd>
          </div>
          {!isDefault && (layer.dataset_name || layer.dataset_id) && (
            <div className="col-span-2">
              <dt className="text-[10px] uppercase text-neutral-400">Source Dataset</dt>
              <dd className="font-medium text-neutral-800 dark:text-neutral-200 truncate">
                {layer.dataset_name || layer.dataset_id}
              </dd>
            </div>
          )}
          <div className="col-span-2">
            <dt className="text-[10px] uppercase text-neutral-400 flex items-center gap-1">
              <Compass className="w-3 h-3 text-[#3ecf8e]" />
              Geographic Extent (W, S, E, N)
            </dt>
            <dd className="font-mono text-[10px] text-neutral-700 dark:text-neutral-300 mt-0.5 break-all">
              {ext
                ? `[${ext.map((v) => v.toFixed(5)).join(", ")}]`
                : "Not available — georeferencing required"}
            </dd>
          </div>
        </dl>
      </div>
    </div>
  )
}
