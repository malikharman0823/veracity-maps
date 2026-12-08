# Veracity Maps — Register Link Guide & Reference

The **Register Link** feature lets you analyze, validate, preview, register, and refresh external GIS tile services (XYZ, WMTS, and WMS) as base layers directly inside the Veracity Maps workspace.

---

## 1. Supported URL Formats

- **XYZ Tile Templates**:
  - `https://example.com/tiles/{z}/{x}/{y}.png`
  - Supports `{z}`, `{x}`, `{y}`, `{-y}` (TMS flipped Y), `{s}` (subdomain), and `${VAR}` credential placeholders (e.g., `?key=${API_KEY}`).
- **WMTS Services**:
  - `GetCapabilities` XML URLs (e.g., `https://example.com/wmts?SERVICE=WMTS&REQUEST=GetCapabilities`).
  - RESTful WMTS tile templates with `{TileMatrix}/{TileRow}/{TileCol}` or `{z}/{x}/{y}`, or KVP `GetTile` endpoints.
- **WMS Services**:
  - `GetCapabilities` XML URLs (`WMS_Capabilities` 1.3.0 and `WMT_MS_Capabilities` 1.1.1).
  - `GetMap` endpoints or `{bbox-epsg-3857}` templates. The backend translates MapLibre `{z}/{x}/{y}` requests into `EPSG:3857` (or `EPSG:4326`) `BBOX` `GetMap` requests (`256×256`).

Only `http://` and `https://` URLs targeting public IP addresses are permitted. Loopback, private (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), link-local (`169.254.0.0/16`, `fe80::/10`), multicast, and CGNAT addresses are blocked on DNS resolution and redirects to prevent SSRF.

---

## 2. Registration Steps in the Workspace UI

1. Click **Register Link** (immediately beside **Export Local Map**) in the top workspace toolbar (`WorkspaceMenuBar`).
2. **1. Source URL**: Enter the tile service URL, an optional **Layer Name**, and choose an **Auto-Refresh Check** interval (`Manual`, `60s`, or `5m`). Click **Analyze**.
3. **2. Source Analysis**: Inspect the detected service type (`xyz`, `wmts`, `wms`), supported formats, CRS, zoom range, bounds, layers (selectable when multiple layers exist), and any unresolved `${VAR}` placeholders.
4. **3. Authentication & Variables**: If the source requires credentials or `${VAR}` placeholders, enter a JSON object such as:
   ```json
   {
     "API_KEY": "your-key",
     "BEARER_TOKEN": "your-token"
   }
   ```
   Or set `"Authorization": "Bearer ..."` directly. Credentials are stored strictly in memory on the backend (`linkConfigVault`) and are never exposed in frontend responses or MapLibre tile URLs.
5. **4. Tile Validation**: Click **Validate Source** to verify HTTP status, `Content-Type`, and image payload dimensions.
6. **5. MapLibre Preview**: Inspect the validated source in the embedded MapLibre preview (`BaseLayerPreview`), served through the backend preview proxy (`/api/base-layers/links/preview/:token/tiles/{z}/{x}/{y}.png`).
7. **6. Register Base Layer**: Click **Register Base Layer** to save it to the base-layer registry and activate it in the workspace.

---

## 3. API Endpoints

All endpoints are served under `/api/base-layers` via `backend/api/router.go` and `backend/functions/baselayers/handler.go`:

| Method | Path | Purpose |
| :--- | :--- | :--- |
| `POST` | `/api/base-layers/links/analyze` | Detect service type (`xyz`/`wmts`/`wms`), parse `GetCapabilities`, detect `${VAR}` placeholders, and run a controlled probe. |
| `POST` | `/api/base-layers/links/validate` | Test a sample tile/GetMap response, validate content type & image dimensions, and mint a 15-minute `preview_token`. |
| `GET` | `/api/base-layers/links/preview/:token/tiles/:z/:x/:y` | Proxy pre-registration preview tiles without exposing credentials to the browser. |
| `POST` | `/api/base-layers/links` | Register the link as a `BaseLayer` in `BaseLayerRepo` and store credentials in `linkConfigVault`. |
| `GET` | `/api/base-layers/:id/tiles/:z/:x/:y` | Proxy tiles for a registered link base layer with bounded concurrency, single-flight deduplication, and conditional caching. |
| `POST` | `/api/base-layers/:id/refresh` | Revalidate a representative tile using `If-None-Match` (`ETag`) / `If-Modified-Since`; bumps `?v=N` only on upstream change (or `?force=1`). |
| `GET` | `/api/base-layers/:id/refresh-status` | Return current refresh status, `refresh_version`, cached tile count, `ETag`, and `Last-Modified`. |
| `GET` | `/api/base-layers/events` | Server-Sent Events (SSE) stream emitting `layer_refreshed` events so the workspace updates MapLibre in-place. |

---

## 4. Credential Configuration

- **URL Placeholders**: Use `${VAR_NAME}` in the URL (e.g. `https://example.com/tiles/{z}/{x}/{y}.png?key=${API_KEY}`). Values can be supplied via the modal's JSON input or resolved from backend environment variables (`os.Getenv("VAR_NAME")`).
- **Headers**: Supply `"Authorization"` or `"BEARER_TOKEN"` in the JSON credentials object.
- **Security**: Secret values are never serialized into `BaseLayer` JSON, never sent back to the browser, and never written to disk or source control.

---

## 5. Limitations

- **Ephemeral Standalone Storage**: Consistent with Veracity Maps' zero-database standalone architecture, registered link layers and their in-memory credentials persist across page reloads within the running server session and are cleared when the backend process restarts.
- **Single-Tile Conditional Refresh Check**: `POST /api/base-layers/:id/refresh` checks one representative tile with `If-None-Match` / `If-Modified-Since` (to avoid re-downloading the entire tile set). Use `?force=1` if you need to force cache invalidation when an upstream server does not send `ETag` or `Last-Modified`.
- **Proxy / Corporate TLS**: Outbound HTTPS requests from the Go backend use the host OS certificate pool without bypassing TLS verification; environments behind an SSL-intercepting proxy require the proxy root CA to be trusted by the OS.

---

## 6. Testing Instructions

### Backend Tests
```powershell
cd backend
go vet ./...
go test -v -count=1 ./services -run "TestAnalyzeLinkSource|TestValidateLinkSource|TestRegisterAndProxyLinkTile|TestRefreshLinkBaseLayer"
go test -count=1 ./services/... ./api/...
```

### Frontend Build & Unit Tests
```powershell
cd frontend
cmd.exe /c "npm.cmd run build"
node --test src/lib/workspaceNavigation.test.js src/lib/workspaceLayerRecords.test.js src/lib/baseLayerUtils.test.js
```
