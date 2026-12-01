# Performance Baseline Report

**Environment:** Windows 10 (`10.0.26300.0`, `amd64`), Go `1.27.2`, local `httptest` server (`TestQA_PerformanceBaseline`), Python `3.14.5` bridge.

---

## Measured API Latencies (`n = 30` sequential requests each)

| Endpoint | Requests | Errors | p50 (ms) | p95 (ms) | Max (ms) |
|---|---|---|---|---|---|
| `GET /api/health` | 30 | 0 | `17.46` | `19.42` | `19.45` |
| `GET /api/maps` | 30 | 0 | `0.00` | `0.52` | `0.54` |

## Measured Domain Operation Timings (From Integration Suite Logs)

| Operation | Observed Duration | Notes |
|---|---|---|
| Full Go backend suite (`cmd`, `db`, `repository`, `services`, `tests` w/ coverage) | `340.01s` (`./tests`) | Includes Python GIS/raster/vector/PDF/CAD/Depth Anything V2 runs |
| MSSQL Migration & Multi-User Suite (`veracity_maps_qa_test`) | `10.42s` | 8 live SQL Server tests including idempotent migrations & rollback |
| Depth Anything V2 Small ONNX (PNG -> Hillshade + Contours) | `44.96s` | CPU `onnxruntime 1.32.0` inference + GDAL GeoTIFF/GPKG/GeoJSON generation |
| GDAL GeoTIFF Hillshade + Download | `3.29s` | Single-band Float32 DEM via `rasterio` (GDAL `3.12.2`) |
| GDAL GeoTIFF Contours + GPKG/GeoJSON Download | `3.54s` | Marching Squares (`contourpy`) + `pyogrio` OGR export |

## Observations
- `/api/health` p50 (`17.46ms`) reflects live Python bridge/GDAL availability check on each health call; caching engine availability at startup or TTL-caching would reduce `/api/health` latency to `<1ms` under high polling load.
