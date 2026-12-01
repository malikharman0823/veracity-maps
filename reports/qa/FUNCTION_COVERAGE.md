# Backend Function Coverage Report

**Overall Go Statement Coverage (`go tool cover -func=coverage.out`):** **60.0%**  
**AST Inventory:** 1,368 functions/methods across 25 packages in 105 production `.go` files (see [`backend-function-inventory.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/backend-function-inventory.md)).

## Per-Package Function & Statement Coverage

| Package | Functions | Exercised (>0%) | Avg Function Statement Cov | Notes |
|---|---|---|---|---|
| `api` | 20 | 18 | 74.8% | Router & middleware; `CORS` flagged (`BUG-20261201-002`) |
| `cmd/promote-session-configs` | 6 | 2 | 28.3% | CLI entrypoint `main` unexecuted in unit tests |
| `config` | 4 | 4 | 70.0% | Env loading & validation covered |
| `db` | 3 | 3 | 83.5% | `RunMigrations` & rollback verified on `veracity_maps_qa_test` |
| `functions/auth` | 16 | 15 | 78.7% | Register, login, OTP, logout covered |
| `functions/baselayers` | 11 | 11 | 68.5% | 100% of functions exercised |
| `functions/datasets` | 61 | 52 | 51.5% | Enhancement, transform, transparency, workspace endpoints |
| `functions/export` | 7 | 6 | 71.5% | Export & project ZIP handlers |
| `functions/georeference` | 9 | 6 | 42.3% | GCP & georeferencing handlers |
| `functions/gis` | 50 | 40 | 50.8% | Layer, feature, attribute, style handlers |
| `functions/health` | 1 | 1 | 100.0% | 100% covered |
| `functions/maps` | 34 | 21 | 39.2% | Map CRUD, lock, share, revision handlers |
| `functions/processing` | 36 | 32 | 58.3% | Processing toolbox & job handlers |
| `functions/profile` | 19 | 17 | 64.7% | Profile, avatar, password, token verification |
| `functions/projects` | 16 | 15 | 53.0% | Project CRUD & member sharing |
| `functions/publish` | 17 | 14 | 54.5% | Public map publishing & composite tile handlers |
| `functions/terrain` | 16 | 14 | 61.5% | DEM inspect, Depth Anything V2 reconstruct, hillshade, contours |
| `functions/upload` | 10 | 10 | 64.7% | 100% of functions exercised |
| `functions/workspaceregistry` | 18 | 12 | 38.9% | Workspace layers, records, schema, export |
| `gis` | 157 | 139 | 66.8% | Raster, vector, terrain, tiles, transform, inspect |
| `models` | 51 | 49 | 72.7% | Struct validation & error models |
| `repository` | 408 | 224 | 47.8% | Memory + MSSQL repositories (unexercised MSSQL branches account for lower avg) |
| `services` | 386 | 344 | 70.2% | Core domain & GIS orchestration |
| `storage` | 11 | 7 | 54.0% | Temp workspace, safe Windows delete, file copy |
