# Test Cases & Execution Ledger

| Test ID / Suite | Scope | Status | Evidence / Notes |
|---|---|---|---|
| `TEST-STATIC-001` | `go vet ./...` & `go build ./...` | **PASS** | 0 errors across 105 production `.go` files |
| `TEST-RACE-001` | `go test -race` | **BLOCKED** | `go: -race requires cgo` (no gcc on Windows host) |
| `TEST-DB-001..008` | `TestMigrationsAreIdempotent`, `TestUserOwnedSchemaIsAdditive`, `TestMigrationsRollbackFailedFile`, `TestMSSQL*` | **PASS** | Executed against disposable `veracity_maps_qa_test` SQL Server 2019 DB (`10.420s`) |
| `TEST-AUTH-001..009` | Registration, OTP auth, login, token hashing, password rehash, logout, context cancellation | **PASS** | `otp_auth_test.go`, `multi_user_auth_test.go`, `phase2_auth_cookie_test.go` |
| `TEST-UPLOAD-001..012` | PNG, JPEG, TIFF/GeoTIFF, PDF, DXF, GPKG, SHP ZIP, KML, OSM, MBTiles, ZIP-slip, 0-byte, corrupt | **PASS** | `api_full_matrix_test.go`, `api_pdf_cad_test.go`, `api_zip_structure_test.go` |
| `TEST-GEOREF-001..008` | Control points, similarity/affine transforms, RMSE, persistence, GIS sync, multi-floor propagation | **PASS** | `georeference_gis_sync_test.go`, `multi_floor_propagation_test.go`, `gis_transform_test.go` |
| `TEST-GIS-001..010` | GIS layers, features CRUD, attributes/filter/calc, buffer/overlay/spatial join/topology/heatmap | **PASS** | `gis_phase1_test.go`, `gis_phase2_test.go`, `processing_toolbox_audit_test.go` |
| `TEST-TERRAIN-001..006` | GDAL/WBT hillshade & contours, strict DEM vs RGB rejection, Depth Anything V2 PNG reconstruction, Mode A/C | **PASS** | `terrain_analysis_test.go` (`85.930s`) |
| `TEST-WSREG-001..005` | Workspace Records (Rasters, Vectors, Analysis Results, Control Points, User Icons), schema, CSV/GeoJSON export | **PASS** | `workspace_registry_test.go`, `workspace_records_connections_test.go` |
| `TEST-EXPORT-001..006` | Custom local tiles XYZ, Viewscape export, MapLibre/MapTiler export, selective ZIP, project reopen | **PASS** | `custom_local_tiles_export_test.go`, `gpkg_viewscape_export_test.go`, `complete_project_zip_test.go` |
| `TEST-PUBLISH-001..004` | Web tile publishing, share links, invitations, access revocation | **PASS** | `web_tile_publishing_test.go`, `project_sharing_collaboration_test.go` |
| `TEST-QA-ROUTER-001` | `TestQA_RouterAliasesMethodsAndMalformedInputs` (`/health` aliases, bad methods, malformed JSON) | **PASS** | `qa_security_contract_test.go` (`0.07s`) |
| `TEST-QA-SEC-001` | `TestQA_SecurityAuthIDORInjectionAndCORS` (IDOR, SQLi, 401 enforcement, CORS origin check) | **PASS** | Verified `401` on unauthenticated `/api/processing/execute` & `/api/terrain/inspect`, untrusted CORS rejection (`https://evil.example.com`), allowed dev CORS (`http://localhost:5173`), IDOR, and SQLi (`0.43s`) |
| `TEST-QA-PERF-001` | `TestQA_PerformanceBaseline` (30x `/api/health`, 30x `/api/maps`) | **PASS** | `p50=17.46ms`/`0.00ms`, `p95=19.42ms`/`0.52ms` |
| `TEST-FE-001` | Frontend unit & API contract tests (`npm test`) | **PASS** | 58/58 passed |
| `TEST-E2E-001` | Playwright `auth-navigation.spec.js` (`desktop-chromium`) | **PASS** | Passed (`10.9s`), screenshot archived |
| `TEST-CHROME-001` | Live Chrome DevTools extension interactive exploration | **BLOCKED** | `DevToolsActivePort` not enabled on host Chrome |
