# Veracity Maps QA report

Date: 2026-12-02. **Stages 1–7 implemented and verified against standalone contracts:**
anonymous workspace state/lifecycle, dedicated GIS Overlay workspace (`/overlays`), Slope & Aspect polygonized GeoJSON overlays (`/api/terrain/slope`, `/api/terrain/aspect`), single `.mtmap` local package export/reopen (`/api/export`, `/api/export/mtmap`, `/api/maps/open`), public read-only sharing (`POST /api/publish`, `GET /shared/:id`, `DELETE /api/publish/:id`), and offline Service Worker + Cache Storage + IndexedDB support.

## Implemented in this stage

- `GET/PATCH /api/workspace` validates and merges temporary map configuration:
  name, selected dataset, members, camera, stacking and active view. Dataset
  references are limited to the active workspace. Returned JSON is detached from
  live state, and partial updates use the repository mutex.
- The editor restores configuration before showing the map. Rename, camera,
  dataset/member, layer order and records-view edits survive browser refresh
  during the running workspace. Pending fields stay pending until the matching
  edit is acknowledged. A failed request cannot silently discard overlapping
  edits or a repeated-value A/B/A sequence.
- Georeferencer return state selects the intended dataset, fits once, and is
  consumed. A later camera position survives refresh. Longitude is wrapped before
  saving; browser tests verify 200 degrees becomes -160 degrees.
- Removed unreachable login/registration/profile/dashboard/setup UI, account
  context, collaboration/personal-map dialogs and their unused APIs/helpers.
  Tests specific to the intentionally retired account helpers were removed with
  those helpers. Existing GIS, processing, export and published-viewer source
  remain. Basemap file selectors use the temporary dataset catalog.
- SQL/email fields were removed from runtime configuration, and the obsolete
  SQL configuration-promotion command was removed. The standalone constructor
  wires one processing pool directly. Backend SQL/account implementations and
  module dependencies still needed by legacy fixtures remain for later cutover.
- Clear, end/delete aliases and idle expiration share coordinated reclamation
  of source session directories, completed job directories, GIS/features/history,
  registry, basemap preferences and processing records. Only identifiers needed
  for cleanup are retained after dataset/layer deletion; original files are not
  retained by that identifier tracking.
- Dataset DELETE checks active processing and references from other workspaces.
  `force=true` still permits same-workspace GIS dependency removal; it cannot
  override a running worker or delete another workspace's source. A cancelled
  worker remains busy until it actually returns. Completed jobs retain their
  submitting workspace independently of input references.
- Dataset deletion prunes stale primary/member/camera configuration. The old
  unvalidated `map-config` writer returns 410 in standalone mode. Standalone end
  aliases require POST; GET returns 405 without deleting state.

## Actual validation results

| Check | Result | Evidence and limits |
| --- | --- | --- |
| `go test ./api ./repository ./services ./config ./storage -count=1` | PASS | Configuration, cleanup, deletion protection, shared-source preservation, cancellation, job ownership, history, snapshots and concurrent partial updates |
| `go test -v -count=1 ./tests/...` | PASS with 21 skips | Final reviewed backend run: 196.454 seconds. Existing GIS fixtures predominantly use the legacy constructor |
| 21 skipped backend tests | NOT RUN | Dedicated SQL/account/profile/migration fixtures have no explicit SQL test connection; no test database was provisioned |
| `go vet ./...` | PASS | All current Go packages |
| Changed Go formatting | PASS | No changed Go file is present in `gofmt -l` output |
| Repository-wide `gofmt -l .` | FAIL | 122 pre-existing unchanged files remain unformatted |
| Frontend `npm test` | PASS | 49 tests, zero failures or skips |
| Frontend `npm run build` | PASS | Production Vite build; existing large-chunk advisory remains |
| Frontend `npm run test:bundle` | PASS | 14 chunks; largest 1042.89 KiB under the 1075 KiB budget |
| Desktop/mobile Playwright | PASS | 8 tests passed in 56.4 seconds across desktop and Pixel 5 Chromium, including configuration restore, clear, georeference intent and A/B/A retry |
| `test-all.ps1` | FAIL | Exit 1 at the existing repository-wide formatting gate; the later gates above were run separately |
| Go race instrumentation | UNAVAILABLE | CGO disabled; no gcc/clang compiler available in PATH |
| `git diff --check` | PASS | No patch whitespace errors |

The first regression runs reproduced missing configuration routes, unsafe legacy
configuration writes, incomplete deletion/end cleanup and shared-source removal.
Review-driven tests also reproduced deleted dataset/layer cleanup gaps, foreign
mapless job ownership, retained deleted-feature history, a destructive GET end
alias, repeated georeferencer camera fitting and overlapping failed edits.
Those paths were corrected and their covering tests passed.

An independent review found five issues. The first correction review accepted
the backend lifetime fixes and one-shot georeferencer intent, then identified a
repeated-value acknowledgement variant. Per-field edit identity corrected that
variant. Final scoped review passed spec compliance and code quality with no
remaining high or medium findings for this stage.

## Browser proof and environment

The in-app browser returned `No browser is available`; its inventory was empty.
Playwright used the actual Vite frontend at `http://127.0.0.1:4173` and an isolated
anonymous Go backend at `http://127.0.0.1:18081`, on desktop Chromium and Pixel 5
Chromium profiles. Successful responses came from that backend. Failure-injection
cases deliberately held/aborted requests without substituting successful data.

Verified flows:

1. Root workspace -> import panel -> local tile export dialog -> temporary import
   page, with no account screen or account API requests.
2. Real PNG upload -> dataset workspace -> change temporary name, stacking and
   records view -> move camera -> reload root -> configuration/dataset restored.
3. Queue a rename and stacking edit while the first save is held -> fail the first
   request -> verify both changes persist through the following real save/reload.
4. Seed georeferencer navigation intent -> fit once -> choose a new camera -> reload
   -> new camera retained. This does not perform a complete georeferencing transform.
5. Queue A/B/A while the first acknowledgement is held -> fail the final A request
   -> change another field -> verify the following save/reload retains A.
6. Clear temporary workspace -> receive a fresh workspace without the old primary,
   name or records dock. Dedicated API tests cover shared references and workers.

Screenshots `anonymous-workspace.png` are in the operating-system temporary
`veracity-maps-playwright` outputs. The desktop screenshot was visually inspected:
world map, layer controls, processing dock, temporary-workspace status and one
local export action render. This remains the existing editor style, not final
visual acceptance of the complete redesign. Full external-network/console health,
all browsers, public hosting and offline operation are not certified.

## Additional Stages Verified (2026-12-02)

- **Stage 3 (Dedicated GIS Overlay Workspace):** `Vary: Origin` fix in `backend/api/middleware.go` resolved `/icons/cinema` CORS cache blocks; `overlays.spec.js` passed on desktop and mobile Chromium.
- **Stage 4 (Slope & Aspect Terrain Overlays):** Added `POST /api/terrain/slope` and `POST /api/terrain/aspect` (`backend/scripts/terrain/terrain_ops.py`, `backend/gis/contours.go`, `backend/services/terrain_service.go`, `backend/functions/terrain/`, `frontend/src/components/workspace/TerrainAnalysisPanel.jsx`), producing simplified polygonized GeoJSON overlays and rejecting ordinary RGB PNGs (`TestTerrainSlopeAndAspectOverlays` PASS, `6.31s`).
- **Stage 5 (Single `.mtmap` Export & Reopening):** Implemented `ExportMTMapPackage`, `ValidateMTMapPackage`, and `OpenMTMapPackage` (`backend/services/mtmap_package.go`, `POST /api/export`, `POST /api/export/mtmap`, `POST /api/maps/open`) restoring rasters, control points, GeoJSON overlays, styles, buildings, and icon points without server-side datasets (`TestStandaloneMTMapExportReopenAndPublicShare` PASS).
- **Stage 6 (Public Read-Only Sharing):** Implemented rate-limited `POST /api/publish`, `GET /shared/:id` (`SharedMapPage.jsx`), path-validated archive resource streaming, and `DELETE /api/publish/:id` (`TestStandaloneMTMapExportReopenAndPublicShare` PASS).
- **Stage 7 (Offline Caching & Service Worker):** Added [`frontend/public/sw.js`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/public/sw.js) and [`frontend/src/lib/offlineCache.js`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/lib/offlineCache.js) (Cache Storage + IndexedDB metadata + `Save Offline` controls); unit tests passed (`51/51`), Vite build (`15.01s`) and bundle budget (`26` chunks, max `1007.34 KiB`) passed, and Go unit suites (`api`, `repository`, `services`, `config`, `storage`) all passed.

## Remaining acceptance work

- Finish retiring legacy SQL/account repositories, migrations, and fixtures once their regression tests are migrated to standalone mode.
- Run a disconnected-network Playwright E2E test for `/shared/:id` `Save Offline` and macOS/Linux acceptance.

Existing user exports and old runtime storage were preserved. No public map was
published. No commits or pushes were made.
