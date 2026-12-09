import React, { useMemo } from "react"
import { API_URL } from "../../api"
import { normalizeBaseLayerConfig, validateProviderConfig } from "../../lib/baselayers/baseLayerProvider"
import MapplsRenderer from "./MapplsRenderer"
import MapLibreRenderer from "./MapLibreRenderer"

export default function BaseLayerRenderer({
  layer,
  onStatusChange,
  mapplsInitializer,
  maplibreFactory,
}) {
  const config = useMemo(() => normalizeBaseLayerConfig(layer, { apiUrl: API_URL }), [layer])
  const validation = useMemo(() => validateProviderConfig(config), [config])

  if (!config) return null

  if (!validation.valid) {
    return (
      <div
        data-testid="provider-error-state"
        className="w-full h-full flex items-center justify-center px-4 text-center text-xs text-amber-300 bg-[#111317]"
      >
        {validation.error}
      </div>
    )
  }

  if (config.renderer === "mappls") {
    return (
      <MapplsRenderer
        key={`mappls:${config.baseLayerId}`}
        config={config}
        onStatusChange={onStatusChange}
        initializer={mapplsInitializer}
      />
    )
  }

  return (
    <MapLibreRenderer
      key={`maplibre:${config.baseLayerId}:${config.tileUrl || config.styleUrl || config.imageUrl || config.geojsonUrl}`}
      config={config}
      onStatusChange={onStatusChange}
      createMap={maplibreFactory}
    />
  )
}
