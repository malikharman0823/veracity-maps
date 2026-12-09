import React, { useEffect, useRef } from "react"
import { initializeMapplsComposite } from "../../lib/baselayers/mapplsComposite"

export default function MapplsRenderer({
  config,
  onStatusChange,
  initializer = initializeMapplsComposite,
}) {
  const containerRef = useRef(null)

  useEffect(() => {
    if (!config || !containerRef.current) return undefined

    let cancelled = false
    let instance = null
    onStatusChange?.({ status: "loading", error: "" })

    initializer(containerRef.current, {
      center: config.center,
      zoom: config.zoom,
      includeWMS: Boolean(config.includeWMS),
      wmsTileUrl: config.wmsTileUrl || "",
    })
      .then((res) => {
        if (cancelled) {
          res?.destroy?.()
          return
        }
        instance = res
        if (config.includeWMS && res?.wmsStatus === "error") {
          onStatusChange?.({
            status: "partial",
            error: res.wmsError || "WMS overlay failed to load.",
          })
        } else {
          onStatusChange?.({ status: "ready", error: "" })
        }
      })
      .catch((err) => {
        if (cancelled) return
        onStatusChange?.({
          status: "error",
          error: err?.message || "Failed to initialize Mappls SDK preview.",
        })
      })

    return () => {
      cancelled = true
      if (instance) {
        try {
          instance.destroy?.()
        } catch {}
        instance = null
      }
    }
  }, [
    config?.baseLayerId,
    config?.includeWMS,
    config?.wmsTileUrl,
    config?.center?.lng,
    config?.center?.lat,
    config?.zoom,
    initializer,
  ])

  return <div ref={containerRef} data-testid="mappls-preview-container" className="w-full h-full" />
}
