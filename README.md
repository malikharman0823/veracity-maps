# Veracity Maps

Veracity Maps is a Go and React GIS workspace with a Python processing bridge.
The standalone migration opens directly into the map editor without requiring
accounts, SQL Server or an email service.

**Migration in progress:** this checkout implements anonymous temporary
workspace state, editor restoration, coordinated cleanup and a dedicated GIS
overlay workspace. It is not yet the complete offline-capable platform in the
redesign specification. See [AUDIT_REPORT.md](AUDIT_REPORT.md), its preservation
checklist and [FINAL_QA_REPORT.md](FINAL_QA_REPORT.md) for actual status.

## Run on Windows

Install Go (the module currently specifies 1.27.2), Node.js/npm and Python 3.10+.
From the repository root:

```powershell
Copy-Item .env.example .env
python -m venv backend\.venv
backend\.venv\Scripts\python.exe -m pip install -r backend\requirements.txt
Set-Location frontend
cmd.exe /c "npm.cmd install"
cmd.exe /c "npm.cmd run build"
Set-Location ../backend
go run .
```

Open `http://localhost:8000`. `HOST=0.0.0.0` also permits LAN access subject to
the machine's firewall. A local or LAN address is not an internet-wide share link.
GDAL tools, Python GIS packages and optional format converters determine which
processing operations are available; missing tools must be reported as errors.
No expensive GPU is required for the normal GIS pipeline.

For frontend development, run the backend above, set `VITE_API_URL` in
`frontend/.env` to `http://localhost:8000`, then run
`cmd.exe /c "npm.cmd run dev"` from `frontend/`.

On macOS/Linux use `python3`, `.venv/bin/python`, `npm install`, `npm run build`
and `go run .` in the corresponding directories. These platforms have not been
validated in this Windows migration run.

## Temporary workspace

Startup constructs memory GIS, processing, basemap and workspace registries.
It creates `temp/sessions/run-*/` containing the current run's session files,
staging uploads and processed outputs. Session IDs reference processing state;
they do not identify accounts or authenticate requests.

Original imports remain available while processing. The Project menu offers
**Rename Workspace** and **Clear Temporary Workspace**. Name, active dataset,
member IDs, camera, layer stacking and records view survive page reloads in the
active workspace. They remain in memory and are not a durable personal library.
Idle workspaces expire according to
`WORKSPACE_TTL` (default `24h`, checked every ten minutes). Clear and expiration
reclaim the session, associated GIS/registry/basemap state, completed jobs and
job directories. Busy workspaces stay intact until workers finish, including
cancelled workers that have not yet returned. Source data referenced by another
workspace is retained until its dependent layers are removed. Graceful server
shutdown removes its temporary run directory. Forced termination can leave a
run directory on disk; automatic recovery/cleanup of abandoned runs remains
outstanding. Existing `storage/` data and `exports/` are not migrated or deleted.

The existing raster, georeferencing, PDF/CAD, vector, terrain, icon and multifloor
implementations are retained. Their complete standalone acceptance matrix is
still open. The current local tile download remains a legacy XYZ ZIP, which
excludes point annotations; it is not a complete portable `.mtmap` project.
Public package sharing and disconnected package reopening are not yet available.
Do not rely on browser storage or this temporary workspace as a durable backup.

Use **GIS Overlays** (`/overlays`) to import GeoJSON, GeoPackage or KML and work
with vector layers, attributes, styles and geometry tools. **Add to Map** shares
the same layer with the main editor; removing its main-map reference retains
the editable overlay. The general temporary-import page continues to support
other existing formats. See [docs/gis-overlays.md](docs/gis-overlays.md).

## Configuration

| Variable | Default | Meaning |
| --- | --- | --- |
| `PORT` / `HOST` | `8000` / `0.0.0.0` | HTTP listener |
| `SESSION_STORAGE_DIR` | `temp/sessions` | Parent for fresh temporary run directories |
| `WORKSPACE_TTL` | `24h` | Positive idle duration |
| `MAX_UPLOAD_SIZE_BYTES` | `524288000` | Positive upload file limit; request framing is also bounded |
| `APP_PUBLIC_URL` | empty | Optional trusted origin; does not provision public hosting |
| `ALLOWED_ORIGINS` | empty | Extra browser origins permitted by CORS |
| `FRONTEND_DIST_DIR` | `../frontend/dist` | Built frontend directory |
| `BASEMAP_TILE_URL` | OpenStreetMap XYZ | Online world basemap provider |

SQL/email configuration is no longer loaded or used by application startup.
Legacy backend repositories, SQL driver modules, account handlers and their
regression fixtures remain during migration. Account UI and token APIs have been
removed from the frontend; the obsolete SQL configuration-promotion CLI and
SQL/email configuration fields have also been removed. Backend dependency removal
is still an outstanding audit item.

## Verification

```powershell
Set-Location backend
go test -v -count=1 ./api ./config ./storage
go test -v -count=1 ./tests/...
go vet ./...
gofmt -l .
Set-Location ../frontend
cmd.exe /c "npm.cmd test"
cmd.exe /c "npm.cmd run build"
cmd.exe /c "npm.cmd run test:e2e"
Set-Location ..
powershell -ExecutionPolicy Bypass -File test-all.ps1
```

Playwright starts an isolated anonymous backend on `127.0.0.1:18081` and Vite on
`127.0.0.1:4173`; both ports must be free. Existing backend GIS fixtures still use
the legacy router constructor. Passing them does not prove all standalone flows.
