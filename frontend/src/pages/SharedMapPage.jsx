import React, { useEffect, useRef, useState } from "react"
import { useParams, Link } from "react-router-dom"
import * as maplibregl from "maplibre-gl"
import { Download, HardDriveDownload, Trash2, Layers, ArrowLeft, WifiOff } from "lucide-react"
import { API_URL, BASEMAP_ATTRIBUTION, BASEMAP_TILE_URL, getSharedMapManifest } from "../api"
import {
  saveMapOffline,
  listOfflineMaps,
  removeOfflineMap,
  readCachedManifest,
  formatBytes,
} from "../lib/offlineCache"

export default function SharedMapPage() {
  const { id } = useParams()
  const mapContainerRef = useRef(null)
  const mapRef = useRef(null)
  const [manifest, setManifest] = useState(null)
  const [error, setError] = useState("")
  const [loading, setLoading] = useState(true)
  const [offlineRecord, setOfflineRecord] = useState(null)
  const [offlineProgress, setOfflineProgress] = useState(null)
  const [isOffline, setIsOffline] = useState(typeof navigator !== "undefined" ? !navigator.onLine : false)
  const [visibleOverlays, setVisibleOverlays] = useState({})

  useEffect(() => {
    const onOnline = () => setIsOffline(false)
    const onOffline = () => setIsOffline(true)
    window.addEventListener("online", onOnline)
    window.addEventListener("offline", onOffline)
    return () => {
      window.removeEventListener("online", onOnline)
      window.removeEventListener("offline", onOffline)
    }
  }, [])

  useEffect(() => {
    if (!id) return
    setLoading(true)
    Promise.all([
      getSharedMapManifest(id).catch(() => readCachedManifest(id, API_URL)),
      listOfflineMaps(),
    ])
      .then(([mf, cached]) => {
        if (!mf) {
          setError("Shared map not found or unavailable offline.")
          return
        }
        setManifest(mf)
        const vis = {}
        for (const ov of mf?.overlays || []) {
          vis[ov.layer_id] = ov.visible !== false
        }
        setVisibleOverlays(vis)
        setOfflineRecord((cached || []).find((c) => c.id === id) || null)
      })
      .catch(() => setError("Shared map not found or unavailable offline."))
      .finally(() => setLoading(false))
  }, [id])

  useEffect(() => {
    if (!manifest || !mapContainerRef.current || mapRef.current) return
    const b = Array.isArray(manifest.bounds) && manifest.bounds.length === 4 ? manifest.bounds : null
    const center = b ? [(b[0] + b[2]) / 2, (b[1] + b[3]) / 2] : [77.2, 28.6]
    const map = new maplibregl.Map({
      container: mapContainerRef.current,
      style: {
        version: 8,
        sources: {
          basemap: {
            type: "raster",
            tiles: [BASEMAP_TILE_URL],
            tileSize: 256,
            attribution: BASEMAP_ATTRIBUTION,
          },
        },
        layers: [{ id: "basemap", type: "raster", source: "basemap" }],
      },
      center,
      zoom: b ? 12 : 4,
    })
    map.addControl(new maplibregl.NavigationControl(), "top-right")
    map.on("load", async () => {
      if (b) {
        map.fitBounds([[b[0], b[1]], [b[2], b[3]]], { padding: 48, maxZoom: 16, duration: 0 })
      }
      for (const r of manifest.rasters || []) {
        try {
          if (r.tile_url_template) {
            const srcId = `shared-ras-tile-${r.dataset_id}`
            map.addSource(srcId, {
              type: "raster",
              tiles: [`${API_URL}/shared/${encodeURIComponent(id)}/${r.tile_url_template}`],
              tileSize: 256,
              bounds: Array.isArray(r.bounds) && r.bounds.length === 4 ? r.bounds : undefined,
            })
            map.addLayer({ id: srcId, type: "raster", source: srcId })
          } else if (r.resource_path) {
            const coords =
              Array.isArray(r.map_layer?.coordinates) && r.map_layer.coordinates.length === 4
                ? r.map_layer.coordinates
                : Array.isArray(r.bounds) && r.bounds.length === 4
                  ? [
                      [r.bounds[0], r.bounds[3]],
                      [r.bounds[2], r.bounds[3]],
                      [r.bounds[2], r.bounds[1]],
                      [r.bounds[0], r.bounds[1]],
                    ]
                  : null
            if (coords) {
              const srcId = `shared-ras-img-${r.dataset_id}`
              map.addSource(srcId, {
                type: "image",
                url: `${API_URL}/shared/${encodeURIComponent(id)}/${r.resource_path}`,
                coordinates: coords,
              })
              map.addLayer({ id: srcId, type: "raster", source: srcId })
            }
          }
        } catch {}
      }
      for (const ov of manifest.overlays || []) {
        try {
          const res = await fetch(`${API_URL}/shared/${encodeURIComponent(id)}/${ov.resource_path}`)
          if (!res.ok) continue
          const fc = await res.json()
          const srcId = `shared-ov-${ov.layer_id}`
          map.addSource(srcId, { type: "geojson", data: fc })
          map.addLayer({
            id: `${srcId}-fill`,
            type: "fill",
            source: srcId,
            filter: ["==", ["geometry-type"], "Polygon"],
            paint: { "fill-color": "#3ecf8e", "fill-opacity": 0.35 },
          })
          map.addLayer({
            id: `${srcId}-line`,
            type: "line",
            source: srcId,
            filter: ["any", ["==", ["geometry-type"], "LineString"], ["==", ["geometry-type"], "Polygon"]],
            paint: { "line-color": "#10b981", "line-width": 2 },
          })
          map.addLayer({
            id: `${srcId}-pt`,
            type: "circle",
            source: srcId,
            filter: ["==", ["geometry-type"], "Point"],
            paint: { "circle-radius": 6, "circle-color": "#3ecf8e", "circle-stroke-width": 2, "circle-stroke-color": "#ffffff" },
          })
        } catch {}
      }
      if (Array.isArray(manifest.icon_points) && manifest.icon_points.length > 0) {
        try {
          const iconFeatures = manifest.icon_points
            .filter((ip) => Number.isFinite(ip?.longitude) && Number.isFinite(ip?.latitude))
            .map((ip) => ({
              type: "Feature",
              geometry: { type: "Point", coordinates: [ip.longitude, ip.latitude] },
              properties: { name: ip.name || "Landmark", description: ip.description || "" },
            }))
          if (iconFeatures.length > 0) {
            map.addSource("shared-icon-points", {
              type: "geojson",
              data: { type: "FeatureCollection", features: iconFeatures },
            })
            map.addLayer({
              id: "shared-icon-points-circle",
              type: "circle",
              source: "shared-icon-points",
              paint: {
                "circle-radius": 7,
                "circle-color": "#f59e0b",
                "circle-stroke-width": 2,
                "circle-stroke-color": "#ffffff",
              },
            })
          }
        } catch {}
      }
    })
    mapRef.current = map
    return () => {
      map.remove()
      mapRef.current = null
    }
  }, [manifest, id])

  const toggleOverlay = (layerId) => {
    const next = !visibleOverlays[layerId]
    setVisibleOverlays((prev) => ({ ...prev, [layerId]: next }))
    const map = mapRef.current
    if (!map) return
    const vis = next ? "visible" : "none"
    for (const suffix of ["fill", "line", "pt"]) {
      const lid = `shared-ov-${layerId}-${suffix}`
      if (map.getLayer(lid)) map.setLayoutProperty(lid, "visibility", vis)
    }
  }

  const handleSaveOffline = async () => {
    setOfflineProgress({ percent: 0 })
    try {
      const rec = await saveMapOffline(id, manifest?.name, (p) => setOfflineProgress(p), API_URL)
      setOfflineRecord(rec)
    } catch (err) {
      setError(err?.message || "Failed caching map offline")
    } finally {
      setOfflineProgress(null)
    }
  }

  const handleRemoveOffline = async () => {
    await removeOfflineMap(id)
    setOfflineRecord(null)
  }

  return (
    <div className="flex flex-col h-screen bg-neutral-950 text-white">
      <header className="flex items-center justify-between px-4 py-2.5 border-b border-neutral-800 bg-neutral-900">
        <div className="flex items-center gap-3">
          <Link to="/" className="text-xs text-neutral-400 hover:text-white flex items-center gap-1">
            <ArrowLeft className="size-3.5" />
            <span>Workspace</span>
          </Link>
          <span className="text-sm font-semibold">{manifest?.name || "Shared Map"}</span>
          <span className="text-[11px] px-2 py-0.5 rounded bg-neutral-800 text-neutral-300">Read-Only</span>
          {isOffline && (
            <span className="text-[11px] px-2 py-0.5 rounded bg-amber-500/20 text-amber-300 flex items-center gap-1">
              <WifiOff className="size-3" /> Offline
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {offlineRecord ? (
            <button
              type="button"
              onClick={handleRemoveOffline}
              className="px-3 py-1.5 rounded bg-neutral-800 hover:bg-neutral-700 text-xs flex items-center gap-1.5 cursor-pointer"
            >
              <Trash2 className="size-3.5 text-red-400" />
              <span>Cached ({formatBytes(offlineRecord.size_bytes)}) — Remove</span>
            </button>
          ) : (
            <button
              type="button"
              onClick={handleSaveOffline}
              disabled={!manifest || Boolean(offlineProgress)}
              className="px-3 py-1.5 rounded bg-emerald-600 hover:bg-emerald-500 text-xs font-medium flex items-center gap-1.5 cursor-pointer disabled:opacity-50"
            >
              <HardDriveDownload className="size-3.5" />
              <span>{offlineProgress ? `Caching ${offlineProgress.percent}%` : "Save Offline"}</span>
            </button>
          )}
          <a
            href={`${API_URL}/shared/${encodeURIComponent(id)}/package.mtmap`}
            className="px-3 py-1.5 rounded bg-sky-600 hover:bg-sky-500 text-xs font-medium flex items-center gap-1.5"
          >
            <Download className="size-3.5" />
            <span>Download .mtmap</span>
          </a>
        </div>
      </header>

      {error ? (
        <div className="p-6 text-sm text-red-400">{error}</div>
      ) : loading ? (
        <div className="p-6 text-sm text-neutral-400">Loading shared map…</div>
      ) : (
        <div className="flex flex-1 min-h-0">
          <aside className="w-64 border-r border-neutral-800 bg-neutral-900 p-3 space-y-3 overflow-y-auto">
            <div className="flex items-center gap-1.5 text-xs font-semibold text-neutral-300">
              <Layers className="size-3.5" />
              <span>Overlays ({(manifest?.overlays || []).length})</span>
            </div>
            {(manifest?.overlays || []).map((ov) => (
              <label key={ov.layer_id} className="flex items-center gap-2 text-xs text-neutral-300 cursor-pointer">
                <input
                  type="checkbox"
                  checked={Boolean(visibleOverlays[ov.layer_id])}
                  onChange={() => toggleOverlay(ov.layer_id)}
                />
                <span className="truncate">{ov.name}</span>
              </label>
            ))}
            <div className="pt-3 border-t border-neutral-800 text-[11px] text-neutral-400 space-y-1">
              <div>CRS: {manifest?.crs || "EPSG:4326"}</div>
              <div>Rasters: {(manifest?.rasters || []).length}</div>
              <div>Buildings: {(manifest?.buildings || []).length}</div>
              <div>Icons: {(manifest?.icon_points || []).length}</div>
            </div>
          </aside>
          <div ref={mapContainerRef} className="flex-1" />
        </div>
      )}
    </div>
  )
}
