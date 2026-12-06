import { useEffect, useRef } from 'react'
import maplibregl from '../../utils/maplibre'
import { ArrowLeft, CheckCircle2, Download, RotateCcw } from 'lucide-react'
import { getExportDownloadURL, getExportTileTemplateURL } from '../../services/api'

function formatBytes(bytes) {
  if (!bytes) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let val = bytes
  let i = 0
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024
    i++
  }
  return `${val.toFixed(i === 0 ? 0 : 2)} ${units[i]}`
}

export default function ExportResultPanel({ job, onBack, onReset }) {
  const mapContainerRef = useRef(null)
  const mapRef = useRef(null)

  useEffect(() => {
    if (!mapContainerRef.current || !job?.id) return

    const bounds = Array.isArray(job.bounds) && job.bounds.length === 4 ? job.bounds : [-180, -85, 180, 85]
    const center = [(bounds[0] + bounds[2]) / 2, (bounds[1] + bounds[3]) / 2]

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
          exported: {
            type: 'raster',
            tiles: [getExportTileTemplateURL(job.id)],
            tileSize: 256,
            minzoom: job.min_zoom,
            maxzoom: job.max_zoom,
            bounds,
          },
        },
        layers: [
          { id: 'osm-base', type: 'raster', source: 'osm', paint: { 'raster-opacity': 0.45 } },
          { id: 'exported-layer', type: 'raster', source: 'exported' },
        ],
      },
      center,
      zoom: Math.max(job.min_zoom || 2, 2),
    })

    map.addControl(new maplibregl.NavigationControl(), 'top-right')
    map.on('load', () => {
      map.fitBounds(
        [
          [bounds[0], bounds[1]],
          [bounds[2], bounds[3]],
        ],
        { padding: 32, duration: 0 },
      )
    })

    mapRef.current = map
    return () => {
      map.remove()
      mapRef.current = null
    }
  }, [job])

  if (!job) return null

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
      <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 lg:col-span-4 flex flex-col justify-between gap-4">
        <div className="space-y-4">
          <div className="flex items-center gap-2 text-emerald-400">
            <CheckCircle2 className="h-5 w-5" />
            <h2 className="text-base font-semibold text-white">Export Completed</h2>
          </div>

          <dl className="grid grid-cols-2 gap-x-3 gap-y-2.5 text-xs border-t border-[#262b36] pt-4">
            <dt className="text-slate-400">Base Layer Name</dt>
            <dd className="text-right font-medium text-slate-100">{job.layer_name}</dd>

            <dt className="text-slate-400">Base Layer ID</dt>
            <dd className="text-right font-mono text-slate-200">{job.layer_id}</dd>

            <dt className="text-slate-400">Input Type</dt>
            <dd className="text-right uppercase text-slate-200">{job.input_type}</dd>

            <dt className="text-slate-400">CRS</dt>
            <dd className="text-right font-mono text-slate-200">{job.crs}</dd>

            <dt className="text-slate-400">Zoom Range</dt>
            <dd className="text-right font-mono text-slate-200">
              {job.min_zoom} – {job.max_zoom}
            </dd>

            <dt className="text-slate-400">Total Tiles</dt>
            <dd className="text-right font-mono text-slate-200">
              {Number(job.done || 0).toLocaleString()} tiles (zoom {job.min_zoom}–{job.max_zoom})
            </dd>

            <dt className="text-slate-400">Failed Tiles</dt>
            <dd className="text-right font-mono text-slate-200">{job.failed_tiles || 0}</dd>

            <dt className="text-slate-400">Archive Size</dt>
            <dd className="text-right font-mono text-slate-200">{formatBytes(job.file_size)}</dd>

            <dt className="text-slate-400 col-span-2">Geographic Bounds</dt>
            <dd className="col-span-2 rounded bg-[#0b0d12] px-2.5 py-1.5 font-mono text-[11px] text-slate-300">
              {Array.isArray(job.bounds) ? job.bounds.map((v) => v.toFixed(5)).join(', ') : 'N/A'}
            </dd>
          </dl>
        </div>

        <div className="space-y-2 border-t border-[#262b36] pt-4">
          <a
            href={getExportDownloadURL(job.id)}
            download={`${job.layer_id}.zip`}
            className="flex w-full items-center justify-center gap-2 rounded-md bg-blue-600 px-4 py-2.5 text-sm font-semibold text-white hover:bg-blue-500 transition-colors"
          >
            <Download className="h-4 w-4" />
            Download .zip
          </a>
          {onBack && (
            <button
              type="button"
              onClick={onBack}
              className="flex w-full items-center justify-center gap-2 rounded-md border border-[#2e3442] bg-[#181c24] px-4 py-2 text-xs font-medium text-slate-200 hover:bg-[#202632] transition-colors cursor-pointer"
            >
              <ArrowLeft className="h-3.5 w-3.5" />
              Back & Edit Settings
            </button>
          )}
          <button
            type="button"
            onClick={onReset}
            className="flex w-full items-center justify-center gap-2 rounded-md border border-[#2e3442] bg-[#181c24] px-4 py-2 text-xs font-medium text-slate-300 hover:bg-[#202632] transition-colors cursor-pointer"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            Import Another Base Layer
          </button>
        </div>
      </div>

      <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-3 lg:col-span-8 flex flex-col">
        <div className="mb-2 flex items-center justify-between px-1">
          <span className="text-xs font-medium text-slate-300">
            Offline Base Layer Preview (Served from generated <code className="text-blue-400">.zip</code>)
          </span>
          <span className="text-[11px] font-mono text-slate-500">EPSG:3857 · XYZ PNG</span>
        </div>
        <div ref={mapContainerRef} className="h-[460px] w-full rounded-md border border-[#262b36] overflow-hidden" />
      </div>
    </div>
  )
}
