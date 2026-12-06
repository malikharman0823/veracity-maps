import { useState } from 'react'
import { ArrowLeft, Globe, Layers, UploadCloud } from 'lucide-react'
import URLImportWorkflow from '../components/base-layer/URLImportWorkflow'
import RasterUploadWorkflow from '../components/base-layer/RasterUploadWorkflow'

export default function BaseLayerImporter() {
  const [mode, setMode] = useState(null) // null | 'url' | 'raster'

  return (
    <div className="min-h-screen bg-[#0b0d12] text-slate-100 flex flex-col">
      <header className="flex items-center justify-between border-b border-[#262b36] bg-[#12151c] px-6 py-3.5">
        <div className="flex items-center gap-3">
          <div className="flex h-8 w-8 items-center justify-center rounded-md bg-blue-600/20 text-blue-400 border border-blue-500/30">
            <Layers className="h-4 w-4" />
          </div>
          <div>
            <div className="text-xs font-bold tracking-wider text-slate-400">VERACITY MAPS</div>
            <h1 className="text-sm font-semibold text-white">Base Layer Importer</h1>
          </div>
        </div>

        {mode && (
          <button
            type="button"
            onClick={() => setMode(null)}
            className="flex items-center gap-1.5 rounded-md border border-[#2e3442] bg-[#181c24] px-3 py-1.5 text-xs font-medium text-slate-300 hover:bg-[#222834] cursor-pointer"
          >
            <ArrowLeft className="h-3.5 w-3.5" />
            Change Source
          </button>
        )}
      </header>

      {!mode && (
        <main className="mx-auto flex w-full max-w-4xl flex-1 flex-col justify-center px-6 py-12">
          <div className="mb-8">
            <h2 className="text-2xl font-semibold text-white">Import a base layer</h2>
            <p className="mt-1.5 text-sm text-slate-400">
              Import tile services and raster files, georeference them and export offline base layers.
            </p>
          </div>

          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <button
              type="button"
              onClick={() => setMode('url')}
              className="group flex flex-col items-start rounded-lg border border-[#262b36] bg-[#12151c] p-6 text-left transition-colors hover:border-blue-500/60 hover:bg-[#161a24] cursor-pointer"
            >
              <div className="mb-4 flex h-10 w-10 items-center justify-center rounded-md bg-blue-600/15 text-blue-400 border border-blue-500/30">
                <Globe className="h-5 w-5" />
              </div>
              <div className="text-base font-semibold text-white">Import from URL</div>
              <div className="mt-1 text-xs font-mono text-slate-400">XYZ / TMS / WMTS · API Key / OAuth2</div>
              <p className="mt-3 text-xs text-slate-400 leading-relaxed">
                Analyze tile endpoints, configure authentication, test access, and export offline{' '}
                <code>.zip</code> packages.
              </p>
            </button>

            <button
              type="button"
              onClick={() => setMode('raster')}
              className="group flex flex-col items-start rounded-lg border border-[#262b36] bg-[#12151c] p-6 text-left transition-colors hover:border-emerald-500/60 hover:bg-[#161a24] cursor-pointer"
            >
              <div className="mb-4 flex h-10 w-10 items-center justify-center rounded-md bg-emerald-600/15 text-emerald-400 border border-emerald-500/30">
                <UploadCloud className="h-5 w-5" />
              </div>
              <div className="text-base font-semibold text-white">Upload Raster File</div>
              <div className="mt-1 text-xs font-mono text-slate-400">PNG · JPG · JPEG · PDF · GeoTIFF</div>
              <p className="mt-3 text-xs text-slate-400 leading-relaxed">
                Inspect files, georeference manually with Ground Control Points on MapLibre, and generate{' '}
                <code>.zip</code> tile packages via GDAL.
              </p>
            </button>
          </div>
        </main>
      )}

      {mode === 'url' && <URLImportWorkflow onBackHome={() => setMode(null)} />}
      {mode === 'raster' && <RasterUploadWorkflow onBackHome={() => setMode(null)} />}
    </div>
  )
}
