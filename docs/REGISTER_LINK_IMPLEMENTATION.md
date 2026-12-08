# Veracity Maps — Register Link Implementation Plan

This document captures the Stage 0 repository audit and implementation plan for adding the **Register Link** feature directly inside Veracity Maps (`main` branch), reusing the existing Go backend, `MemoryBaseLayerRepository`, MapLibre workspace, and React/Tailwind UI.

---

## 1. Existing Components & Infrastructure to Reuse

### Frontend
- **Toolbar (`frontend/src/components/workspace/WorkspaceMenuBar.jsx`)**:
  - Row 1 right-hand action strip renders the `Export Local Map` button (lines 268–276) using Tailwind + Lucide icons (`h-6 px-2.5 rounded-[4px] bg-[#3ecf8e] ...`).
  - `Register Link` will be placed immediately beside `Export Local Map` in the same flex group, matching its height (`h-6`), typography (`text-[11px]`), and dark/light theme borders.
- **Workspace Page (`frontend/src/pages/WorkspacePage.jsx`)**:
  - Already manages `exportModalOpen`, `baseLayerModalOpen`, `activeBaseLayer`, `customBaseLayers`, `mapViewPrefs`, `gisMapId`, and `BaseLayerSelectionModal` (lines 1200–1215, 1841–1915).
  - Will host `RegisterLinkModal` alongside `ExportProjectModal` and `BaseLayerSelectionModal`, updating `activeBaseLayer`, `customBaseLayers`, and `mapViewPrefs` upon registration.
- **Base Layer Preview (`frontend/src/components/baselayers/BaseLayerPreview.jsx`)**:
  - Already initializes an embedded `MapLibreMap` preview (`wmts-preview` + `osm-preview`) using `layer.tile_url`, `layer.extent`, and `layer.tile_size`.
  - Can be reused directly (or extended cleanly to accept a proxied preview tile URL for XYZ/WMTS/WMS) without creating a second map engine.
- **Base Layer Selection & Sync (`BaseLayerSelectionModal.jsx`, `BaseLayerCard.jsx`, `BaseLayerManager.jsx`, `frontend/src/lib/baseLayerSync.js`, `frontend/src/lib/baseLayerUtils.js`)**:
  - `BaseLayerSelectionModal` lists layers from `GET /api/base-layers` and selects them via `PUT /api/workspaces/:id/base-layer`.
  - `syncMapBaseAndView` in `baseLayerSync.js` renders custom raster tile layers (`CUSTOM_BASE_SOURCE_ID` / `CUSTOM_BASE_RASTER_LAYER_ID`) beneath all workspace vector/raster layers without calling `map.setStyle()`.
- **API Client (`frontend/src/api.js`)**:
  - Reuses the existing Axios instance, session headers, and `readableApiError` helper.

### Backend
- **Models (`backend/models/base_layer.go`)**:
  - `BaseLayer` already has `ID`, `UserID`, `Name`, `Description`, `Provider`, `SourceType`, `SourceCRS`, `TileURL`, `TileFormat`, `TileSize`, `TileScheme`, `Extent`, `Layers`, `RenderingSource`, `ValidationError`, `Status`, `CreatedAt`, `UpdatedAt`.
- **Repository (`backend/repository/base_layer_repository.go`)**:
  - `BaseLayerRepo` and `MemoryBaseLayerRepository` (`CreateBaseLayer`, `GetBaseLayer`, `ListUserBaseLayers`, `UpdateBaseLayer`, `DeleteBaseLayer`, `GetWorkspaceBaseLayer`, `UpsertWorkspaceBaseLayer`) store base layers in memory for the active standalone session.
- **Service (`backend/services/base_layer_service.go`)**:
  - `BaseLayerService` already implements `ListBaseLayers`, `GetBaseLayer`, `UpdateBaseLayer`, `DeleteBaseLayer`, `ValidateBaseLayer`, `SelectWorkspaceBaseLayer`, plus HTTP probing (`probeUSCLKumbhMelaWMTS`) and WMS fetching (`FetchUjjainWMSTile`).
- **Tile & Export Helpers (`backend/gis/tiles.go`, `backend/services/export_base_layer.go`)**:
  - `gis.LatLngToTile` and `gis.TileToLatLngBounds` convert XYZ `{z}/{x}/{y}` coordinates to geographic bounds and Web Mercator (`EPSG:3857`) BBOX coordinates for WMS `GetMap` requests.
  - `export_base_layer.go` already supports HTTP(S) `tile_url` / `tile_url_template` sources and `isValidPNGSignature` / `extractExternalTileURL` / bounded concurrency patterns.
- **HTTP Handlers & Routing (`backend/functions/baselayers/handler.go`, `backend/api/router.go`, `backend/api/standalone.go`)**:
  - `baselayers.Handler` handles `/api/base-layers`, `/api/base-layers/:id`, `/api/base-layers/:id/validate`, `/api/base-layers/:id/preview`, and `/api/base-layers/mappls_ujjain_cctv/wms-tile`.

---

## 2. Files to Modify

1. `frontend/src/components/workspace/WorkspaceMenuBar.jsx` — Add `onRegisterLink` prop and render the `Register Link` button immediately beside `Export Local Map`.
2. `frontend/src/pages/WorkspacePage.jsx` — Add `registerLinkModalOpen` state, pass `onRegisterLink` to `WorkspaceMenuBar`, render `RegisterLinkModal`, and subscribe to optional SSE refresh notifications to bust/reload the active MapLibre tile source without reloading the workspace.
3. `frontend/src/components/baselayers/BaseLayerPreview.jsx` — Support previewing XYZ, WMTS, and WMS layers (via backend proxy tile URLs so credentials are never exposed to the browser) using the existing `MapLibreMap` preview.
4. `frontend/src/lib/baseLayerSync.js` — Ensure registered `xyz`, `wmts`, and `wms` base layers with backend proxy tile URLs (and cache-buster version query params on refresh) sync cleanly into `CUSTOM_BASE_SOURCE_ID`.
5. `frontend/src/api.js` — Add API client functions for `analyzeBaseLayerLink`, `validateBaseLayerLink`, `registerBaseLayerLink`, `refreshBaseLayerLink`, `getBaseLayerRefreshStatus`, and SSE subscription URL helper.
6. `backend/models/base_layer.go` — Add request/response structs for link analysis, validation, registration, credentials metadata (names only, never secret values), and refresh status.
7. `backend/services/base_layer_service.go` — Integrate registered link creation, listing (sanitized, no secrets), deletion (cleaning up stored secrets/cache), and refresh metadata.
8. `backend/functions/baselayers/handler.go` — Add HTTP handlers for analyze, validate, register-link, tile proxy (`GET /api/base-layers/:id/tiles/{z}/{x}/{y}` & WMS/WMTS proxy), manual refresh, refresh status, and SSE stream.
9. `backend/api/router.go` & `backend/api/standalone.go` — Wire the new `/api/base-layers/links/*` and `/api/base-layers/:id/tiles/*`, `/refresh`, `/events` routes into the existing router.

---

## 3. New Files Genuinely Necessary

1. `frontend/src/components/baselayers/RegisterLinkModal.jsx` — Multi-step modal UI (1. Source URL & Name, 2. Analysis, 3. Authentication JSON/env vars, 4. Validation, 5. MapLibre Preview, 6. Register).
2. `backend/services/link_source_analyzer.go` — SSRF-safe HTTP client (HTTP/HTTPS only, private/loopback/link-local IP blocking on resolved DNS and redirects, response size & timeout limits), URL placeholder extraction (`${VAR}`), XYZ probing, and WMTS/WMS `GetCapabilities` XML parsing.
3. `backend/services/link_tile_proxy.go` — Credential store (server-side in-memory secret vault keyed by `baseLayerID`, never serialized into `BaseLayer` JSON or logs), backend tile proxying for XYZ / WMTS / WMS `GetMap`, bounded tile cache with `ETag` / `Last-Modified` / `Cache-Control` / `If-None-Match` / `If-Modified-Since` conditional revalidation, single-flight request deduplication, bounded concurrency, and refresh/SSE broadcaster.
4. `backend/services/link_source_test.go` — Unit and `httptest`-backed integration tests covering XYZ, WMTS, WMS, credentials/placeholder injection, SSRF blocking, ETag/Last-Modified refresh, and error cases.

---

## 4. API Integration Plan

All endpoints live under the existing `/api/base-layers` namespace in `backend/api/router.go` (and `standalone.go`):

- `POST /api/base-layers/links/analyze` — Inspects URL (and optional credentials JSON for authenticated capabilities), detects `xyz` / `wmts` / `wms`, extracts layers, formats, CRS, tile matrix sets, zoom range, bounds, and unresolved `${VAR}` placeholders.
- `POST /api/base-layers/links/validate` — Performs controlled tile/GetMap test fetch with resolved credentials, verifies HTTP status, content-type, image payload validity, and zoom/CRS compatibility.
- `POST /api/base-layers/links/preview-tile/{z}/{x}/{y}` (or `POST` / signed short-lived preview token) — Proxies preview tiles before registration without leaking credentials to the browser.
- `POST /api/base-layers/links` — Registers the validated link as a `models.BaseLayer` in `BaseLayerRepo`, stores credentials exclusively in the backend secret store (only `required_credential_keys` / `has_credentials: true` in metadata), and returns the sanitized `BaseLayer`.
- `GET /api/base-layers`, `GET /api/base-layers/:id`, `PUT /api/base-layers/:id`, `DELETE /api/base-layers/:id` — Reuse existing endpoints (sanitized, plus `DELETE` cleans up secret vault & tile cache).
- `GET /api/base-layers/:id/tiles/{z}/{x}/{y}` — Backend tile proxy used by MapLibre (`tile_url` points to `/api/base-layers/:id/tiles/{z}/{x}/{y}?v=<refresh_version>`). Translates `{z}/{x}/{y}` into XYZ, WMTS matrix row/col, or WMS `GetMap` `BBOX` (`EPSG:3857`) with backend credential injection and conditional caching.
- `POST /api/base-layers/:id/refresh` — Triggers conditional revalidation (`If-None-Match` / `If-Modified-Since`) or cache invalidation and bumps `refresh_version` only when upstream indicates a change or returns fresh tile data.
- `GET /api/base-layers/:id/refresh-status` — Returns current refresh state, last checked timestamp, cache stats, and `refresh_version`.
- `GET /api/base-layers/events` (SSE) — Streams `layer_refreshed` / `refresh_status` events so `WorkspacePage` updates the active MapLibre raster source in-place without reloading.

---

## 5. Credential Storage & Security Plan

- **No secrets in `BaseLayer` metadata or frontend**: Credentials submitted as JSON (`{"API_KEY":"..."}`) or `Authorization` headers are stored only in an in-memory server-side `sync.RWMutex` map (`linkCredentialStore`) keyed by `baseLayerID` (and short-lived preview session IDs during pre-registration preview), and optionally resolved from backend environment variables (`os.Getenv`) when not overridden by user input.
- **No secrets in logs or URLs**: Log lines redact query parameters and headers; browser MapLibre only ever requests `/api/base-layers/:id/tiles/{z}/{x}/{y}` on the Veracity Maps origin.
- **SSRF protection**: All outbound HTTP requests use a custom `http.Transport` `DialContext` and `CheckRedirect` hook that:
  - Allows only `http` and `https` schemes.
  - Resolves DNS and rejects loopback (`127.0.0.0/8`, `::1`), private (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`), link-local (`169.254.0.0/16`, `fe80::/10`), multicast, and unspecified IPs.
  - Enforces strict request timeouts and `io.LimitReader` response size caps.

---

## 6. Frontend Integration Plan

1. Clicking `Register Link` beside `Export Local Map` in `WorkspaceMenuBar.jsx` opens `RegisterLinkModal.jsx`.
2. **Step 1 (Source URL)**: User enters URL and optional layer name.
3. **Step 2 (Analyze)**: Calls `/api/base-layers/links/analyze`; displays detected type (`XYZ` / `WMTS` / `WMS`), layers, formats, CRS, zoom range, bounds, and any `${VAR}` placeholders or auth requirement.
4. **Step 3 (Authentication)**: Shown when `requires_auth` or unresolved variables are detected; user enters JSON credentials `{"API_KEY":"..."}`.
5. **Step 4 (Validate)**: Calls `/api/base-layers/links/validate`; displays tile check status, content type, and any actionable errors.
6. **Step 5 (Preview)**: Renders `BaseLayerPreview` with MapLibre pointing at the backend proxy preview tile endpoint.
7. **Step 6 (Register)**: Calls `POST /api/base-layers/links`, adds the layer to `customBaseLayers`, optionally selects it for the workspace, and makes it available in `BaseLayerSelectionModal`.
8. **Refresh**: `BaseLayerCard` / workspace base-layer controls can trigger `POST /api/base-layers/:id/refresh`; SSE updates bump the `?v=` query parameter on the MapLibre raster source.

---

## 7. Testing Plan

- **Backend unit & `httptest` suite (`backend/services/link_source_test.go`)**:
  - Public XYZ tile URL analysis, validation, registration, and tile proxying.
  - WMTS `GetCapabilities` XML parsing, matrix set resolution, and tile proxying.
  - WMS `GetCapabilities` / `GetMap` parsing, `EPSG:3857` BBOX generation, and tile proxying.
  - Authenticated URL with `${API_KEY}` placeholder: verify secret injection on backend and zero secret leakage in API responses.
  - Negative cases: invalid URL, SSRF (`127.0.0.1`, `169.254.169.254`, `file://`), unsupported content-type (`text/html`), upstream 503/timeout.
  - Cache & refresh: `ETag` / `If-None-Match` (`304 Not Modified` vs `200 OK` new payload) and `Last-Modified` / `If-Modified-Since`.
- **Frontend & E2E verification**:
  - `cmd.exe /c "npm.cmd run build"` in `frontend/` and `go test -count=1 ./services/... ./api/...` in `backend/`.
  - Browser verification in Playwright: open workspace, click `Register Link`, run through analyze -> validate -> preview -> register, verify persistence across reload, render in MapLibre, trigger refresh, delete layer, and verify `Export Local Map` still works with zero console/backend errors.
