# Attribute Table & Workspace Records Layer Connections Report

**Generated:** 2026-11-30  
**Scope:** Connections between **Raster Layers**, **Vector Layers**, **Analysis Results**, **Control Points**, **User Icons**, the **Layer Attribute Table (`AttributeTablePanel`)**, and **Workspace Records (`WorkspaceRecordsView` / F6)**.

---

## 1. Root-Cause Errors & Disconnections Found

Inspecting both the live SQL Server state (`veracity_maps` database for workspace `map_61fa94b57efe78c7`) and the backend/frontend codebase revealed the following disconnections:

| # | Area | Observed Symptom | Exact Root Cause |
|---|---|---|---|
| 1 | **Rasters tab (`Rasters: 0`)** | Workspace Layers panel showed 2 raster layers (`images.png` and `Raster Calculator (Band Math) Output`), yet Workspace Records showed `Rasters: 0`. | `aggregateAllWorkspaceRecords` in `backend/services/workspace_registry_service.go` skipped `gisLayers` entries where `gl.LayerType == "raster"` and only queried `workspace_rasters`. Furthermore, `collectWorkspaceDatasetIDs` ignored saved map revision configurations (`members` and `primary_dataset_id` on `dbo.map_revisions`) and skipped unhydrated datasets. |
| 2 | **Processing Toolbox & Handler Wiring (`Analysis Results: 0`)** | Saved processing jobs existed in `dbo.processing_jobs` (`raster_calculator`, `spatial_join`, `calculate_geometry`, `centroid`), yet `WorkspaceRecordsView` reported `Analysis Results: 0`. | In `backend/api/router.go`, calling `SetMapsHandler` or `SetGISHandler` overwrote `rt.procH` with a new `MemoryProcessingRepository` and failed to synchronize `procRepo` into `rt.wsRegH`. |
| 3 | **Raster Statistics Algorithm Identity & Metadata** | `raster_statistics` jobs were labeled as `raster_calculator`, lacked `output_layer_name` / spatial `bounds`, and in-memory `map[string]float64` statistics were skipped. | `SubmitRasterStatistics` did not exist separately in `backend/services/processing_service.go` (algorithm identity was overwritten to `raster_calculator`), `SubmitRaster*` methods omitted `output_layer_name` / `bounds` / `crs` / `width` / `height` in `OutputConfig`, and `formatProcessingJobNumericSummary` only type-asserted `map[string]interface{}` (missing `map[string]float64`). |
| 4 | **Control Points & User Icons Parent Layer Links** | Control Points (`cp:...`) and User Icons (`icon:...`) had empty parent layer linkage and counted `0` when map revision datasets were unhydrated. | Control point & user icon records were neither populated from saved map revision datasets nor bound to their parent raster's `WorkspaceLayerID` and `LayerName`. |
| 5 | **Raster Attribute Table Opening & Crashes** | Raster layers in `ThreeGroupLayersPanel` had no "Attribute Table" context menu action, and opening `AttributeTablePanel` on a raster called vector-only `filterLayerAttributes(layer.layer_id, ...)`, causing errors or 404s. | `ThreeGroupLayersPanel.jsx` omitted `Attribute Table` from `contextMenu.kind === "raster"`, `AttributeTablePanel.jsx` unconditionally invoked vector endpoints regardless of `layer_type === "raster"`, and `WorkspacePage.jsx` `handleZoomToGISFeature` ignored raster `bounds` / `coordinates`. |
| 6 | **Workspace Records Layer Filter & Visibility Toggle** | Layer `<select>` only listed `gisLayers` by `layer_name` (missing manifest raster `members` and showing ambiguous names), Status `<select>` omitted `Completed`, `UpdateWorkspaceLayer` returned `404` on `lyr_...` GIS layer IDs, and schema missed dynamic GIS fields. | `WorkspaceRecordsView.jsx` omitted `members`, matched only by `layer_name`, and lacked `completed` status; `UpdateWorkspaceLayer` failed to fall back to `gisService.UpdateLayer`; `GetWorkspaceRecordSchema` ignored `gisRepo.GetLayerFields`. |

---

## 2. Fixes Implemented

### Backend (`c:\Users\harma\OneDrive\Desktop\veracity-maps\backend`)
- [`backend/api/router.go`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/api/router.go): Updated `SetMapsHandler`, `SetGISHandler`, `SetWorkspaceRegistryHandler`, and `SetProcessingHandler` so the shared `procRepo` is preserved across handler registrations and wired into `wsRegH`.
- [`backend/services/processing_service.go`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/services/processing_service.go):
  - Added `GetProcessingRepo()`.
  - Added dedicated `SubmitRasterStatistics` preserving `raster_statistics` algorithm naming.
  - Populated `"output_layer_name"`, `"bounds"`, `"crs"`, `"width"`, and `"height"` in `OutputConfig` across `SubmitRasterClip`, `SubmitRasterReproject`, `SubmitRasterResample`, `SubmitRasterCalculator`, `SubmitRasterAlign`, and `SubmitRasterMosaic`.
- [`backend/services/workspace_registry_service.go`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/services/workspace_registry_service.go):
  - Updated `collectWorkspaceDatasetIDsAndMembers` to inspect `mapRepo.GetMap` + `mapRepo.GetMapRevision` (`ConfigurationJSON` -> `primary_dataset_id` & `members`) and `sessionRepo.FindDataset`.
  - Updated `aggregateAllWorkspaceRecords` to emit **Raster** records across `gisLayers` (`gl.LayerType == "raster"`), `workspace_rasters`, `mapMembersByDS`, and hydrated `resolvedDatasets` (with `ResultSummary`, dimensions, bounds, and CRS).
  - Connected **Control Points** (`cp:...`) and **User Icons** (`icon:...`) to their parent raster's `WorkspaceLayerID` and `LayerName`.
  - Updated **Analysis Results** formatting (`formatProcessingJobNumericSummary`) to support both `map[string]interface{}` and `map[string]float64` statistics, resolve output `LayerName` / `Bounds` from `gisLayersByID`, and format area (`km²` + `geom`) and length (`km` + `geom`).
  - Updated `ListWorkspaceRecords` layer filtering to match `WorkspaceLayerID`, `DatasetID`, `LayerName`, and extension-stripped `LayerName`.
  - Updated `GetWorkspaceRecordSchema` to expose `result_summary` on Rasters and dynamic vector columns from `gisRepo.GetLayerFields`.
  - Updated `UpdateWorkspaceLayer` to fall back to `gisService.UpdateLayer` for `lyr_...` GIS layers.
  - Included `result_summary` in both CSV and GeoJSON outputs of `ExportWorkspaceRecords`.
- [`backend/tests/workspace_records_connections_test.go`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/tests/workspace_records_connections_test.go): Added end-to-end HTTP integration test `TestWorkspaceRecords_AllSectionsConnectedEndToEnd`.

### Frontend (`c:\Users\harma\OneDrive\Desktop\veracity-maps\frontend`)
- [`frontend/src/lib/workspaceLayerRecords.js`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/lib/workspaceLayerRecords.js) & [`frontend/src/lib/workspaceLayerRecords.test.js`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/lib/workspaceLayerRecords.test.js): Added shared helpers `normalizeRasterAttributeLayer`, `isRasterAttributeLayer`, `resolveLayerRecordFilterValue`, and `buildWorkspaceLayerFilterOptions` with unit tests.
- [`frontend/src/components/workspace/ThreeGroupLayersPanel.jsx`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/components/workspace/ThreeGroupLayersPanel.jsx): Added **Attribute Table** option to raster layer context menus and enabled selecting a raster layer row as the active layer.
- [`frontend/src/components/gis/AttributeTablePanel.jsx`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/components/gis/AttributeTablePanel.jsx): Added full support for raster layers (`listWorkspaceRecords` filtered to `layer_id || dataset_id || layer_name`), exporting raster records via `exportWorkspaceRecords`, locating raster/CP/icon/analysis rows, and jumping straight to **Workspace Records (F6)** pre-filtered to the active layer.
- [`frontend/src/components/gis/WorkspaceRecordsView.jsx`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/components/gis/WorkspaceRecordsView.jsx): Merged `gisLayers` + manifest `members` into deduplicated `(Vector)` / `(Raster)` layer filter options, added `Completed` status option, added preset filtering props (`initialTab`, `initialLayerFilter`, `initialFilterTick`), and wired `onToggleMemberVisibility` for manifest rasters.
- [`frontend/src/pages/WorkspacePage.jsx`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/pages/WorkspacePage.jsx): Passed `workspaceId`, `members`, `onToggleMemberVisibility`, `recordsFilterPreset`, and unified `onZoomToFeature` handling for both GeoJSON features and record bounds/coordinates.

---

## 3. Verification Results (Latest Runs After Final Edit)

| Check / Test Suite | Outcome | Observed Details |
|---|---|---|
| `gofmt -l` on modified/new Go files (`api/router.go`, `services/processing_service.go`, `services/workspace_registry_service.go`, `tests/workspace_records_connections_test.go`) | **PASS** | 0 unformatted files (`gofmt -l .` across untouched repo files still flags pre-existing CRLF/formatting differences in untouched files, left untouched per change discipline). |
| `go vet ./...` (`backend/`) | **PASS** | Exited 0 with 0 warnings/errors. |
| `go build -o veracity-maps.exe .` (`backend/`) | **PASS** | Exited 0; fresh binary built. |
| Targeted E2E: `go test -v -count=1 ./tests -run TestWorkspaceRecords_AllSectionsConnectedEndToEnd` | **PASS** | Ran `TestWorkspaceRecords_AllSectionsConnectedEndToEnd` (1.39s): verified Rasters (uploaded PNG member + Raster Calculator output), Vectors (`abc` polygon + custom field `zone_code` + dynamic schema `attr:zone_code`), Analysis Results (`calculate_geometry` with `km²`/`km`, `raster_calculator`, `raster_statistics` with `Min:`/`Max:`/`Mean:`), Control Points (linked to parent raster `WorkspaceLayerID` & `LayerName`), User Icons (linked to parent raster), `layer_id` filtering across vector/GIS-raster/dataset IDs, `PATCH` visibility toggle on `lyr_...` raster layer, and CSV/GeoJSON exports containing `result_summary`. |
| Package unit tests: `go test -count=1 ./cmd/... ./db/... ./repository/... ./services/...` | **PASS** | Passed: `cmd/promote-session-configs` (1.160s), `db` (0.750s), `repository` (0.592s), `services` (1.427s). |
| Full integration suite: `go test -count=1 ./tests/...` | **PASS** | Passed (`ok github.com/malikharman0823/veracity-maps/tests 218.012s`). |
| Frontend unit & contract suite: `cmd.exe /c "npm.cmd test"` (`frontend/`) | **PASS** | 57 tests across 1 run, 57 passed, 0 failed (`node --test src/**/*.test.js`, including 3 new `workspaceLayerRecords` tests). |
| Frontend production build: `VITE_API_URL=same-origin cmd.exe /c "npm.cmd run build"` | **PASS** | Built cleanly in 24.35s (`8804` modules transformed). |
| Frontend bundle budget: `cmd.exe /c "npm.cmd run test:bundle"` | **PASS** | 41 JS chunks; largest `maplibre-gl-worker-BRfG69sZ.js` `1007.40 KiB` (limit `1075 KiB`). |
| **Live Chrome DevTools verification** (`http://localhost:8000`) | **BLOCKED / NOT COMPLETED** | `chrome-devtools-mcp` failed to attach (`DevToolsActivePort` missing at `C:\Users\harma\AppData\Local\Google\Chrome\User Data\DevToolsActivePort`). Additionally, PID `2544` (the pre-existing backend process started before these edits) is still listening on port `8000` and must be restarted with the newly built `backend/veracity-maps.exe` + `frontend/dist` before testing live in Chrome. |

---

## 4. Operational Notes for Live Browser Verification

1. **Restart the running server on port `8000`**: Stop the older process currently bound to port `8000` (PID `2544`) and launch the rebuilt `backend/veracity-maps.exe` so it serves the updated API routes and `frontend/dist` bundle.
2. **Hard-refresh the browser (`Ctrl+Shift+R`)** on workspace `map_61fa94b57efe78c7`, then:
   - Press **F6** to inspect **All Records**, **Analysis Results**, **Vectors**, **Rasters**, **Control Points**, and **User Icons** tabs.
   - Use the **Layer** filter dropdown to switch between vector and raster layers (`(Vector)` / `(Raster)`).
   - Right-click any raster layer in the top-left **Raster Layer** panel and select **Attribute Table**, then click **Workspace Records (F6)** to verify seamless handoff.
