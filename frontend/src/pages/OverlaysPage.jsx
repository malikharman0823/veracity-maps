import React, { lazy, Suspense, useCallback, useEffect, useState } from "react"
import { Link } from "react-router-dom"
import {
  clearWorkspace,
  deleteDataset,
  deleteOverlay,
  ensureActiveSession,
  getVectorFeature,
  importOverlay,
  listOverlays,
  readableApiError,
  reorderMapLayers,
  setOverlayMapMembership,
  updateGISLayer,
  updateGISLayerOpacity,
  updateGISLayerVisibility,
} from "../api"
import ErrorBoundary from "../components/ErrorBoundary"
import WorkspaceMap from "../components/WorkspaceMap"
import AttributeTablePanel from "../components/gis/AttributeTablePanel"
import MapLibreGISController from "../components/gis/MapLibreGISController"
import StyleEditorPanel from "../components/gis/StyleEditorPanel"
import WorkspaceNavigation from "../components/workspace/WorkspaceNavigation"
import { Button } from "@/components/ui/button"
import { ArrowLeft } from "lucide-react"

const ProcessingToolbox = lazy(() => import("../components/workspace/DockedProcessingToolbox"))
const OVERLAY_EXTENSIONS = [".geojson", ".gpkg", ".kml"]
const EMPTY_COLLECTION = { workspace_id: "", layers: [], files: [] }
const INPUT_CONTROL = "h-7 rounded-md border border-neutral-300 bg-white px-2 text-xs dark:border-[#2e2e2e] dark:bg-[#171717]"

function fitBounds(map, bounds) {
  if (!map || bounds?.length !== 4 || !bounds.every(Number.isFinite)) return
  const [west, south, east, north] = bounds
  if (west === east && south === north) {
    map.easeTo({ center: [west, south], zoom: 16, duration: 300 })
  } else {
    map.fitBounds([[west, south], [east, north]], { padding: 52, maxZoom: 16, duration: 300 })
  }
}

function zoomToFeature(map, feature) {
  const bounds = [Infinity, Infinity, -Infinity, -Infinity]
  function visit(coordinates) {
    if (!Array.isArray(coordinates)) return
    if (typeof coordinates[0] === "number" && typeof coordinates[1] === "number") {
      const [x, y] = coordinates
      bounds[0] = Math.min(bounds[0], x)
      bounds[1] = Math.min(bounds[1], y)
      bounds[2] = Math.max(bounds[2], x)
      bounds[3] = Math.max(bounds[3], y)
    } else {
      coordinates.forEach(visit)
    }
  }
  visit(feature?.geometry?.coordinates)
  fitBounds(map, bounds)
}

export default function OverlaysPage() {
  const [collection, setCollection] = useState(EMPTY_COLLECTION)
  const [map, setMap] = useState(null)
  const [layerId, setLayerId] = useState("")
  const [selection, setSelection] = useState([])
  const [feature, setFeature] = useState(null)
  const [refreshKey, setRefreshKey] = useState(0)
  const [tool, setTool] = useState("select")
  const [panel, setPanel] = useState(null)
  const [analysisOpened, setAnalysisOpened] = useState(false)
  const [analysisTab, setAnalysisTab] = useState("toolbox")
  const [tableOpen, setTableOpen] = useState(false)
  const [working, setWorking] = useState(true)
  const [progress, setProgress] = useState(null)
  const [status, setStatus] = useState(null)
  const [fitTarget, setFitTarget] = useState(null)

  const activeLayer = collection.layers.find((layer) => layer.layer_id === layerId)
  const added = activeLayer?.metadata?.overlay_workspace_only === false
  const notify = useCallback((message, type) => {
    setStatus({ message: typeof message === "string" ? message : message.message, error: type === "error" })
  }, [])

  const refresh = useCallback(async () => {
    const next = await listOverlays()
    const layers = [...(next?.layers || [])].sort((a, b) => a.display_order - b.display_order)
    setCollection({ ...next, layers, files: next?.files || [] })
    setLayerId((current) => layers.some((layer) => layer.layer_id === current) ? current : (layers[0]?.layer_id || ""))
    return layers
  }, [])

  const loadWorkspace = useCallback(async () => {
    setWorking(true)
    try {
      await ensureActiveSession()
      const layers = await refresh()
      setFitTarget(layers.find((layer) => layer.is_visible && layer.bounds?.length === 4) || null)
    } catch (error) {
      notify(readableApiError(error, "Unable to load GIS overlays."), "error")
    } finally {
      setWorking(false)
    }
  }, [notify, refresh])

  useEffect(() => {
    loadWorkspace()
  }, [loadWorkspace])

  useEffect(() => {
    if (!map || !fitTarget) return
    fitBounds(map, fitTarget.bounds)
    setFitTarget(null)
  }, [map, fitTarget])

  useEffect(() => {
    let active = true
    setFeature(null)
    if (selection.length === 1) {
      getVectorFeature(selection[0]).then((result) => {
        if (active) setFeature(result)
      }).catch((error) => {
        if (active) notify(readableApiError(error, "Unable to load the selected feature."), "error")
      })
    }
    return () => { active = false }
  }, [selection, refreshKey, notify])

  const selectLayer = useCallback((id, ids = []) => {
    setLayerId(id)
    setSelection(ids)
    setTool("select")
  }, [])

  const selectFeatures = useCallback((ids, selectedLayerId) => {
    if (selectedLayerId && selectedLayerId !== layerId) selectLayer(selectedLayerId, ids)
    else setSelection(ids)
  }, [layerId, selectLayer])

  const perform = async (operation, fallback) => {
    setWorking(true)
    setStatus(null)
    try {
      await operation()
    } catch (error) {
      notify(readableApiError(error, fallback), "error")
    } finally {
      setWorking(false)
    }
  }

  const handleImport = (event) => {
    const file = event.target.files?.[0]
    event.target.value = ""
    if (!file) return
    const filename = file.name.toLowerCase()
    if (!OVERLAY_EXTENSIONS.some((extension) => filename.endsWith(extension))) {
      notify("Choose a GeoJSON (.geojson), GeoPackage (.gpkg), or KML (.kml) file.", "error")
      return
    }
    perform(async () => {
      setProgress(0)
      try {
        const result = await importOverlay(file, (event) => {
          if (event.total) setProgress(Math.round(event.loaded / event.total * 100))
        })
        await refresh()
        const firstLayer = result.layers?.[0]
        if (firstLayer) {
          selectLayer(firstLayer.layer_id)
          setFitTarget(firstLayer)
        }
        notify(`Imported ${result.filename}`)
      } finally {
        setProgress(null)
      }
    }, "Unable to import overlay.")
  }

  const updateLayer = (operation) => perform(async () => {
    await operation()
    await refresh()
  }, "Unable to update overlay.")

  const removeFile = (file) => {
    if (!window.confirm(`Remove "${file.filename}" and all its layers from both workspaces?`)) return
    updateLayer(async () => {
      const dependentLayers = (collection?.layers || []).filter((l) => l.dataset_id === file.id)
      for (const l of dependentLayers) {
        await deleteOverlay(l.layer_id).catch(() => undefined)
      }
      await deleteDataset(file.id, { force: true })
      if (activeLayer?.dataset_id === file.id) selectLayer("")
    })
  }

  const removeLayer = () => {
    if (!window.confirm(`Permanently remove "${activeLayer.layer_name}" from both workspaces?`)) return
    updateLayer(async () => {
      await deleteOverlay(layerId)
      selectLayer("")
    })
  }

  const moveLayer = (delta) => {
    const ids = collection.layers.map((layer) => layer.layer_id)
    const index = ids.indexOf(layerId)
    const target = index + delta
    if (target < 0 || target >= ids.length) return
    ;[ids[index], ids[target]] = [ids[target], ids[index]]
    updateLayer(() => reorderMapLayers(collection.workspace_id, ids))
  }

  const featuresMutated = useCallback(() => {
    setRefreshKey((key) => key + 1)
    refresh().catch((error) => notify(readableApiError(error, "Unable to refresh overlays."), "error"))
  }, [notify, refresh])

  const clear = () => {
    if (!window.confirm("Clear this temporary workspace and all its imported files?")) return
    perform(async () => {
      await clearWorkspace()
      setCollection(EMPTY_COLLECTION)
      selectLayer("")
      setPanel(null)
      setAnalysisOpened(false)
      setAnalysisTab("toolbox")
      await loadWorkspace()
    }, "Unable to clear the temporary workspace.")
  }

  const position = collection.layers.indexOf(activeLayer)
  const allOnMap = collection.layers.length > 0 && collection.layers.every((l) => l.metadata?.overlay_workspace_only === false)

  const applyAllToMap = (targetAdded) => {
    const targets = collection.layers.filter((l) => (l.metadata?.overlay_workspace_only === false) !== targetAdded)
    if (targets.length === 0) return
    perform(async () => {
      for (const layer of targets) {
        await setOverlayMapMembership(layer.layer_id, targetAdded)
      }
      await refresh()
      notify(
        targetAdded
          ? `Applied all ${targets.length} layer(s) to Map Workspace.`
          : `Removed all ${targets.length} layer(s) from Map Workspace.`
      )
    }, targetAdded ? "Unable to apply all layers to the map." : "Unable to remove all layers from the map.")
  }

  return (
    <div className="flex min-h-dvh flex-col bg-neutral-100 text-neutral-900 lg:h-dvh lg:overflow-hidden dark:bg-neutral-950 dark:text-neutral-100">
      <WorkspaceNavigation />
      <header className="flex shrink-0 flex-wrap items-center gap-2 border-b border-neutral-300 bg-white px-3 py-2 dark:border-[#2e2e2e] dark:bg-[#1f1f1f]">
        <h1 className="mr-auto text-base font-semibold">GIS Overlays</h1>
        <Button asChild variant="default" size="sm" className="bg-[#3ecf8e] text-[#141414] hover:bg-[#24b47e]">
          <Link to="/workspace">
            <ArrowLeft className="size-3.5" />
            <span>Main Workspace</span>
          </Link>
        </Button>
        <Button
          type="button"
          variant={tableOpen && Boolean(activeLayer) ? "secondary" : "outline"}
          size="sm"
          aria-expanded={tableOpen && Boolean(activeLayer)}
          disabled={!activeLayer}
          onClick={() => setTableOpen((open) => !open)}
        >
          Attributes
        </Button>
        <Button
          type="button"
          variant={panel === "style" ? "secondary" : "outline"}
          size="sm"
          aria-expanded={panel === "style"}
          disabled={!activeLayer}
          onClick={() => setPanel(panel === "style" ? null : "style")}
        >
          Style
        </Button>
        <Button
          type="button"
          variant={panel === "analysis" ? "secondary" : "outline"}
          size="sm"
          aria-expanded={panel === "analysis"}
          disabled={!activeLayer}
          onClick={() => {
            setAnalysisOpened(true)
            setPanel(panel === "analysis" ? null : "analysis")
          }}
        >
          Vector Analysis
        </Button>
        <Button
          type="button"
          variant="destructive"
          size="sm"
          disabled={working}
          onClick={clear}
        >
          Clear Workspace
        </Button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <aside aria-label="Overlay files and layers" className="order-2 space-y-4 border-neutral-300 bg-white p-3 lg:order-0 lg:w-64 lg:shrink-0 lg:overflow-y-auto lg:border-r dark:border-neutral-700 dark:bg-neutral-900">
          <section aria-labelledby="overlay-files">
            <div className="flex items-center justify-between gap-2">
              <h2 id="overlay-files" className="text-sm font-semibold">Files</h2>
              <Link to="/import" className="text-xs text-emerald-700 hover:underline dark:text-emerald-300">All imports</Link>
            </div>
            <label className="mt-2 grid gap-1 text-xs font-medium">
              Import overlay
              <input type="file" accept={OVERLAY_EXTENSIONS.join(",")} onChange={handleImport} disabled={working} className="min-w-0 text-xs file:mr-2 file:rounded file:border-0 file:bg-emerald-100 file:px-2 file:py-1 file:font-semibold file:text-emerald-900 disabled:opacity-50" />
            </label>
            <p className="mt-1 text-xs text-neutral-500 dark:text-neutral-400">GeoJSON, GeoPackage, or KML</p>
            {progress !== null && (
              <div className="mt-2 text-xs" role="status">
                {progress < 100 ? `Uploading ${progress}%` : "Reading vector layers"}
                <progress aria-label="Overlay import progress" value={progress < 100 ? progress : undefined} max={100} className="block w-full" />
              </div>
            )}
            {status && <p role={status.error ? "alert" : "status"} className={`mt-2 break-words text-xs ${status.error ? "text-red-600 dark:text-red-300" : "text-emerald-700 dark:text-emerald-300"}`}>{status.message}</p>}
            {!working && !collection.workspace_id && <Button type="button" variant="outline" size="xs" className="mt-2" onClick={loadWorkspace}>Retry loading overlays</Button>}
            <ul className="mt-2 space-y-1">
              {collection.files.map((file) => (
                <li key={file.id} className="flex items-center justify-between gap-2 text-xs">
                  <span className="min-w-0 break-all">{file.filename}</span>
                  <Button type="button" variant="outline" size="xs" aria-label={`Remove file ${file.filename}`} disabled={working} onClick={() => removeFile(file)}>Remove</Button>
                </li>
              ))}
            </ul>
          </section>
          <section aria-labelledby="overlay-layers">
            <div className="flex items-center justify-between gap-2">
              <h2 id="overlay-layers" className="text-sm font-semibold">Layers <span className="text-neutral-500">({collection.layers.length})</span></h2>
              {collection.layers.length > 0 && (
                <Button
                  type="button"
                  variant={allOnMap ? "outline" : "default"}
                  size="xs"
                  className={!allOnMap ? "bg-[#3ecf8e] text-[#141414] hover:bg-[#24b47e]" : ""}
                  disabled={working}
                  onClick={() => applyAllToMap(!allOnMap)}
                >
                  {allOnMap ? "Remove All from Map" : "Apply All to Map"}
                </Button>
              )}
            </div>
            {!working && collection.layers.length === 0 && <p className="mt-2 text-xs text-neutral-500 dark:text-neutral-400">Import a file to start editing.</p>}
            <ul className="mt-2 grid gap-1">
              {collection.layers.map((layer) => (
                <li key={layer.layer_id}>
                  <button type="button" aria-pressed={layer.layer_id === layerId} onClick={() => selectLayer(layer.layer_id)} className="block w-full rounded border border-neutral-200 px-2 py-1.5 text-left text-xs hover:border-emerald-600 aria-pressed:border-emerald-600 aria-pressed:bg-emerald-50 dark:border-neutral-700 dark:aria-pressed:border-emerald-500 dark:aria-pressed:bg-emerald-950">
                    <span className="block break-words font-semibold">{layer.layer_name}</span>
                    <span className="text-neutral-600 dark:text-neutral-300">{layer.geometry_type || "Vector"} · {layer.feature_count} features{layer.metadata?.overlay_workspace_only === false ? " · On map" : ""}</span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
          {activeLayer && (
            <section aria-label="Selected layer controls" key={layerId} className="grid gap-2 border-t border-neutral-200 pt-3 dark:border-neutral-700">
              <form className="flex items-end gap-1" onSubmit={(event) => {
                event.preventDefault()
                const name = new FormData(event.currentTarget).get("name").trim()
                if (name && name !== activeLayer.layer_name) updateLayer(() => updateGISLayer(layerId, { layer_name: name }))
              }}>
                <label className="grid min-w-0 flex-1 gap-1 text-xs">Layer name
                  <input key={activeLayer.layer_name} name="name" defaultValue={activeLayer.layer_name} required className={`w-full ${INPUT_CONTROL}`} />
                </label>
                <Button type="submit" variant="outline" size="sm" disabled={working}>Rename</Button>
              </form>
              <label className="flex items-center gap-2 text-xs">
                <input type="checkbox" checked={activeLayer.is_visible} disabled={working} onChange={(event) => {
                  const { checked } = event.target
                  if (!checked) selectLayer(layerId)
                  updateLayer(() => updateGISLayerVisibility(layerId, checked))
                }} />
                Visible
              </label>
              <form className="flex items-end gap-1" onSubmit={(event) => {
                event.preventDefault()
                const opacity = Number(new FormData(event.currentTarget).get("opacity"))
                updateLayer(() => updateGISLayerOpacity(layerId, opacity / 100))
              }}>
                <label className="grid min-w-0 flex-1 gap-1 text-xs">Opacity (%)
                  <input key={activeLayer.opacity} type="number" name="opacity" min="0" max="100" defaultValue={Math.round(activeLayer.opacity * 100)} required className={`w-full ${INPUT_CONTROL}`} />
                </label>
                <Button type="submit" variant="outline" size="sm" disabled={working}>Apply</Button>
              </form>
              <div className="flex flex-wrap gap-1.5">
                <Button type="button" variant="outline" size="xs" disabled={working || position <= 0} onClick={() => moveLayer(-1)}>Move up</Button>
                <Button type="button" variant="outline" size="xs" disabled={working || position === collection.layers.length - 1} onClick={() => moveLayer(1)}>Move down</Button>
                <Button type="button" variant="outline" size="xs" disabled={activeLayer.bounds?.length !== 4} onClick={() => setFitTarget(activeLayer)}>Zoom to layer</Button>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <Button type="button" variant={added ? "outline" : "default"} size="xs" className={!added ? "bg-[#3ecf8e] text-[#141414] hover:bg-[#24b47e]" : ""} disabled={working} onClick={() => updateLayer(() => setOverlayMapMembership(layerId, !added))}>{added ? "Remove from Map" : "Add to Map"}</Button>
                <Button type="button" variant="destructive" size="xs" disabled={working} onClick={removeLayer}>Delete layer</Button>
              </div>
            </section>
          )}
          {selection.length > 0 && (
            <section aria-label="Selected feature" className="grid gap-1 border-t border-neutral-200 pt-3 text-xs dark:border-neutral-700">
              <h2 className="font-semibold">{selection.length === 1 ? "Selected feature" : `${selection.length} selected features`}</h2>
              {feature && (
                <>
                  <span className="break-all font-mono">{feature.geometry_type || feature.geometry?.type} · {feature.feature_id}</span>
                  <dl className="grid gap-1">
                    {Object.entries(feature.properties || {}).map(([name, value]) => (
                      <div key={name} className="grid grid-cols-2 gap-2 break-words"><dt>{name}</dt><dd>{value == null ? "—" : String(value)}</dd></div>
                    ))}
                  </dl>
                </>
              )}
              <Button type="button" variant="outline" size="xs" className="justify-self-start" onClick={() => setSelection([])}>Clear selection</Button>
            </section>
          )}
        </aside>
        <div className="flex min-w-0 flex-1 flex-col">
          <main aria-label="Overlay map" className="relative h-[48dvh] min-h-64 overflow-hidden bg-[#dde7ef] lg:h-auto lg:flex-1">
            <ErrorBoundary title="Overlay map error">
              <WorkspaceMap qgisMode hasGISLayers showMarkerTools={false} onMapReady={setMap} />
              {map && (
                <MapLibreGISController
                  map={map}
                  gisLayers={collection.layers}
                  activeLayer={activeLayer?.is_visible ? activeLayer : null}
                  activeTool={tool}
                  onSelectTool={setTool}
                  selectedFeatureIds={selection}
                  onSelectFeatures={selectFeatures}
                  featuresRefreshKey={refreshKey}
                  onFeaturesMutated={featuresMutated}
                  dockEditingToolbar
                  showIdentifyCard={false}
                  notify={notify}
                />
              )}
            </ErrorBoundary>
          </main>
          {activeLayer && tableOpen && (
            <section aria-label="Overlay attribute table" className="h-72 shrink-0 overflow-hidden lg:h-[34dvh]">
              <AttributeTablePanel
                key={layerId}
                workspaceId={collection.workspace_id}
                layer={activeLayer}
                selectedFeatureIds={selection}
                onSelectFeatures={selectFeatures}
                onZoomToFeature={(item) => zoomToFeature(map, item)}
                onFeaturesMutated={featuresMutated}
                featuresRefreshKey={refreshKey}
                onClose={() => setTableOpen(false)}
                docked
                notify={notify}
              />
            </section>
          )}
        </div>
        {activeLayer && panel === "style" && (
          <aside aria-label="Overlay style" className="order-1 h-96 max-w-full overflow-hidden lg:order-none lg:h-full lg:shrink-0">
            <StyleEditorPanel key={layerId} layer={activeLayer} onClose={() => setPanel(null)} onStyleSaved={featuresMutated} notify={notify} />
          </aside>
        )}
        {analysisOpened && (
          <aside hidden={panel !== "analysis" || !activeLayer} aria-label="Vector analysis" className="order-1 h-96 w-full overflow-hidden border-l border-neutral-300 lg:order-none lg:h-full lg:w-80 lg:shrink-0 dark:border-neutral-700">
            <Suspense fallback={<p className="p-3 text-xs">Loading vector tools…</p>}>
              <ProcessingToolbox
                mapId={collection.workspace_id}
                layers={collection.layers}
                activeLayer={activeLayer}
                activeDockTab={analysisTab}
                onChangeDockTab={setAnalysisTab}
                onCollapse={() => setPanel(null)}
                onOpenAttributeTable={(layer) => {
                  selectLayer(layer.layer_id)
                  setTableOpen(true)
                }}
                onJobCompleted={featuresMutated}
                notify={notify}
                vectorOnly
              />
            </Suspense>
          </aside>
        )}
      </div>
    </div>
  )
}
