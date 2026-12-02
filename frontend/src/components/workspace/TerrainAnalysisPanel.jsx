import React, { useEffect, useMemo, useState } from "react"
import {
  Sparkles,
  Play,
  Loader2,
  AlertTriangle,
  CheckCircle2,
  Download,
  Mountain,
  Layers,
  Info,
} from "lucide-react"
import {
  getTerrainEngines,
  inspectTerrainLayer,
  recommendTerrainParameters,
  runTerrainHillshade,
  runTerrainContours,
  runTerrainSlope,
  runTerrainAspect,
  downloadTerrainJobOutput,
  getProcessingJob,
  readableApiError,
} from "../../api"

export default function TerrainAnalysisPanel({
  mode = "hillshade", // "hillshade" | "contours" | "slope" | "aspect"
  mapId,
  layers = [],
  datasets = [],
  onJobCompleted,
  notify,
}) {
  const isHillshade = mode === "hillshade"
  const isContours = mode === "contours"
  const isSlope = mode === "slope"
  const isAspect = mode === "aspect"
  const [slopeUnits, setSlopeUnits] = useState("degrees")
  const [engines, setEngines] = useState(null)

  // Unified Map Layer selection (PNG, JPG, JPEG, GeoTIFF from Map Layers panel)
  const selectableLayers = useMemo(() => {
    const out = []
    const seen = new Set()
    for (const d of datasets || []) {
      const dsId = d.dataset_id || d.id || ""
      if (!dsId || seen.has(dsId)) continue
      seen.add(dsId)
      out.push({
        key: dsId,
        datasetId: dsId,
        layerId: d.map_layer?.layer_id || "",
        name: d.name || d.dataset?.filename || dsId,
        isGeoreferenced: Boolean(d.bounds || d.map_layer || d.dataset?.georeference_status === "completed"),
      })
    }
    for (const l of layers || []) {
      if (l.layer_type !== "raster") continue
      const key = l.layer_id || l.dataset_id || ""
      if (!key || (l.dataset_id && seen.has(l.dataset_id)) || seen.has(key)) continue
      seen.add(key)
      if (l.dataset_id) seen.add(l.dataset_id)
      out.push({
        key,
        datasetId: l.dataset_id || "",
        layerId: l.layer_id || "",
        name: l.layer_name || key,
        isGeoreferenced: Boolean((Array.isArray(l.bounds) && l.bounds.length === 4) || l.metadata?.is_georeferenced),
      })
    }
    return out
  }, [datasets, layers])

  const [selectedKey, setSelectedKey] = useState("")
  const selectedLayer = useMemo(
    () => selectableLayers.find((x) => x.key === selectedKey) || null,
    [selectableLayers, selectedKey]
  )

  const [reconstructionMode, setReconstructionMode] = useState("auto") // auto | accurate | ai_assisted | multi_image
  const [elevationDatasetId, setElevationDatasetId] = useState("")
  const [refMinElev, setRefMinElev] = useState("")
  const [refMaxElev, setRefMaxElev] = useState("")
  const [engine, setEngine] = useState("gdal")

  // Inspection + AI recommendations
  const [inspecting, setInspecting] = useState(false)
  const [layerInspection, setLayerInspection] = useState(null)
  const [aiRec, setAiRec] = useState(null)
  const [inspectError, setInspectError] = useState("")

  // Hillshade parameters
  const [algorithm, setAlgorithm] = useState("horn")
  const [azimuth, setAzimuth] = useState(315)
  const [altitude, setAltitude] = useState(45)
  const [zFactor, setZFactor] = useState(1.0)
  const [scale, setScale] = useState(1.0)
  const [multidirectional, setMultidirectional] = useState(false)
  const [computeEdges, setComputeEdges] = useState(true)
  const [outputResolution, setOutputResolution] = useState("")
  const [brightness, setBrightness] = useState(0.0)
  const [contrast, setContrast] = useState(1.0)
  const [transparentNoData, setTransparentNoData] = useState(true)

  // Contour parameters
  const [interval, setInterval] = useState(5)
  const [baseContour, setBaseContour] = useState(0)
  const [minElevation, setMinElevation] = useState("")
  const [maxElevation, setMaxElevation] = useState("")
  const [indexInterval, setIndexInterval] = useState(25)
  const [smooth, setSmooth] = useState(false)
  const [outputFormat, setOutputFormat] = useState("gpkg")
  const [elevationField, setElevationField] = useState("elevation")

  const [outputName, setOutputName] = useState(
    isHillshade ? "Terrain Hillshade" : "Elevation Contours"
  )
  const [running, setRunning] = useState(false)
  const [completedJob, setCompletedJob] = useState(null)
  const [runError, setRunError] = useState("")

  useEffect(() => {
    getTerrainEngines()
      .then((res) => setEngines(res?.engines || null))
      .catch(() => undefined)
  }, [])

  useEffect(() => {
    setOutputName(isHillshade ? "Terrain Hillshade" : "Elevation Contours")
    setCompletedJob(null)
    setRunError("")
  }, [mode, isHillshade])

  useEffect(() => {
    if (!selectedKey && selectableLayers.length > 0) {
      setSelectedKey(selectableLayers[0].key)
    }
  }, [selectableLayers, selectedKey])

  const runInspection = async (applyAI = false) => {
    if (!selectedLayer) return
    setInspecting(true)
    setInspectError("")
    try {
      const insp = await inspectTerrainLayer({
        map_id: mapId,
        raster_dataset_id: selectedLayer.datasetId || undefined,
        layer_id: selectedLayer.layerId || undefined,
        elevation_dataset_id: elevationDatasetId || undefined,
      })
      setLayerInspection(insp)

      if (insp?.recommended_mode && reconstructionMode === "auto") {
        // Keep auto selected or show recommended
      }

      if (insp?.has_associated_elevation && selectedLayer.datasetId) {
        try {
          const recResp = await recommendTerrainParameters(selectedLayer.datasetId)
          setAiRec(recResp)
          if (applyAI && recResp?.recommendations) {
            const r = recResp.recommendations
            if (isHillshade && r.hillshade) {
              setAlgorithm(r.hillshade.algorithm || "horn")
              setAzimuth(r.hillshade.azimuth ?? 315)
              setAltitude(r.hillshade.altitude ?? 45)
              setZFactor(r.hillshade.z_factor ?? 1.0)
              setMultidirectional(Boolean(r.hillshade.multidirectional))
            } else if (!isHillshade && r.contours) {
              setInterval(r.contours.interval ?? 5)
              setIndexInterval(r.contours.index_interval ?? 25)
            }
            notify?.("Applied AI-recommended terrain parameters.")
          }
        } catch {}
      } else if (applyAI) {
        // Relative AI depth surface (0..100 units or refMin..refMax)
        if (!isHillshade) {
          setInterval(10)
          setIndexInterval(50)
        } else {
          setAzimuth(315)
          setAltitude(45)
          setMultidirectional(true)
          setAlgorithm("multidirectional")
        }
        notify?.("Applied AI relative-depth terrain settings (Depth Anything V2).")
      }
    } catch (err) {
      const msg = readableApiError(err, "Layer inspection failed")
      setInspectError(typeof msg === "string" ? msg : msg?.message || "Layer inspection failed")
    } finally {
      setInspecting(false)
    }
  }

  useEffect(() => {
    if (selectedLayer) {
      runInspection(false)
    }
  }, [selectedKey, elevationDatasetId])

  const handleGenerate = async () => {
    if (!selectedLayer) {
      notify?.("Select an existing image or DEM layer from Map Layers.", "error")
      return
    }
    setRunning(true)
    setRunError("")
    setCompletedJob(null)
    try {
      const basePayload = {
        map_id: mapId,
        raster_dataset_id: selectedLayer.datasetId || undefined,
        layer_id: selectedLayer.layerId || undefined,
        mode: reconstructionMode,
        elevation_dataset_id: elevationDatasetId || undefined,
        engine,
        output_name: outputName.trim() || (isHillshade ? "Terrain Hillshade" : `Contours (${interval})`),
        sync: true,
      }
      if (refMinElev !== "" && refMaxElev !== "") {
        basePayload.reference_min_elevation = Number(refMinElev)
        basePayload.reference_max_elevation = Number(refMaxElev)
      }

      let job
      if (isHillshade) {
        job = await runTerrainHillshade({
          ...basePayload,
          algorithm: multidirectional ? "multidirectional" : algorithm,
          azimuth: Number(azimuth),
          altitude: Number(altitude),
          z_factor: Number(zFactor) || 1.0,
          scale: Number(scale) || 1.0,
          multidirectional,
          compute_edges: computeEdges,
          output_resolution: outputResolution ? Number(outputResolution) : 0,
          brightness: Number(brightness) || 0,
          contrast: Number(contrast) || 1.0,
          transparent_nodata: transparentNoData,
        })
      } else if (isSlope) {
        job = await runTerrainSlope({
          ...basePayload,
          units: slopeUnits,
          sync: true,
        })
      } else if (isAspect) {
        job = await runTerrainAspect({
          ...basePayload,
          sync: true,
        })
      } else if (isContours) {
        const cPayload = {
          ...basePayload,
          interval: Number(interval) || 5,
          base_contour: Number(baseContour) || 0,
          index_interval: Number(indexInterval) || (Number(interval) || 5) * 5,
          smooth,
          output_format: outputFormat,
          elevation_field: elevationField.trim() || "elevation",
        }
        if (minElevation !== "") cPayload.min_elevation = Number(minElevation)
        if (maxElevation !== "") cPayload.max_elevation = Number(maxElevation)
        job = await runTerrainContours(cPayload)
      }

      if (job?.job_id && job.status !== "completed" && job.status !== "failed") {
        for (let i = 0; i < 45; i += 1) {
          await new Promise((r) => setTimeout(r, 500))
          const polled = await getProcessingJob(job.job_id)
          job = polled
          if (polled.status === "completed" || polled.status === "failed") break
        }
      }

      if (job?.status === "failed") {
        setRunError(job.error_message || "Terrain processing failed")
        notify?.(job.error_message || "Terrain processing failed", "error")
        return
      }

      setCompletedJob(job)
      onJobCompleted?.(job)
      const isEst = Boolean(job?.output_config?.is_estimated)
      notify?.(
        isHillshade
          ? `Hillshade "${outputName}" added to MapLibre${isEst ? " (APPROXIMATE / RELATIVE RELIEF)" : ""}.`
          : `Contours (${job?.output_config?.feature_count ?? 0} lines) added to MapLibre${isEst ? " (ESTIMATED CONTOURS)" : ""}.`
      )
    } catch (err) {
      const msg = readableApiError(err, "Terrain generation failed")
      const txt = typeof msg === "string" ? msg : msg?.message || "Terrain generation failed"
      setRunError(txt)
      notify?.(txt, "error")
    } finally {
      setRunning(false)
    }
  }

  const handleDownload = async (fmt) => {
    if (!completedJob?.job_id) return
    try {
      const blob = await downloadTerrainJobOutput(completedJob.job_id, fmt)
      const url = URL.createObjectURL(blob)
      const a = document.createElement("a")
      a.href = url
      const ext = fmt === "geotiff" ? "tif" : fmt
      a.download = `${(outputName || "terrain_output").replace(/\s+/g, "_")}.${ext}`
      a.click()
      URL.revokeObjectURL(url)
    } catch {
      notify?.("Failed downloading terrain file", "error")
    }
  }

  const qual = aiRec?.quality
  const effectiveMode =
    reconstructionMode === "auto"
      ? layerInspection?.recommended_mode || "ai_assisted"
      : reconstructionMode

  return (
    <div className="space-y-2.5 text-[11px]">
      {/* 1. Existing Map Layer Selection (PNG, JPG, JPEG, GeoTIFF) */}
      <div>
        <label className="block text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300 mb-1">
          <Layers className="inline size-3 mr-1 text-[#3ecf8e]" />
          Map Layer (PNG, JPG, GeoTIFF) <span className="text-red-500">*</span>
        </label>
        <select
          value={selectedKey}
          onChange={(e) => {
            setSelectedKey(e.target.value)
            setLayerInspection(null)
            setAiRec(null)
            setInspectError("")
          }}
          className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
        >
          <option value="">Select existing raster layer…</option>
          {selectableLayers.map((l) => (
            <option key={l.key} value={l.key}>
              {l.name} {l.isGeoreferenced ? "(Georeferenced)" : "(Unreferenced)"}
            </option>
          ))}
        </select>
      </div>

      <div className="flex items-center gap-1.5">
        <button
          type="button"
          onClick={() => runInspection(false)}
          disabled={inspecting || !selectedLayer}
          className="flex-1 h-7 px-2 rounded-[4px] border border-neutral-300 dark:border-[#383838] text-[10.5px] font-medium hover:bg-neutral-100 dark:hover:bg-[#2c2c2c] inline-flex items-center justify-center gap-1 cursor-pointer disabled:opacity-50"
        >
          {inspecting ? <Loader2 className="size-3 animate-spin" /> : <Mountain className="size-3 text-sky-400" />}
          <span>Inspect Layer</span>
        </button>
        <button
          type="button"
          onClick={() => runInspection(true)}
          disabled={inspecting || !selectedLayer}
          className="flex-1 h-7 px-2 rounded-[4px] border border-[#3ecf8e]/50 bg-[#3ecf8e]/10 text-[#3ecf8e] text-[10.5px] font-semibold hover:bg-[#3ecf8e]/20 inline-flex items-center justify-center gap-1 cursor-pointer disabled:opacity-50"
        >
          <Sparkles className="size-3" />
          <span>AI Recommend</span>
        </button>
      </div>

      {inspectError && (
        <div className="p-2 rounded-[4px] bg-red-500/10 border border-red-500/30 text-red-500 text-[10.5px] flex items-start gap-1.5">
          <AlertTriangle className="size-3.5 shrink-0 mt-0.5" />
          <span>{inspectError}</span>
        </div>
      )}

      {/* 2. Automatic Inspection Classification & Limitations */}
      {layerInspection?.success && (
        <div className="p-2 rounded-[4px] bg-neutral-100 dark:bg-[#191b20] border border-neutral-200 dark:border-[#2e323a] space-y-1 text-[10px]">
          <div className="font-bold text-[#3ecf8e]">{layerInspection.input_class_label}</div>
          <div className="text-neutral-500 dark:text-neutral-400">
            {layerInspection.width}×{layerInspection.height} • {layerInspection.driver} •{" "}
            <span className="font-semibold text-neutral-700 dark:text-neutral-200">
              {layerInspection.content_type}
            </span>
            {layerInspection.has_world_file ? ` • ${layerInspection.world_file}` : ""}
          </div>
          <div className="text-neutral-500 dark:text-neutral-400">
            CRS: {layerInspection.crs || "None (Local Pixels)"}{" "}
            {layerInspection.has_associated_elevation ? "• DEM Available" : "• No DEM"}
          </div>
          {layerInspection.limitations?.map((lim, idx) => (
            <div key={idx} className="flex items-start gap-1 text-amber-500">
              <Info className="size-3 shrink-0 mt-0.5" />
              <span>{lim}</span>
            </div>
          ))}
          {qual?.warnings?.map((w, i) => (
            <div key={i} className="flex items-start gap-1 text-amber-500">
              <AlertTriangle className="size-3 shrink-0 mt-0.5" />
              <span>{w}</span>
            </div>
          ))}
        </div>
      )}

      {/* 3. Elevation Reconstruction Mode & Source */}
      <div>
        <label className="block text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300 mb-1">
          Reconstruction Mode
        </label>
        <select
          value={reconstructionMode}
          onChange={(e) => setReconstructionMode(e.target.value)}
          className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
        >
          <option value="auto">
            Auto ({effectiveMode === "accurate" ? "Mode A: Accurate DEM" : "Mode B: AI Depth Anything V2"})
          </option>
          <option value="accurate">Mode A: Accurate Terrain (Associated DEM)</option>
          <option value="ai_assisted">Mode B: AI-Assisted Terrain (Depth Anything V2)</option>
          <option value="multi_image">Mode C: Multi-Image Photogrammetry (COLMAP)</option>
        </select>
      </div>

      {effectiveMode === "accurate" && (
        <div>
          <label className="block text-[10px] text-neutral-500 mb-0.5">
            Associated Elevation DEM (optional override)
          </label>
          <select
            value={elevationDatasetId}
            onChange={(e) => setElevationDatasetId(e.target.value)}
            className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
          >
            <option value="">Auto-detect / use selected layer</option>
            {selectableLayers.map((l) => (
              <option key={l.key} value={l.datasetId || l.key}>
                {l.name}
              </option>
            ))}
          </select>
        </div>
      )}

      {effectiveMode === "ai_assisted" && (
        <div className="p-1.5 rounded-[4px] bg-amber-500/10 border border-amber-500/30 space-y-1">
          <div className="text-[10px] font-semibold text-amber-500">
            APPROXIMATE / RELATIVE ELEVATION (Depth Anything V2)
          </div>
          <div className="grid grid-cols-2 gap-1.5">
            <input
              type="number"
              step="any"
              placeholder="Min Ref (m, opt)"
              value={refMinElev}
              onChange={(e) => setRefMinElev(e.target.value)}
              className="w-full h-6 px-1.5 rounded bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[10px]"
            />
            <input
              type="number"
              step="any"
              placeholder="Max Ref (m, opt)"
              value={refMaxElev}
              onChange={(e) => setRefMaxElev(e.target.value)}
              className="w-full h-6 px-1.5 rounded bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[10px]"
            />
          </div>
        </div>
      )}

      {/* 4. GIS Processing Engine */}
      <div>
        <label className="block text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300 mb-1">
          GIS Processing Engine
        </label>
        <select
          value={engine}
          onChange={(e) => setEngine(e.target.value)}
          className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
        >
          <option value="gdal">
            GDAL {engines?.gdal?.version ? `(${engines.gdal.version})` : ""} — Default
          </option>
          <option value="whitebox" disabled={engines && !engines.whitebox?.available}>
            WhiteboxTools {engines?.whitebox?.available ? `(v${engines.whitebox.version})` : "(Unavailable)"}
          </option>
          {isHillshade && (
            <option value="richdem" disabled={!engines?.richdem?.available}>
              RichDEM {engines?.richdem?.available ? "(Available)" : "(Optional - Not Installed)"}
            </option>
          )}
        </select>
      </div>

      {isHillshade ? (
        <>
          <div>
            <label className="block text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300 mb-1">
              Terrain Derivative Algorithm
            </label>
            <select
              value={algorithm}
              onChange={(e) => {
                setAlgorithm(e.target.value)
                setMultidirectional(e.target.value === "multidirectional")
              }}
              className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
            >
              <option value="horn">Horn (3×3 Standard)</option>
              <option value="multidirectional">Multidirectional (4-Azimuth)</option>
              <option value="zevenbergen_thorne">Zevenbergen-Thorne</option>
            </select>
          </div>

          <div>
            <div className="flex justify-between text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300">
              <span>Sun Azimuth</span>
              <span className="font-mono text-[#3ecf8e]">{azimuth}°</span>
            </div>
            <input
              type="range"
              min={0}
              max={360}
              step={1}
              value={azimuth}
              onChange={(e) => setAzimuth(Number(e.target.value))}
              className="w-full accent-[#3ecf8e]"
            />
          </div>

          <div>
            <div className="flex justify-between text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300">
              <span>Sun Altitude</span>
              <span className="font-mono text-[#3ecf8e]">{altitude}°</span>
            </div>
            <input
              type="range"
              min={1}
              max={90}
              step={1}
              value={altitude}
              onChange={(e) => setAltitude(Number(e.target.value))}
              className="w-full accent-[#3ecf8e]"
            />
          </div>

          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="block text-[10px] font-semibold text-neutral-700 dark:text-neutral-300 mb-0.5">
                Z-Factor
              </label>
              <input
                type="number"
                step="any"
                value={zFactor}
                onChange={(e) => setZFactor(e.target.value)}
                className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
            <div>
              <label className="block text-[10px] font-semibold text-neutral-700 dark:text-neutral-300 mb-0.5">
                Scale / Resolution
              </label>
              <input
                type="number"
                step="any"
                placeholder="Auto"
                value={outputResolution}
                onChange={(e) => setOutputResolution(e.target.value)}
                className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-2">
            <div>
              <div className="flex justify-between text-[10px] text-neutral-500">
                <span>Brightness</span>
                <span className="font-mono">{brightness}</span>
              </div>
              <input
                type="range"
                min={-0.4}
                max={0.4}
                step={0.05}
                value={brightness}
                onChange={(e) => setBrightness(Number(e.target.value))}
                className="w-full accent-[#3ecf8e]"
              />
            </div>
            <div>
              <div className="flex justify-between text-[10px] text-neutral-500">
                <span>Contrast</span>
                <span className="font-mono">{contrast}×</span>
              </div>
              <input
                type="range"
                min={0.5}
                max={2.0}
                step={0.1}
                value={contrast}
                onChange={(e) => setContrast(Number(e.target.value))}
                className="w-full accent-[#3ecf8e]"
              />
            </div>
          </div>

          <div className="space-y-1">
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={multidirectional}
                onChange={(e) => setMultidirectional(e.target.checked)}
                className="rounded accent-[#3ecf8e]"
              />
              <span>Multidirectional Illumination</span>
            </label>
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={computeEdges}
                onChange={(e) => setComputeEdges(e.target.checked)}
                className="rounded accent-[#3ecf8e]"
              />
              <span>Compute Edges (No Black Borders)</span>
            </label>
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={transparentNoData}
                onChange={(e) => setTransparentNoData(e.target.checked)}
                className="rounded accent-[#3ecf8e]"
              />
              <span>Transparent NoData Regions</span>
            </label>
          </div>
        </>
      ) : (
        <>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="block text-[10px] font-semibold text-neutral-700 dark:text-neutral-300 mb-0.5">
                Contour Interval <span className="text-red-500">*</span>
              </label>
              <input
                type="number"
                step="any"
                min="0.1"
                value={interval}
                onChange={(e) => setInterval(e.target.value)}
                className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
            <div>
              <label className="block text-[10px] font-semibold text-neutral-700 dark:text-neutral-300 mb-0.5">
                Index Interval
              </label>
              <input
                type="number"
                step="any"
                min="0.1"
                value={indexInterval}
                onChange={(e) => setIndexInterval(e.target.value)}
                className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
          </div>

          <div className="grid grid-cols-3 gap-1.5">
            <div>
              <label className="block text-[10px] text-neutral-500 mb-0.5">Base Elev</label>
              <input
                type="number"
                step="any"
                value={baseContour}
                onChange={(e) => setBaseContour(e.target.value)}
                className="w-full h-7 px-1.5 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
            <div>
              <label className="block text-[10px] text-neutral-500 mb-0.5">Min Elev</label>
              <input
                type="number"
                step="any"
                placeholder="Auto"
                value={minElevation}
                onChange={(e) => setMinElevation(e.target.value)}
                className="w-full h-7 px-1.5 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
            <div>
              <label className="block text-[10px] text-neutral-500 mb-0.5">Max Elev</label>
              <input
                type="number"
                step="any"
                placeholder="Auto"
                value={maxElevation}
                onChange={(e) => setMaxElevation(e.target.value)}
                className="w-full h-7 px-1.5 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
          </div>

          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="block text-[10px] font-semibold text-neutral-700 dark:text-neutral-300 mb-0.5">
                Elevation Field
              </label>
              <input
                type="text"
                value={elevationField}
                onChange={(e) => setElevationField(e.target.value)}
                className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              />
            </div>
            <div>
              <label className="block text-[10px] font-semibold text-neutral-700 dark:text-neutral-300 mb-0.5">
                Export Format
              </label>
              <select
                value={outputFormat}
                onChange={(e) => setOutputFormat(e.target.value)}
                className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px]"
              >
                <option value="gpkg">GeoPackage (.gpkg)</option>
                <option value="geojson">GeoJSON (.geojson)</option>
                <option value="both">GPKG + GeoJSON</option>
              </select>
            </div>
          </div>

          <label className="flex items-center gap-2 cursor-pointer">
            <input
              type="checkbox"
              checked={smooth}
              onChange={(e) => setSmooth(e.target.checked)}
              className="rounded accent-[#3ecf8e]"
            />
            <span>Mild Contour Smoothing</span>
          </label>
        </>
      )}

      <div>
        <label className="block text-[10.5px] font-semibold text-neutral-700 dark:text-neutral-300 mb-1">
          Output Layer Name
        </label>
        <input
          type="text"
          value={outputName}
          onChange={(e) => setOutputName(e.target.value)}
          className="w-full h-7 px-2 rounded-[4px] bg-neutral-50 dark:bg-[#161616] border border-neutral-300 dark:border-[#363636] text-[11px] outline-none focus:border-[#3ecf8e]"
        />
      </div>

      <button
        type="button"
        onClick={handleGenerate}
        disabled={running || !selectedLayer}
        className="w-full h-8 px-3 rounded-[4px] bg-[#3ecf8e] hover:bg-[#24b47e] text-[#141414] text-[11px] font-bold inline-flex items-center justify-center gap-1.5 disabled:opacity-50 cursor-pointer"
      >
        {running ? <Loader2 className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
        <span>{running ? "Reconstructing & Processing…" : isHillshade ? "Generate Hillshade" : "Generate Contours"}</span>
      </button>

      {runError && (
        <div className="p-2 rounded-[4px] bg-red-500/10 border border-red-500/30 text-red-500 text-[10.5px]">
          {runError}
        </div>
      )}

      {completedJob?.status === "completed" && (
        <div className="p-2 rounded-[4px] bg-[#3ecf8e]/10 border border-[#3ecf8e]/40 space-y-1.5 text-[10.5px]">
          <div className="flex items-center gap-1.5 font-semibold text-[#3ecf8e]">
            <CheckCircle2 className="size-3.5" />
            <span>
              {isHillshade
                ? `Hillshade ready (${completedJob.output_config?.width}×${completedJob.output_config?.height})`
                : `Generated ${completedJob.output_config?.feature_count ?? 0} contours (${completedJob.output_config?.index_count ?? 0} index)`}
            </span>
          </div>
          {completedJob.output_config?.accuracy_category && (
            <div className="text-[10px] font-mono text-amber-500">
              {completedJob.output_config.accuracy_category} • {completedJob.output_config.reconstruction_method}
            </div>
          )}
          <div className="flex flex-wrap gap-1.5">
            {isHillshade ? (
              <button
                type="button"
                onClick={() => handleDownload("geotiff")}
                className="px-2 py-1 rounded bg-neutral-800 text-white hover:bg-neutral-700 inline-flex items-center gap-1 text-[10px] cursor-pointer"
              >
                <Download className="size-3" /> GeoTIFF
              </button>
            ) : (
              <>
                <button
                  type="button"
                  onClick={() => handleDownload("gpkg")}
                  className="px-2 py-1 rounded bg-neutral-800 text-white hover:bg-neutral-700 inline-flex items-center gap-1 text-[10px] cursor-pointer"
                >
                  <Download className="size-3" /> GeoPackage (.gpkg)
                </button>
                <button
                  type="button"
                  onClick={() => handleDownload("geojson")}
                  className="px-2 py-1 rounded bg-neutral-800 text-white hover:bg-neutral-700 inline-flex items-center gap-1 text-[10px] cursor-pointer"
                >
                  <Download className="size-3" /> GeoJSON
                </button>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
