import React, { useEffect, useRef } from "react"
import {
  MAPPLS_UJJAIN_CENTER,
  MAPPLS_UJJAIN_ZOOM,
  initializeMapplsComposite,
  syncMapplsCameraFromMapLibre,
} from "../../lib/baselayers/mapplsComposite"

/**
 * Isolated non-interactive Mappls (+ Ujjain CCTV WMS) renderer positioned beneath
 * the transparent MapLibre GIS canvas so all MapLibre vector/raster/icon/CP layers
 * remain interactive and synchronized.
 */
export default function MapplsCompositeLayer({
  maplibreMap,
  provider = "mappls_ujjain_cctv", // "mappls" | "mappls_ujjain_cctv"
  visible = true,
  wmsVisible = true,
  wmsOpacity = 1.0,
  reloadTick = 0,
  sdkKey = "",
  wmsToken = "",
  onStatusChange,
}) {
  const containerRef = useRef(null)
  const instanceRef = useRef(null)
  const maplibreMapRef = useRef(maplibreMap)
  maplibreMapRef.current = maplibreMap
  const includeWMS = provider === "mappls_ujjain_cctv"

  useEffect(() => {
    const container = containerRef.current
    if (!container) return undefined

    let cancelled = false
    onStatusChange?.({ sdkStatus: "loading", wmsStatus: includeWMS ? "loading" : "disabled", error: null, wmsError: null })

    const initialCenter = maplibreMap?.getCenter?.()
    const initialZoom = maplibreMap?.getZoom?.()

    initializeMapplsComposite(container, {
      sdkKey,
      wmsToken,
      includeWMS,
      center:
        initialCenter && Number.isFinite(initialCenter.lat) && Number.isFinite(initialCenter.lng)
          ? { lat: initialCenter.lat, lng: initialCenter.lng }
          : MAPPLS_UJJAIN_CENTER,
      zoom: Number.isFinite(initialZoom) ? initialZoom : MAPPLS_UJJAIN_ZOOM,
      wmsOpacity,
      wmsVisible,
      fallbackGLMap: maplibreMap,
    })
      .then(async (inst) => {
        if (cancelled) {
          inst.destroy()
          return
        }
        instanceRef.current = inst
        const latestGLMap = maplibreMapRef.current
        if (latestGLMap) {
          syncMapplsCameraFromMapLibre(inst.map, latestGLMap)
          if (includeWMS && inst.wmsStatus === "error") {
            const res = await inst.reloadWms({ wmsOpacity, wmsVisible, fallbackGLMap: latestGLMap })
            if (cancelled) return
            onStatusChange?.({
              sdkStatus: "ready",
              wmsStatus: res?.error ? "error" : "ready",
              error: null,
              wmsError: res?.error || null,
            })
            return
          }
        }
        onStatusChange?.({
          sdkStatus: "ready",
          wmsStatus: inst.wmsStatus,
          error: null,
          wmsError: inst.wmsError,
        })
      })
      .catch((err) => {
        if (cancelled) return
        onStatusChange?.({
          sdkStatus: "error",
          wmsStatus: includeWMS ? "error" : "disabled",
          error: err?.message || "Failed to initialize Mappls SDK.",
          wmsError: null,
        })
      })

    return () => {
      cancelled = true
      if (instanceRef.current) {
        instanceRef.current.destroy()
        instanceRef.current = null
      }
    }
  }, [provider, sdkKey, wmsToken])

  // Synchronize MapLibre camera -> Mappls camera without recursive loops, and attach GL WMS fallback if needed
  useEffect(() => {
    if (!maplibreMap) return undefined
    if (instanceRef.current?.map) {
      syncMapplsCameraFromMapLibre(instanceRef.current.map, maplibreMap)
      if (includeWMS && instanceRef.current.wmsStatus === "error") {
        instanceRef.current.reloadWms({ wmsOpacity, wmsVisible, fallbackGLMap: maplibreMap }).then((res) => {
          onStatusChange?.({
            sdkStatus: "ready",
            wmsStatus: res?.error ? "error" : "ready",
            error: null,
            wmsError: res?.error || null,
          })
        })
      }
    }
    let rafId = 0
    const sync = () => {
      if (rafId) cancelAnimationFrame(rafId)
      rafId = requestAnimationFrame(() => {
        if (instanceRef.current?.map) {
          syncMapplsCameraFromMapLibre(instanceRef.current.map, maplibreMap)
        }
      })
    }
    maplibreMap.on("move", sync)
    maplibreMap.on("zoom", sync)
    maplibreMap.on("rotate", sync)
    maplibreMap.on("pitch", sync)
    return () => {
      if (rafId) cancelAnimationFrame(rafId)
      maplibreMap.off("move", sync)
      maplibreMap.off("zoom", sync)
      maplibreMap.off("rotate", sync)
      maplibreMap.off("pitch", sync)
    }
  }, [maplibreMap])

  // Independent WMS opacity control (never alters Mappls background opacity)
  useEffect(() => {
    instanceRef.current?.setWmsOpacity?.(wmsOpacity)
  }, [wmsOpacity])

  // Independent WMS visibility control
  useEffect(() => {
    instanceRef.current?.setWmsVisible?.(wmsVisible)
  }, [wmsVisible])

  // Explicit WMS reload trigger
  useEffect(() => {
    if (reloadTick <= 0 || !includeWMS || !instanceRef.current) return
    let cancelled = false
    onStatusChange?.({ sdkStatus: "ready", wmsStatus: "loading", error: null, wmsError: null })
    instanceRef.current
      .reloadWms({ wmsOpacity, wmsVisible, fallbackGLMap: maplibreMap })
      .then((res) => {
        if (cancelled) return
        onStatusChange?.({
          sdkStatus: "ready",
          wmsStatus: res?.error ? "error" : "ready",
          error: null,
          wmsError: res?.error || null,
        })
      })
  }, [reloadTick, includeWMS])

  return (
    <div
      className="absolute inset-0 z-0 pointer-events-none select-none overflow-hidden"
      style={{ opacity: visible ? 1 : 0 }}
      aria-hidden="true"
    >
      <div ref={containerRef} className="w-full h-full" />
      <div className="absolute bottom-1 left-2 px-1.5 py-0.5 rounded bg-black/55 text-[9.5px] text-white/90 font-sans">
        © Mappls (MapmyIndia){includeWMS ? " • Ujjain CCTV WMS" : ""}
      </div>
    </div>
  )
}
