import React, { useEffect, useRef } from "react"
import { Map as MapLibreMap } from "maplibre-gl"
import { resolveBaseLayerCoordinates } from "../../lib/baseLayerUtils"

function buildMapLibreStyle(config) {
  if (config.styleUrl) {
    return config.styleUrl
  }

  if (config.provider === "local" && config.localMode === "image" && config.imageUrl) {
    const coords = config.coordinates || resolveBaseLayerCoordinates({ extent: config.bounds })
    if (!coords) {
      throw new Error("Local raster image base layer is missing geographic coordinates.")
    }
    return {
      version: 8,
      sources: {
        "preview-source": {
          type: "image",
          url: config.imageUrl,
          coordinates: coords,
        },
      },
      layers: [{ id: "preview-layer", type: "raster", source: "preview-source" }],
    }
  }

  if (config.provider === "local" && config.localMode === "vector" && config.geojsonUrl) {
    return {
      version: 8,
      sources: {
        "preview-source": {
          type: "geojson",
          data: config.geojsonUrl,
        },
      },
      layers: [
        {
          id: "preview-fill",
          type: "fill",
          source: "preview-source",
          paint: { "fill-color": "#3ecf8e", "fill-opacity": 0.25 },
        },
        {
          id: "preview-line",
          type: "line",
          source: "preview-source",
          paint: { "line-color": "#3ecf8e", "line-width": 2 },
        },
      ],
    }
  }

  const sourceOpts = {
    type: "raster",
    tiles: [config.tileUrl],
    tileSize: config.tileSize || 256,
    minzoom: config.minZoom ?? 0,
    maxzoom: config.maxZoom ?? 21,
  }
  if (Array.isArray(config.bounds) && config.bounds.length === 4) {
    sourceOpts.bounds = config.bounds
  }

  return {
    version: 8,
    sources: {
      "preview-source": sourceOpts,
    },
    layers: [{ id: "preview-layer", type: "raster", source: "preview-source" }],
  }
}

export default function MapLibreRenderer({
  config,
  onStatusChange,
  createMap = (opts) => new MapLibreMap(opts),
}) {
  const containerRef = useRef(null)

  useEffect(() => {
    if (!config || !containerRef.current) return undefined

    let cancelled = false
    let map = null
    onStatusChange?.({ status: "loading", error: "" })

    const onLoad = () => {
      if (!cancelled) {
        onStatusChange?.({ status: "ready", error: "" })
      }
    }
    const onError = (e) => {
      if (!cancelled && e?.error?.message) {
        onStatusChange?.({ status: "error", error: e.error.message })
      }
    }

    try {
      const style = buildMapLibreStyle(config)
      map = createMap({
        container: containerRef.current,
        center: [Number(config.center?.lng) || 0, Number(config.center?.lat) || 20],
        zoom: Number(config.zoom) || 2,
        attributionControl: false,
        style,
      })
      map.on("load", onLoad)
      map.on("error", onError)
    } catch (err) {
      onStatusChange?.({
        status: "error",
        error: err?.message || "Failed to initialize MapLibre preview.",
      })
    }

    return () => {
      cancelled = true
      if (map) {
        try {
          map.off?.("load", onLoad)
          map.off?.("error", onError)
          map.remove()
        } catch {}
        map = null
      }
    }
  }, [
    config?.baseLayerId,
    config?.provider,
    config?.tileUrl,
    config?.styleUrl,
    config?.imageUrl,
    config?.geojsonUrl,
    config?.center?.lng,
    config?.center?.lat,
    config?.zoom,
    createMap,
  ])

  return <div ref={containerRef} data-testid="maplibre-preview-container" className="w-full h-full" />
}
