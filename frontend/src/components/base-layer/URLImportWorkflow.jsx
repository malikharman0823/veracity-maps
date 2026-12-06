import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, CheckCircle2, FileJson, Loader2, ShieldCheck, XCircle } from 'lucide-react'
import {
  analyzeTileURL,
  cancelJob,
  extractErrorMessage,
  getJobProgress,
  startExportJob,
  testTileURL,
} from '../../services/api'
import WorkflowStepper from './WorkflowStepper'
import ExportResultPanel from './ExportResultPanel'
import { calculateTileBreakdown } from '../../utils/tileMath'

const STEPS = ['Input', 'Analyze', 'Authenticate', 'Configure', 'Export']

export default function URLImportWorkflow({ onBackHome }) {
  const [stepIndex, setStepIndex] = useState(0)
  const [urlTemplate, setUrlTemplate] = useState('')
  const [analysis, setAnalysis] = useState(null)
  const [analyzing, setAnalyzing] = useState(false)

  const [credsText, setCredsText] = useState('')
  const [credsError, setCredsError] = useState('')
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState(null)

  const [name, setName] = useState('Custom URL Base Layer')
  const [layerId, setLayerId] = useState('custom_url_layer')
  const [west, setWest] = useState('75.70')
  const [south, setSouth] = useState('23.10')
  const [east, setEast] = useState('75.90')
  const [north, setNorth] = useState('23.30')
  const [minZoom, setMinZoom] = useState(10)
  const [maxZoom, setMaxZoom] = useState(12)
  const [workers, setWorkers] = useState(8)
  const [attribution, setAttribution] = useState('')

  const [job, setJob] = useState(null)
  const [error, setError] = useState('')
  const pollRef = useRef(null)

  useEffect(() => {
    return () => {
      if (pollRef.current) clearInterval(pollRef.current)
    }
  }, [])

  const tileBreakdown = useMemo(
    () => calculateTileBreakdown([west, south, east, north], Number(minZoom), Number(maxZoom)),
    [west, south, east, north, minZoom, maxZoom],
  )
  const estimatedTiles = tileBreakdown.total

  const parsedCredentials = () => {
    if (!credsText.trim()) return null
    try {
      const parsed = JSON.parse(credsText)
      setCredsError('')
      return parsed
    } catch (e) {
      setCredsError(`Invalid JSON: ${e.message}`)
      return undefined
    }
  }

  const handleAnalyze = async () => {
    setError('')
    setTestResult(null)
    setAnalyzing(true)
    try {
      const res = await analyzeTileURL(urlTemplate)
      setAnalysis(res)
      setStepIndex(res.auth_required ? 2 : 1)
    } catch (err) {
      setError(extractErrorMessage(err))
    } finally {
      setAnalyzing(false)
    }
  }

  const handleTestConnection = async () => {
    setError('')
    setTestResult(null)
    const creds = parsedCredentials()
    if (creds === undefined) return

    setTesting(true)
    try {
      const data = await testTileURL(analysis?.normalized_url || urlTemplate, creds)
      setTestResult({ ok: true, result: data.result })
    } catch (err) {
      setTestResult({ ok: false, message: extractErrorMessage(err) })
    } finally {
      setTesting(false)
    }
  }

  const handleCredsFile = async (e) => {
    const file = e.target.files?.[0]
    if (!file) return
    const text = await file.text()
    setCredsText(text)
    setCredsError('')
  }

  const handleStartExport = async () => {
    setError('')
    const creds = parsedCredentials()
    if (creds === undefined) return

    try {
      const res = await startExportJob({
        input_type: 'url',
        name,
        id: layerId,
        attribution,
        url_template: analysis?.normalized_url || urlTemplate,
        source_type: analysis?.tile_scheme === 'TMS' ? 'tms' : 'xyz',
        bounds: [Number(west), Number(south), Number(east), Number(north)],
        min_zoom: Number(minZoom),
        max_zoom: Number(maxZoom),
        workers: Number(workers),
        credentials: creds || undefined,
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

      <div className="mx-auto max-w-4xl px-4 pb-8 space-y-4">
        {error && (
          <div className="rounded-md border border-rose-500/40 bg-rose-950/40 px-4 py-2.5 text-xs text-rose-200">
            {error}
          </div>
        )}

        {/* Step 0: URL Input */}
        {stepIndex === 0 && (
          <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 space-y-4">
            <div>
              <h2 className="text-base font-semibold text-white">Enter Tile Service URL</h2>
              <p className="text-xs text-slate-400 mt-1">
                Provide an XYZ or TMS tile template containing <code>{'{z}'}</code>, <code>{'{x}'}</code>, and{' '}
                <code>{'{y}'}</code> (or <code>{'{-y}'}</code>) placeholders.
              </p>
            </div>

            <input
              type="url"
              value={urlTemplate}
              onChange={(e) => setUrlTemplate(e.target.value)}
              placeholder="https://tile.openstreetmap.org/{z}/{x}/{y}.png"
              className="w-full rounded-md border border-[#2e3442] bg-[#0b0d12] px-3 py-2.5 font-mono text-xs text-slate-100 focus:border-blue-500 focus:outline-none"
            />

            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setUrlTemplate('https://tile.openstreetmap.org/{z}/{x}/{y}.png')}
                  className="rounded border border-[#2e3442] bg-[#181c24] px-3 py-1.5 text-xs text-slate-300 hover:bg-[#222834] cursor-pointer"
                >
                  Use Example URL
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setUrlTemplate('')
                    setAnalysis(null)
                    setError('')
                  }}
                  className="rounded border border-[#2e3442] bg-[#181c24] px-3 py-1.5 text-xs text-slate-300 hover:bg-[#222834] cursor-pointer"
                >
                  Clear
                </button>
              </div>
              <button
                type="button"
                disabled={!urlTemplate.trim() || analyzing}
                onClick={handleAnalyze}
                className="flex items-center gap-2 rounded-md bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-50 cursor-pointer"
              >
                {analyzing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                Analyze URL
              </button>
            </div>
          </div>
        )}

        {/* Step 1 & 2: Analysis & Authentication + Connection Test */}
        {(stepIndex === 1 || stepIndex === 2) && analysis && (
          <div className="space-y-4">
            <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 space-y-3">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold text-white">URL Analysis</h2>
                <span
                  className={`rounded px-2 py-0.5 text-[11px] font-medium ${
                    analysis.auth_required
                      ? 'bg-amber-500/20 text-amber-300'
                      : 'bg-emerald-500/20 text-emerald-300'
                  }`}
                >
                  {analysis.auth_required ? `Auth Required (${analysis.auth_type})` : 'Public Endpoint'}
                </span>
              </div>
              <div className="grid grid-cols-2 gap-3 text-xs sm:grid-cols-4 border-t border-[#262b36] pt-3">
                <div>
                  <div className="text-slate-400">Provider</div>
                  <div className="font-medium text-slate-100">{analysis.provider}</div>
                </div>
                <div>
                  <div className="text-slate-400">Tile Scheme</div>
                  <div className="font-mono text-slate-100">{analysis.tile_scheme}</div>
                </div>
                <div>
                  <div className="text-slate-400">Format</div>
                  <div className="font-mono text-slate-100">{analysis.image_format}</div>
                </div>
                <div>
                  <div className="text-slate-400">Probe Status</div>
                  <div className="font-mono text-slate-100">{analysis.probe_status || 'N/A'}</div>
                </div>
              </div>
              {analysis.probe_error && (
                <div className="rounded bg-[#181c24] px-3 py-2 text-xs text-amber-300">{analysis.probe_error}</div>
              )}
            </div>

            <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 space-y-3">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <ShieldCheck className="h-4 w-4 text-blue-400" />
                  <h3 className="text-sm font-semibold text-white">
                    {analysis.auth_required ? 'Credentials Configuration' : 'Optional Credentials & Connection Test'}
                  </h3>
                </div>
                <label className="flex items-center gap-1.5 rounded border border-[#2e3442] bg-[#181c24] px-2.5 py-1 text-xs text-slate-300 hover:bg-[#222834] cursor-pointer">
                  <FileJson className="h-3.5 w-3.5" />
                  Load JSON File
                  <input type="file" accept=".json,application/json" onChange={handleCredsFile} className="hidden" />
                </label>
              </div>

              <textarea
                rows={6}
                value={credsText}
                onChange={(e) => {
                  setCredsText(e.target.value)
                  setCredsError('')
                }}
                placeholder='Optional JSON credentials (e.g. {"provider":"custom","authentication":{"type":"api_key","api_key":"..."}})'
                className="w-full rounded-md border border-[#2e3442] bg-[#0b0d12] p-3 font-mono text-xs text-slate-100 focus:border-blue-500 focus:outline-none"
              />
              {credsError && <div className="text-xs text-rose-400">{credsError}</div>}

              <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                <button
                  type="button"
                  disabled={testing}
                  onClick={handleTestConnection}
                  className="flex items-center gap-2 rounded-md border border-blue-500/40 bg-blue-600/20 px-4 py-2 text-xs font-semibold text-blue-300 hover:bg-blue-600/30 cursor-pointer"
                >
                  {testing && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  Test Connection
                </button>

                <button
                  type="button"
                  disabled={!testResult?.ok}
                  onClick={() => setStepIndex(3)}
                  className="rounded-md bg-blue-600 px-4 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-40 cursor-pointer"
                >
                  Configure Export →
                </button>
              </div>

              {testResult && (
                <div
                  className={`flex items-center gap-2 rounded-md border px-3 py-2 text-xs ${
                    testResult.ok
                      ? 'border-emerald-500/40 bg-emerald-950/30 text-emerald-300'
                      : 'border-rose-500/40 bg-rose-950/30 text-rose-300'
                  }`}
                >
                  {testResult.ok ? <CheckCircle2 className="h-4 w-4" /> : <XCircle className="h-4 w-4" />}
                  <span>
                    {testResult.ok
                      ? `Connection verified: HTTP ${testResult.result.StatusCode}, valid ${testResult.result.ImageFormat} (${testResult.result.Width || 256}×${testResult.result.Height || 256})`
                      : testResult.message}
                  </span>
                </div>
              )}
            </div>
          </div>
        )}

        {/* Step 3: Export Configuration */}
        {stepIndex === 3 && (
          <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-5 space-y-4">
            <h2 className="text-base font-semibold text-white">Configure Tile Export</h2>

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
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              {[
                ['West (Min Lon)', west, setWest],
                ['South (Min Lat)', south, setSouth],
                ['East (Max Lon)', east, setEast],
                ['North (Max Lat)', north, setNorth],
              ].map(([label, val, setter]) => (
                <div key={label}>
                  <label className="block text-xs text-slate-400 mb-1">{label}</label>
                  <input
                    type="number"
                    step="any"
                    value={val}
                    onChange={(e) => setter(e.target.value)}
                    className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                  />
                </div>
              ))}
            </div>

            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div>
                <label className="block text-xs text-slate-400 mb-1">Min Zoom</label>
                <input
                  type="number"
                  min={0}
                  max={21}
                  value={minZoom}
                  onChange={(e) => setMinZoom(Number(e.target.value))}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Max Zoom</label>
                <input
                  type="number"
                  min={0}
                  max={21}
                  value={maxZoom}
                  onChange={(e) => setMaxZoom(Number(e.target.value))}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Workers (1–16)</label>
                <input
                  type="number"
                  min={1}
                  max={16}
                  value={workers}
                  onChange={(e) => setWorkers(Number(e.target.value))}
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 font-mono text-xs text-slate-100"
                />
              </div>
              <div>
                <label className="block text-xs text-slate-400 mb-1">Attribution</label>
                <input
                  value={attribution}
                  onChange={(e) => setAttribution(e.target.value)}
                  placeholder="© Provider"
                  className="w-full rounded border border-[#2e3442] bg-[#0b0d12] px-3 py-2 text-xs text-slate-100"
                />
              </div>
            </div>

            <div className="space-y-2 rounded-md border border-[#262b36] bg-[#0b0d12] px-4 py-3 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <span>
                  Total tiles:{' '}
                  <strong className="font-mono text-white">
                    {estimatedTiles.toLocaleString()} tiles in zoom {minZoom}–{maxZoom}
                  </strong>
                </span>
                {estimatedTiles > 50000 && (
                  <span className="flex items-center gap-1.5 text-amber-400">
                    <AlertTriangle className="h-4 w-4" />
                    Large tile count may take several minutes.
                  </span>
                )}
              </div>
              {tileBreakdown.perZoom.length > 0 && (
                <div className="flex flex-wrap gap-1.5 pt-1">
                  {tileBreakdown.perZoom.map((z) => (
                    <span key={z.zoom} className="rounded bg-[#181c24] px-2 py-0.5 font-mono text-[11px] text-slate-300">
                      z{z.zoom}: {z.count.toLocaleString()}
                    </span>
                  ))}
                </div>
              )}
            </div>

            <div className="flex justify-end">
              <button
                type="button"
                disabled={estimatedTiles === 0}
                onClick={handleStartExport}
                className="rounded-md bg-blue-600 px-5 py-2 text-xs font-semibold text-white hover:bg-blue-500 disabled:opacity-40 cursor-pointer"
              >
                Start Export to .zip
              </button>
            </div>
          </div>
        )}

        {/* Step 4: Progress */}
        {stepIndex === 4 && job && job.status !== 'completed' && (
          <div className="rounded-lg border border-[#262b36] bg-[#12151c] p-6 space-y-4">
            <div className="flex items-center justify-between">
              <div>
                <h2 className="text-base font-semibold text-white">Exporting .zip</h2>
                <p className="text-xs text-slate-400 mt-0.5">
                  Stage: <span className="font-mono text-slate-200">{job.stage}</span>
                </p>
              </div>
              {job.status === 'running' && (
                <button
                  type="button"
                  onClick={handleCancelJob}
                  className="rounded border border-rose-500/40 bg-rose-950/40 px-3 py-1.5 text-xs font-medium text-rose-300 hover:bg-rose-900/50 cursor-pointer"
                >
                  Cancel Export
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
              <span>
                {job.done} / {job.total || '?'} tiles
              </span>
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
