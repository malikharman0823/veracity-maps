import { useEffect, useMemo, useRef, useState } from 'react'
import { FileImage, Loader2, UploadCloud } from 'lucide-react'
import {
  cancelJob,
  extractErrorMessage,
  getJobProgress,
  selectPDFPage,
  startExportJob,
  uploadRasterFile,
} from '../../services/api'
import WorkflowStepper from './WorkflowStepper'
import GeoreferencingWorkspace from './GeoreferencingWorkspace'
import ExportResultPanel from './ExportResultPanel'
import { calculateTileBreakdown } from '../../utils/tileMath'

const STEPS = ['Upload', 'Inspect', 'Georeference', 'Configure & Export', 'Result']

export default function RasterUploadWorkflow({ onBackHome }) {
  const [stepIndex, setStepIndex] = useState(0)
  const [dragging, setDragging] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [uploadPct, setUploadPct] = useState(0)

  const [fileRecord, setFileRecord] = useState(null)
  const [previewUrl, setPreviewUrl] = useState('')
  const [selectedPage, setSelectedPage] = useState(1)
  const [georefResult, setGeorefResult] = useState(null)

  const [name, setName] = useState('Raster Base Layer')
  const [layerId, setLayerId] = useState('raster_base_layer')
  const [minZoom, setMinZoom] = useState(12)
  const [maxZoom, setMaxZoom] = useState(16)
  const [attribution, setAttribution] = useState('')

  const [job, setJob] = useState(null)
  const [error, setError] = useState('')
  const pollRef = useRef(null)

  useEffect(() => {
    return () => {
      if (pollRef.current) clearInterval(pollRef.current)
    }
  }, [])

  const handleFileSelected = async (file) => {
    if (!file) return
    setError('')
    setUploading(true)
    setUploadPct(0)
    try {
      const data = await uploadRasterFile(file, setUploadPct)
      setFileRecord(data.file)
      setPreviewUrl(data.preview_url)
      setSelectedPage(data.file?.info?.selected_page || 1)
      setGeorefResult(data.file?.info?.is_georeferenced ? data.file.info : null)
      const base = file.name.replace(/\.[^.]+$/, '').replace(/[^a-zA-Z0-9_-]+/g, '_').toLowerCase() || 'raster_layer'
      setName(file.name.replace(/\.[^.]+$/, ''))
      setLayerId(base.slice(0, 64))
      setStepIndex(1)
    } catch (err) {
      setError(extractErrorMessage(err))
    } finally {
      setUploading(false)
    }
  }

  const handlePageChange = async (page) => {
    if (!fileRecord) return
    setError('')
    setSelectedPage(page)
    try {
      const data = await selectPDFPage(fileRecord.id, page)
      setFileRecord(data.file)
      setPreviewUrl(data.preview_url)
      setGeorefResult(null)
    } catch (err) {
      setError(extractErrorMessage(err))
    }
  }

  const activeBounds = georefResult?.bounds || fileRecord?.info?.bounds
  const tileBreakdown = useMemo(
    () => calculateTileBreakdown(activeBounds, Number(minZoom), Number(maxZoom)),
    [activeBounds, minZoom, maxZoom],
  )

  const handleStartExport = async () => {
    setError('')
    const bounds = georefResult?.bounds || fileRecord?.info?.bounds
    if (!Array.isArray(bounds) || bounds.length !== 4) {
      setError('Geographic bounds are missing; please georeference the raster first.')
      return
    }
    try {
      const res = await startExportJob({
        input_type: 'raster',
        file_id: fileRecord.id,
        name,
        id: layerId,
        attribution,
        bounds,
        min_zoom: Number(minZoom),
        max_zoom: Number(maxZoom),
      })
      setJob(res.job)
      setStepIndex(4)

      if (pollRef.current) clearInterval(pollRef.current)
      pollRef.current = setInterval(async () => {
        try {
          const updated = await getJobProgress(res.job_id)
          setJob(updated)
          if (updated.status === 'completed' || updated.status === 'failed' || updated.status === 'cancelled') {
            clearInterval(pollRef.current)
            pollRef.current = null
          }
        } catch {
          clearInterval(pollRef.current)
          pollRef.current = null
        }
      }, 600)
    } catch (err) {
      setError(extractErrorMessage(err))
    }
  }

  const handleCancelJob = async () => {
    if (!job?.id) return
    if (pollRef.current) {
      clearInterval(pollRef.current)
      pollRef.current = null
    }
    try {
      await cancelJob(job.id)
      setJob((prev) => (prev ? { ...prev, status: 'cancelled', stage: 'cancelled' } : prev))
    } catch (err) {
      setError(extractErrorMessage(err))
    }
  }

  if (stepIndex === 4 && job?.status === 'completed') {
    return (
      <div className="space-y-4">
        <WorkflowStepper steps={STEPS} activeIndex={4} onSelectStep={(idx) => setStepIndex(idx)} />
        <div className="p-4">
          <ExportResultPanel job={job} onBack={() => setStepIndex(3)} onReset={onBackHome} />
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-4">
      <WorkflowStepper
        steps={STEPS}
        activeIndex={stepIndex}
        onSelectStep={(idx) => {
          if (job?.status === 'running') return
          setStepIndex(idx)
        }}
      />

      <div className={stepIndex === 2 ? 'px-4 pb-8' : 'mx-auto max-w-4xl px-4 pb-8 space-y-4'}>
        {error && (
          <div className="mb-3 rounded-md border border-rose-500/40 bg-rose-950/40 px-4 py-2.5 text-xs text-rose-200">
            {error}
          </div>
        )}

        {/* Step 0: Upload */}
        {stepIndex === 0 && (
          <div
            onDragOver={(e) => {
              e.preventDefault()
              setDragging(true)
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault()
              setDragging(false)
              handleFileSelected(e.dataTransfer.files?.[0])
            }}
            className={`flex flex-col items-center justify-center rounded-lg border-2 border-dashed p-12 text-center transition-colors ${
              dragging ? 'border-blue-500 bg-blue-950/20' : 'border-[#2e3442] bg-[#12151c]'
            }`}
          >
            <UploadCloud className="h-10 w-10 text-blue-400 mb-3" />
            <h2 className="text-base font-semibold text-white">Upload Raster or PDF</h2>
            <p className="mt-1 text-xs text-slate-400">Drag and drop your file here, or browse from disk</p>
            <p className="mt-2 font-mono text-[11px] text-slate-500">PNG · JPG · JPEG · PDF · GeoTIFF</p>

            <label className="mt-5 rounded-md bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-500 cursor-pointer">
              {uploading ? `Uploading (${uploadPct}%)...` : 'Browse Files'}
              <input
                type="file"
                accept=".png,.jpg,.jpeg,.pdf,.tif,.tiff"
                disabled={uploading}
                onChange={(e) => handleFileSelected(e.target.files?.[0])}
                className="hidden"
              />
            </label>
          </div>
        )}

        {/* Step 1: Inspect & Georeferencing Decision */}
        {stepIndex === 1 && fileRecord && (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-12">
            <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 md:col-span-6 space-y-4">
              <div className="flex items-center gap-2">
                <FileImage className="h-4 w-4 text-blue-400" />
                <h2 className="text-sm font-semibold text-white">File Inspection</h2>
              </div>

              <dl className="grid grid-cols-2 gap-y-2 text-xs border-t border-[#262b36] pt-3">
                <dt className="text-slate-400">Filename</dt>
                <dd className="text-right font-medium text-slate-100 truncate">{fileRecord.original_name}</dd>

                <dt className="text-slate-400">Detected Format</dt>
                <dd className="text-right font-mono text-slate-100">{fileRecord.info.format}</dd>

                <dt className="text-slate-400">Dimensions</dt>
                <dd className="text-right font-mono text-slate-100">
                  {fileRecord.info.width} × {fileRecord.info.height} px
                </dd>

                <dt className="text-slate-400">Georeferenced</dt>
                <dd className="text-right font-medium">
                  {fileRecord.info.is_georeferenced ? (
                    <span className="text-emerald-400">Yes ({fileRecord.info.crs})</span>
                  ) : (
                    <span className="text-amber-400">No embedded CRS/bounds</span>
                  )}
                </dd>
              </dl>

              {fileRecord.info.format === 'PDF' && fileRecord.info.page_count > 1 && (
                <div className="border-t border-[#262b36] pt-3">
                  <label className="block text-xs text-slate-400 mb-1">
                    Select PDF Page (1 – {fileRecord.info.page_count})
                  </label>
                  <select
                    value={selectedPage}
                    onChange={(e) => handlePageChange(Number(e.target.value))}
                    className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 text-xs text-slate-100"
                  >
                    {Array.from({ length: fileRecord.info.page_count }, (_, i) => i + 1).map((p) => (
                      <option key={p} value={p}>
                        Page {p}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              <div className="border-t border-[#262b36] pt-4 space-y-2">
                <p className="text-xs font-medium text-slate-200">
                  Does this file already contain georeferencing information?
                </p>
                <div className="flex flex-col gap-2">
                  <button
                    type="button"
                    disabled={!fileRecord.info.is_georeferenced}
                    onClick={() => setStepIndex(2)}
                    className="w-full rounded-md border border-emerald-500/40 bg-emerald-950/30 px-3 py-2 text-xs font-semibold text-emerald-300 hover:bg-emerald-900/40 disabled:opacity-40 cursor-pointer"
                  >
                    Yes, use existing georeferencing
                  </button>
                  <button
                    type="button"
                    onClick={() => setStepIndex(2)}
                    className="w-full rounded-md bg-blue-600 px-3 py-2 text-xs font-semibold text-white hover:bg-blue-500 cursor-pointer"
                  >
                    No, georeference manually on MapLibre
                  </button>
                </div>
              </div>
            </div>

            <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-4 md:col-span-6 flex items-center justify-center">
              <img
                src={previewUrl}
                alt="Uploaded raster preview"
                className="max-h-80 w-full object-contain rounded border border-[#262b36] bg-[#0b0d12]"
              />
            </div>
          </div>
        )}

        {/* Step 2: Georeferencing Workspace */}
        {stepIndex === 2 && fileRecord && (
          <GeoreferencingWorkspace
            fileRecord={fileRecord}
            previewUrl={previewUrl}
            existingGeoref={fileRecord.info.is_georeferenced}
            onGeorefComplete={(res) => setGeorefResult(res)}
            onContinue={() => setStepIndex(3)}
          />
        )}

        {/* Step 3: Export Configuration */}
        {stepIndex === 3 && (
          <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 space-y-4">
            <h2 className="text-base font-semibold text-white">
              Would you like to export this raster as an offline base layer?
            </h2>

            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="block text-xs text-slate-400 mb-1">Base Layer Name</label>
                <input
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 text-xs text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Base Layer ID</label>
                <input
                  value={layerId}
                  onChange={(e) => setLayerId(e.target.value)}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Minimum Zoom</label>
                <input
                  type="number"
                  min={0}
                  max={20}
                  value={minZoom}
                  onChange={(e) => setMinZoom(Number(e.target.value))}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Maximum Zoom</label>
                <input
                  type="number"
                  min={0}
                  max={20}
                  value={maxZoom}
                  onChange={(e) => setMaxZoom(Number(e.target.value))}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                />
              </div>
            </div>

            <div>
              <label className="block text-xs text-slate-400 mb-1">Attribution</label>
              <input
                value={attribution}
                onChange={(e) => setAttribution(e.target.value)}
                placeholder="© Veracity Maps"
                className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 text-xs text-slate-100"
              />
            </div>

            <div className="space-y-2 rounded-md border border-[#262b36] bg-[#0b0d12] px-4 py-3 text-xs">
              <div>
                Total tiles in bounds:{' '}
                <strong className="font-mono text-white">
                  {tileBreakdown.total.toLocaleString()} tiles in zoom {minZoom}–{maxZoom}
                </strong>
              </div>
              {tileBreakdown.perZoom.length > 0 && (
                <div className="flex flex-wrap gap-1.5">
                  {tileBreakdown.perZoom.map((z) => (
                    <span key={z.zoom} className="rounded bg-[#181c24] px-2 py-0.5 font-mono text-[11px] text-slate-300">
                      z{z.zoom}: {z.count.toLocaleString()}
                    </span>
                  ))}
                </div>
              )}
            </div>

            <div className="flex justify-between pt-2">
              <button
                type="button"
                onClick={() => setStepIndex(2)}
                className="rounded border border-[#2e3442] bg-[#181c24] px-4 py-2 text-xs font-medium text-slate-300 hover:bg-[#222834] cursor-pointer"
              >
                ← Go Back
              </button>
              <button
                type="button"
                onClick={handleStartExport}
                className="rounded-md bg-blue-600 px-5 py-2 text-xs font-semibold text-white hover:bg-blue-500 cursor-pointer"
              >
                Export Base Layer (.zip)
              </button>
            </div>
          </div>
        )}

        {/* Step 4: Tile Generation Progress */}
        {stepIndex === 4 && job && job.status !== 'completed' && (
          <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-6 space-y-4">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                {job.status === 'running' && <Loader2 className="h-4 w-4 animate-spin text-blue-400" />}
                <h2 className="text-base font-semibold text-white">Generating Tiles & .zip</h2>
              </div>
              {job.status === 'running' && (
                <button
                  type="button"
                  onClick={handleCancelJob}
                  className="rounded border border-rose-500/40 bg-rose-950/40 px-3 py-1.5 text-xs font-medium text-rose-300 hover:bg-rose-900/50 cursor-pointer"
                >
                  Cancel
                </button>
              )}
            </div>

            <div className="h-2.5 w-full overflow-hidden rounded-full bg-[#0b0d12]">
              <div
                className="h-full bg-blue-600 transition-all duration-300"
                style={{ width: `${job.percent || 0}%` }}
              />
            </div>

            <div className="flex justify-between text-xs font-mono text-slate-400">
              <span>Stage: {job.stage}</span>
              <span>{job.percent || 0}%</span>
            </div>

            {job.status === 'failed' && (
              <div className="rounded border border-rose-500/40 bg-rose-950/40 px-3 py-2 text-xs text-rose-300">
                {job.error}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
