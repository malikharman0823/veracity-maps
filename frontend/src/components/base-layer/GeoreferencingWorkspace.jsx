import { useEffect, useRef, useState } from 'react'
import maplibregl from '../../utils/maplibre'
import { Crosshair, Eye, EyeOff, Loader2, MapPin, Plus, RotateCcw, Trash2 } from 'lucide-react'
import { applyGeoreference, extractErrorMessage } from '../../services/api'

export default function GeoreferencingWorkspace({
  fileRecord,
  previewUrl,
  existingGeoref,
  onGeorefComplete,
  onContinue,
}) {
  const [gcps, setGcps] = useState([
    { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 },
    { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 },
    { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 },
  ])
  const [activeIndex, setActiveIndex] = useState(0)
  const [pickMode, setPickMode] = useState('both') // 'pixel' | 'map' | 'both'
  const [method, setMethod] = useState('affine')
  const [targetCrs, setTargetCrs] = useState('EPSG:3857')
  const [opacity, setOpacity] = useState(0.75)
  const [showOverlay, setShowOverlay] = useState(true)
  const [georefPreviewUrl, setGeorefPreviewUrl] = useState(existingGeoref ? `${previewUrl}?georef=1` : '')
  const [georefBounds, setGeorefBounds] = useState(existingGeoref ? fileRecord?.info?.bounds : null)
  const [processing, setProcessing] = useState(false)
  const [error, setError] = useState('')
  const [cursorCoords, setCursorCoords] = useState(null)

  const imgRef = useRef(null)
  const mapContainerRef = useRef(null)
  const mapRef = useRef(null)
  const markersRef = useRef([])
  const activeIndexRef = useRef(activeIndex)
  useEffect(() => {
    activeIndexRef.current = activeIndex
  }, [activeIndex])

  useEffect(() => {
    if (!mapContainerRef.current) return

    const initialBounds =
      Array.isArray(georefBounds) && georefBounds.length === 4 ? georefBounds : null

    const map = new maplibregl.Map({
      container: mapContainerRef.current,
      style: {
        version: 8,
        sources: {
          osm: {
            type: 'raster',
            tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
            tileSize: 256,
            attribution: '© OpenStreetMap contributors',
          },
        },
        layers: [{ id: 'osm-base', type: 'raster', source: 'osm' }],
      },
      center: initialBounds
        ? [(initialBounds[0] + initialBounds[2]) / 2, (initialBounds[1] + initialBounds[3]) / 2]
        : [78.96, 20.59],
      zoom: initialBounds ? 8 : 3,
    })

    map.addControl(new maplibregl.NavigationControl(), 'top-right')

    map.on('mousemove', (e) => {
      setCursorCoords({ lon: e.lngLat.lng, lat: e.lngLat.lat })
    })

    map.on('click', (e) => {
      const idx = activeIndexRef.current
      setGcps((prev) =>
        prev.map((g, i) =>
          i === idx
            ? {
                ...g,
                lon: Number(e.lngLat.lng.toFixed(6)),
                lat: Number(e.lngLat.lat.toFixed(6)),
              }
            : g,
        ),
      )
    })

    mapRef.current = map
    return () => {
      markersRef.current.forEach((m) => m.remove())
      markersRef.current = []
      map.remove()
      mapRef.current = null
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Sync GCP markers on MapLibre
  useEffect(() => {
    const map = mapRef.current
    if (!map) return

    markersRef.current.forEach((m) => m.remove())
    markersRef.current = []

    gcps.forEach((g, idx) => {
      if (g.lon === 0 && g.lat === 0) return
      const el = document.createElement('div')
      el.className = `flex h-6 w-6 items-center justify-center rounded-full border-2 text-[11px] font-bold shadow cursor-pointer ${
        idx === activeIndex
          ? 'border-white bg-blue-600 text-white'
          : 'border-slate-900 bg-amber-400 text-slate-900'
      }`
      el.textContent = String(idx + 1)

      const marker = new maplibregl.Marker({ element: el, draggable: true })
        .setLngLat([g.lon, g.lat])
        .addTo(map)

      marker.on('dragend', () => {
        const ll = marker.getLngLat()
        setGcps((prev) =>
          prev.map((item, i) =>
            i === idx
              ? { ...item, lon: Number(ll.lng.toFixed(6)), lat: Number(ll.lat.toFixed(6)) }
              : item,
          ),
        )
      })
      markersRef.current.push(marker)
    })
  }, [gcps, activeIndex])

  // Sync georeferenced raster overlay on MapLibre
  useEffect(() => {
    const map = mapRef.current
    if (!map || !georefPreviewUrl || !Array.isArray(georefBounds) || georefBounds.length !== 4) return

    const [west, south, east, north] = georefBounds
    const coords = [
      [west, north],
      [east, north],
      [east, south],
      [west, south],
    ]

    const applyLayer = () => {
      if (map.getLayer('georef-overlay-layer')) map.removeLayer('georef-overlay-layer')
      if (map.getSource('georef-overlay')) map.removeSource('georef-overlay')

      map.addSource('georef-overlay', {
        type: 'image',
        url: georefPreviewUrl,
        coordinates: coords,
      })
      map.addLayer({
        id: 'georef-overlay-layer',
        type: 'raster',
        source: 'georef-overlay',
        paint: {
          'raster-opacity': showOverlay ? opacity : 0,
          'raster-fade-duration': 0,
        },
      })
      map.fitBounds(
        [
          [west, south],
          [east, north],
        ],
        { padding: 32, duration: 300 },
      )
    }

    if (map.isStyleLoaded()) {
      applyLayer()
    } else {
      map.once('load', applyLayer)
    }
  }, [georefPreviewUrl, georefBounds, showOverlay, opacity])

  const handleRasterClick = (e) => {
    if (!imgRef.current || pickMode === 'map') return
    const rect = imgRef.current.getBoundingClientRect()
    const naturalW = fileRecord?.info?.width || imgRef.current.naturalWidth
    const naturalH = fileRecord?.info?.height || imgRef.current.naturalHeight
    if (!rect.width || !rect.height || !naturalW || !naturalH) return

    const px = Math.round(((e.clientX - rect.left) / rect.width) * naturalW)
    const py = Math.round(((e.clientY - rect.top) / rect.height) * naturalH)

    setGcps((prev) =>
      prev.map((g, i) => (i === activeIndex ? { ...g, pixel_x: px, pixel_y: py } : g)),
    )
  }

  const handleApplyGeoreference = async () => {
    setError('')
    const minNeeded = method === 'polynomial_2' ? 6 : 3
    if (gcps.length < minNeeded) {
      setError(`${method} requires at least ${minNeeded} Ground Control Points.`)
      return
    }
    const unset = gcps.findIndex((g) => Number(g.lon) === 0 && Number(g.lat) === 0)
    if (unset !== -1) {
      setActiveIndex(unset)
      setError(`GCP ${unset + 1} has not been placed on the world map yet. Click on the map to set its Lon/Lat.`)
      return
    }
    setProcessing(true)
    try {
      const data = await applyGeoreference({
        fileId: fileRecord.id,
        gcps: gcps.map((g) => ({
          pixel_x: Number(g.pixel_x),
          pixel_y: Number(g.pixel_y),
          lon: Number(g.lon),
          lat: Number(g.lat),
        })),
        method,
        targetCrs,
      })
      setGeorefPreviewUrl(data.preview_url)
      setGeorefBounds(data.result.bounds)
      onGeorefComplete(data.result)
    } catch (err) {
      setError(extractErrorMessage(err))
    } finally {
      setProcessing(false)
    }
  }

  const addGcp = () => {
    setGcps((prev) => [...prev, { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 }])
    setActiveIndex(gcps.length)
  }

  const removeGcp = (idx) => {
    if (gcps.length <= 3) return
    setGcps((prev) => prev.filter((_, i) => i !== idx))
    setActiveIndex((prevIdx) => Math.max(0, Math.min(prevIdx, gcps.length - 2)))
  }

  const resetAll = () => {
    setGcps([
      { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 },
      { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 },
      { pixel_x: 0, pixel_y: 0, lon: 0, lat: 0 },
    ])
    setActiveIndex(0)
    setError('')
  }

  const naturalW = fileRecord?.info?.width || 1
  const naturalH = fileRecord?.info?.height || 1

  return (
    <div className="flex flex-col gap-3">
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[#262b36] bg-[#12151c] px-4 py-2.5">
        <div className="flex items-center gap-3">
          <h2 className="text-sm font-semibold text-white">Georeferencing Workspace</h2>
          <span className="text-xs text-slate-400">
            Click a row, pick a point on the raster image, then pick its location on the world map.
          </span>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={resetAll}
            className="flex items-center gap-1.5 rounded-md border border-[#2e3442] bg-[#181c24] px-3 py-1.5 text-xs font-medium text-slate-300 hover:bg-[#222834] cursor-pointer"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            Reset
          </button>
          <button
            type="button"
            disabled={processing}
            onClick={handleApplyGeoreference}
            className="flex items-center gap-1.5 rounded-md bg-blue-600 px-3 py-1.5 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50 cursor-pointer"
          >
            {processing ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Crosshair className="h-3.5 w-3.5" />}
            {processing ? 'Warping via GDAL...' : 'Apply Georeference'}
          </button>
          <button
            type="button"
            disabled={!georefBounds}
            onClick={onContinue}
            className="rounded-md bg-emerald-600 px-3.5 py-1.5 text-xs font-semibold text-white hover:bg-emerald-500 disabled:opacity-40 cursor-pointer"
          >
            Continue to Export →
          </button>
        </div>
      </div>

      {error && (
        <div className="rounded-md border border-rose-500/40 bg-rose-950/40 px-4 py-2.5 text-xs text-rose-200">
          {error}
        </div>
      )}

      <div className="grid grid-cols-1 gap-3 lg:grid-cols-10">
        {/* 20% Settings & Control Points Panel */}
        <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-3 lg:col-span-2 flex flex-col gap-3 min-w-0">
          <div className="flex items-center justify-between gap-1">
            <span className="text-[11px] font-semibold uppercase tracking-wide text-slate-300">
              GCPs ({gcps.length})
            </span>
            <button
              type="button"
              onClick={addGcp}
              className="flex items-center gap-1 rounded bg-[#1d2432] px-2 py-1 text-[11px] font-medium text-blue-400 hover:bg-[#252e40] cursor-pointer"
            >
              <Plus className="h-3 w-3" />
              Add
            </button>
          </div>

          <div className="max-h-72 overflow-y-auto overflow-x-auto rounded border border-[#262b36]">
            <table className="w-full text-left text-[10px]">
              <thead className="bg-[#181c24] text-slate-400 sticky top-0">
                <tr>
                  <th className="px-1.5 py-1">#</th>
                  <th className="px-1 py-1">Px X</th>
                  <th className="px-1 py-1">Px Y</th>
                  <th className="px-1 py-1">Lon</th>
                  <th className="px-1 py-1">Lat</th>
                  <th className="px-1 py-1"></th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#222733]">
                {gcps.map((g, idx) => (
                  <tr
                    key={idx}
                    onClick={() => setActiveIndex(idx)}
                    className={`cursor-pointer ${
                      idx === activeIndex ? 'bg-blue-600/20' : 'hover:bg-[#171b24]'
                    }`}
                  >
                    <td className="px-1.5 py-1 font-semibold text-slate-200 whitespace-nowrap">{idx + 1}</td>
                    {['pixel_x', 'pixel_y', 'lon', 'lat'].map((field) => (
                      <td key={field} className="px-0.5 py-1">
                        <input
                          type="number"
                          step="any"
                          value={g[field]}
                          onChange={(e) => {
                            const val = e.target.value
                            setGcps((prev) =>
                              prev.map((item, i) => (i === idx ? { ...item, [field]: val } : item)),
                            )
                          }}
                          className="w-12 rounded border border-[#2a303d] bg-[#0b0d12] px-1 py-0.5 font-mono text-[10px] text-slate-100 focus:border-blue-500 focus:outline-none"
                        />
                      </td>
                    ))}
                    <td className="px-1 py-1">
                      <button
                        type="button"
                        disabled={gcps.length <= 3}
                        onClick={(e) => {
                          e.stopPropagation()
                          removeGcp(idx)
                        }}
                        className="text-slate-500 hover:text-rose-400 disabled:opacity-30 cursor-pointer"
                        title="Delete GCP"
                      >
                        <Trash2 className="h-3 w-3" />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          {/* Transformation & CRS */}
          <div className="space-y-2 border-t border-[#262b36] pt-3">
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">Transformation</label>
              <select
                value={method}
                onChange={(e) => setMethod(e.target.value)}
                className="w-full rounded border border-[#2a303d] bg-[#0b0d12] px-2 py-1.5 text-xs text-slate-100"
              >
                <option value="affine">Affine (Order 1)</option>
                <option value="polynomial_1">Polynomial (Order 1)</option>
                <option value="polynomial_2">Polynomial (Order 2, ≥6 GCPs)</option>
                <option value="tps">Thin Plate Spline (TPS)</option>
              </select>
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">Target CRS</label>
              <select
                value={targetCrs}
                onChange={(e) => setTargetCrs(e.target.value)}
                className="w-full rounded border border-[#2a303d] bg-[#0b0d12] px-2 py-1.5 text-xs text-slate-100"
              >
                <option value="EPSG:3857">EPSG:3857 (Web Mercator)</option>
                <option value="EPSG:4326">EPSG:4326 (WGS84)</option>
              </select>
            </div>
            <div>
              <label className="block text-[11px] text-slate-400 mb-1">Click Mode</label>
              <select
                value={pickMode}
                onChange={(e) => setPickMode(e.target.value)}
                className="w-full rounded border border-[#2a303d] bg-[#0b0d12] px-2 py-1.5 text-xs text-slate-100"
              >
                <option value="both">Pick Both</option>
                <option value="pixel">Pixel Only</option>
                <option value="map">Map Only</option>
              </select>
            </div>
          </div>

          {/* Overlay Controls */}
          <div className="space-y-2 border-t border-[#262b36] pt-3">
            <div className="flex items-center justify-between text-[11px]">
              <span className="text-slate-400">Opacity ({Math.round(opacity * 100)}%)</span>
              <button
                type="button"
                onClick={() => setShowOverlay((v) => !v)}
                className="flex items-center gap-1 text-[11px] text-slate-300 hover:text-white cursor-pointer"
              >
                {showOverlay ? <Eye className="h-3.5 w-3.5" /> : <EyeOff className="h-3.5 w-3.5" />}
                {showOverlay ? 'Visible' : 'Hidden'}
              </button>
            </div>
            <input
              type="range"
              min="0"
              max="1"
              step="0.05"
              value={opacity}
              onChange={(e) => setOpacity(parseFloat(e.target.value))}
              className="w-full accent-blue-500"
            />
          </div>
        </div>

        {/* 40% Source Document / Raster Viewer */}
        <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-3 lg:col-span-4 flex flex-col min-w-0">
          <div className="mb-2 flex items-center justify-between text-xs text-slate-400">
            <span className="font-medium text-slate-300">
              Source Document ({naturalW}×{naturalH})
            </span>
            <span className="text-[11px] text-blue-400">Click to set GCP {activeIndex + 1} Pixel</span>
          </div>
          <div className="flex h-[600px] w-full items-center justify-center overflow-auto rounded-md border border-[#262b36] bg-[#0b0d12] p-2">
            <div className="relative inline-block">
              <img
                ref={imgRef}
                src={previewUrl}
                alt="Source raster"
                onClick={handleRasterClick}
                className="block max-h-[576px] max-w-full cursor-crosshair select-none"
              />
              {gcps.map((g, idx) => {
                if (!g.pixel_x && !g.pixel_y) return null
                const leftPct = Math.max(0, Math.min(100, (Number(g.pixel_x) / naturalW) * 100))
                const topPct = Math.max(0, Math.min(100, (Number(g.pixel_y) / naturalH) * 100))
                return (
                  <div
                    key={idx}
                    style={{ left: `${leftPct}%`, top: `${topPct}%` }}
                    className={`pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 flex h-5 w-5 items-center justify-center rounded-full border text-[10px] font-bold shadow ${
                      idx === activeIndex
                        ? 'border-white bg-blue-600 text-white'
                        : 'border-black bg-amber-400 text-black'
                    }`}
                  >
                    {idx + 1}
                  </div>
                )
              })}
            </div>
          </div>
        </div>

        {/* 40% MapLibre World Map */}
        <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-3 lg:col-span-4 flex flex-col min-w-0">
          <div className="mb-2 flex items-center justify-between text-xs text-slate-400">
            <span className="flex items-center gap-1.5">
              <MapPin className="h-3.5 w-3.5 text-blue-400" />
              World Map — Set GCP {activeIndex + 1} Lon/Lat
            </span>
            <span className="font-mono text-[11px] text-slate-300">
              {cursorCoords ? `${cursorCoords.lon.toFixed(5)}, ${cursorCoords.lat.toFixed(5)}` : 'Move cursor'}
            </span>
          </div>
          <div ref={mapContainerRef} className="h-[600px] w-full rounded-md border border-[#262b36] overflow-hidden" />
        </div>
      </div>
    </div>
  )
}
