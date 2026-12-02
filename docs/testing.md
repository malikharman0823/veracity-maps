# Standalone migration verification

Run focused backend contracts from `backend/`:

```powershell
go test -count=1 ./api ./repository ./services ./config ./storage
go test -v -count=1 ./tests/...
go vet ./...
gofmt -l .
```

The anonymous API tests use the same constructor as production. Overlay contracts
in `api/overlays_test.go` exercise actual GeoJSON/KML/GPKG import through the
Python bridge, format rejection and rollback, complete feature counts, shared
style/geometry, main-map add/detach, export isolation and dataset cleanup.
They exercise
partial configuration updates, dataset references, deep snapshots, explicit
clear/end/expiration and worker coordination. Repository tests exercise concurrent
partial writes and dataset-reference pruning. Existing `backend/tests` GIS
fixtures still use the legacy constructor and remain regression coverage; they
do not prove complete standalone acceptance. Dedicated SQL fixtures skip when
their explicit test connection is absent.

Run frontend checks from `frontend/`:

```powershell
cmd.exe /c "npm.cmd test"
cmd.exe /c "npm.cmd run build"
cmd.exe /c "npm.cmd run test:bundle"
cmd.exe /c "npm.cmd run test:e2e -- --workers=1"
```

Playwright starts an isolated Go backend at `127.0.0.1:18081` and Vite at
`127.0.0.1:4173`. It uses real API state and MapLibre rendering on desktop and
Pixel 5 Chromium profiles. The configuration journey uploads an image, enters
its workspace, changes map metadata/view/camera and reloads the root. It also
checks workspace clearing and absence of account requests. Failure injection
covers overlapping saves; georeferencer return-state coverage checks that an
old fit intent cannot override a later saved camera. The full georeferencing
transform and all-format GIS/package/offline flows still need dedicated evidence.

From the root, `powershell -ExecutionPolicy Bypass -File test-all.ps1` runs all
gates in order. Existing unrelated formatting differences currently stop that
runner before later gates; results of separately executed checks and remaining
limitations are recorded in `FINAL_QA_REPORT.md`. Do not change unrelated files
or suppress the formatting gate to produce a passing headline.

The in-app browser was unavailable in this session. Playwright provides the
recorded rendered-browser evidence. A production build alone is not browser
acceptance, and a local browser test does not establish public hosting or offline
package correctness. Race instrumentation requires a CGO-enabled compiler;
this environment has CGO disabled and no C compiler on PATH.
