# Veracity Maps migration audit

Audited 2026-12-02 against commit `a5268f9`. This is the baseline and migration
plan for the supplied standalone GIS specification, not a completion report.
Existing untracked `exports/` content belongs to the user and is outside cleanup.

## Current implementation

| Area | Active implementation | Migration consequence |
| --- | --- | --- |
| Startup | `backend/main.go` connects to MSSQL, runs migrations, builds auth/profile/project repositories and SMTP/Resend mailers | Replace the startup dependency graph with memory repositories; never connect to legacy data during migration |
| Configuration | `backend/config/config.go` requires MSSQL and email outside tests | Remove these requirements and environment loading; validate processing limits and workspace lifetime instead |
| Accounts | `backend/api/middleware.go`, `router.go`, `functions/auth`, `functions/profile`, `models/user.go` | Retire runtime routes and token processing; remove legacy code only after remaining call sites are migrated |
| Persistence | `backend/repository` mixes memory and MSSQL implementations in the same files; `project_repository.go` and `auth_repository.go` also write JSON | Do not bulk-delete repository files: GIS interfaces and tested memory implementations share them |
| Workspace | `SessionRepository.SetStorageDir` restores disk sessions and metadata; `FindDataset` can search durable assets | Do not enable disk hydration in standalone startup. Use random workspace IDs solely as processing references, never login credentials |
| Source files | `StorageManager` supports session directories and durable project directories; uploads can register user assets when a map repository is injected | Use a fresh temporary run directory, omit map asset registration, clean only that directory |
| Navigation | `App.jsx` wraps editor routes in `AuthProvider`/`ProtectedRoute`; dashboard/sidebar/profile are account oriented | Open editor directly and retain dataset georeferencing routes; remove account navigation |
| Raster/import | `dataset_service.go`, `pdf_cad_service.go`, upload/dataset handlers and Python bridges | Preserve actual content inspection, previews, PDF pages, ZIP sidecars, georeferencing and derived outputs |
| Vector | `gis_service.go`, `workspace_registry_service.go`, `vector_tool.py`, attribute/style/vertex editor components | Reuse editing and pagination; introduce a separate importer restricted to GeoJSON/GPKG/KML |
| Terrain | `terrain_service.go`, `gis/terrain_engine.go`, `scripts/terrain` | Reuse DEM analysis; distinguish real elevation from imagery and inferred reconstruction; verify zone outputs and contour properties |
| Buildings/icons | Session models and handlers, `WorkspaceMap`, floor and icon components | Preserve floor-specific data, shared GCP propagation and custom icon resources |
| Export | `export_custom_local_tiles.go`, `export_selective.go`, `export_viewscape.go`; several current ZIP/MBTiles/export contracts | Consolidate public export around one versioned `.mtmap` package after a source-independent round trip is tested |
| Publishing | `publish_service.go`, `functions/publish/handler.go`, published viewer | Current owner/access-token checks and multiple tile exports conflict with public read-only package sharing; do not simply bypass its checks |
| Offline | No dedicated service-worker/package-cache implementation found in the source inventory | Implement package resource validation first, then versioned Cache Storage and app shell caching; test disconnected reopening |
| Dependencies | `go.mod` includes MSSQL, Resend and crypto; Python uses rasterio/pyogrio and other GIS libraries | GIS container reading remains supported: reading a user GPKG is not application database persistence |
| QA | Backend test suite includes both GIS and obsolete account/collaboration contracts; runner also invokes browser tests | Preserve GIS tests. Existing legacy tests passing does not establish standalone browser acceptance |

## Safe removal and migration sequence

1. Record baseline, preserve all existing runtime/user data and inventory consumers.
2. Disconnect SQL, email, account and durable project construction from startup.
   Keep memory GIS, processing, basemap and workspace registries connected.
3. Put all new uploads and processing in a fresh run directory beneath the
   configured temporary root. Keep session metadata in memory and implement
   explicit clear plus idle cleanup. Never delete legacy storage or exports.
4. Replace account navigation and ownership calls with anonymous workspace APIs.
   Do not invent an anonymous user account to satisfy old permission checks.
5. Migrate map configuration and generated layer resources into the active
   workspace; remove personal libraries, locks, revisions and invitations.
6. Complete and independently verify the dedicated overlay workflow and terrain
   contracts before changing package serialization.
7. Define and validate `.mtmap`; verify resources, limits, styles, floors, icons,
   GCPs and reopen after the source workspace has been removed.
8. Publish only validated packages, with random public IDs, safe resource paths,
   local creator removal, timeouts, request limits and publishing rate limits.
   Public serving must never fall through to workspace mutation routes.
9. Implement offline downloads/cache inventory and service worker; verify in a
   second browser and disconnected mode, including quota/error recovery.
10. Remove unreferenced legacy source, SQL driver, email dependencies, migrations
    and obsolete setup documentation after GIS regression and package proof.

## Feature preservation checklist

Unchecked means acceptance remains to be demonstrated; code existence is not a pass.

- [ ] Anonymous launch and no account routes or workflows
- [ ] No application database dependency, including module and legacy source cleanup
- [ ] Temporary workspace import, removal, explicit clear and expiration
- [ ] Content-validated raster, GeoTIFF, JPEG2000 where supported, sidecars and ZIP import
- [ ] PDF inspection, multipage import and floor plans
- [ ] DXF/SVG and optional DWG conversion capabilities reported accurately
- [ ] Georeferencing: up to 20 GCPs, boundary checks, transforms, errors and outputs
- [ ] Raster operations and lightweight enhancement preserve original input
- [ ] Main layer visibility, order, opacity, styles and groups
- [ ] Separate GeoJSON/GPKG/KML overlay importer and editor
- [ ] Attribute pagination, search, sorting, selection and vertex edits
- [ ] DEM hillshade raster; GeoJSON contours, slope and aspect zones
- [ ] GeoJSON point heatmap retains original data
- [ ] Multifloor rasters, shared GCP updates and floor-specific landmarks
- [ ] Custom icons survive export and reopening
- [ ] Single `.mtmap` export, validated contents and source-independent reopening
- [ ] Public read-only links and local creator removal without accounts
- [ ] Versioned offline caches, progress, quota recovery and missing-resource checks
- [ ] Disconnected app launch and local package reopening
- [ ] Windows acceptance, CPU-only GIS validation and cross-platform launch checks
- [ ] Updated setup, API, package and testing documentation

## Verification policy

Run focused tests for each migration boundary, then `go vet ./...`, formatting,
`go test -v -count=1 ./tests/...`, frontend tests/build and `test-all.ps1`.
Record failures and skips in `FINAL_QA_REPORT.md`. External public hosting,
browser offline acceptance, GDAL CLI inspection and live feature flows require
their own evidence; unit tests and compilation cannot substitute for them.

## First migration checkpoint

Anonymous startup, temporary run storage, file/session clearing and direct editor
launch have been implemented. Account/collaboration routes are retired in the
standalone constructor; legacy source remains for subsequent removal. Existing
local tile ZIP export is retained and explicitly does not satisfy the final
`.mtmap` portability requirement. See `FINAL_QA_REPORT.md` for evidence and the
remaining acceptance gaps. No final feature-preservation item is certified solely
from the legacy regression suite.

## Stage 2 checkpoint

Anonymous workspace configuration now restores on page refresh and merges validated
partial edits without durable accounts or libraries. Account UI/context and unused
wrappers/helpers, runtime SQL/email configuration fields and the obsolete SQL
promotion CLI were removed after consumer checks. Legacy backend SQL/account code
and dependencies remain for subsequent fixture/consumer migration.

Explicit clear, end aliases, dataset deletion and idle expiration coordinate with
workers and cross-workspace source references. Cleanup retains identifier ownership
through dataset/layer deletion and completed job state so related records and
history can be reclaimed safely. Review-driven regressions cover these paths.
The final product package, overlay workspace, publishing and offline boundaries
remain open; current evidence is in `FINAL_QA_REPORT.md`.
