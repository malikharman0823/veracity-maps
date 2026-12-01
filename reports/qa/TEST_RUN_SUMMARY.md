# Veracity Maps — Test Run Summary

**Date:** 2026-12-01  
**Branch:** `main`  
**Commit SHA:** `81e482737e7685be45a07ebaaa1199bc7dfadb1d`  
**Environment:** Windows 10 (`10.0.26300.0`, `amd64`), Go `1.27.2`, Node.js `v26.1.0`, Python `3.14.5` (`rasterio 1.5.2` / GDAL `3.12.2`, `whitebox 2.3.6` / `v2.4.0`, `onnxruntime 1.32.0`), SQL Server 2019 (`15.0.2000.5`)

---

## 1. Execution Summary

| Suite / Check | Outcome | Observed Result |
|---|---|---|
| `go vet ./...` | **PASS** | 0 warnings/errors across all 25 packages |
| `go build ./...` | **PASS** | All binaries & packages build cleanly |
| `go test -race ./config/...` | **BLOCKED** | Requires `CGO_ENABLED=1` (no MinGW/GCC C compiler on Windows host) |
| Go Unit & Package Tests (`cmd/promote-session-configs`, `db`, `repository`, `services`) | **PASS** | All 4 packages passed (`1.383s`, `0.805s`, `0.627s`, `1.701s`) |
| Go Integration & MSSQL Suite (`./tests/...` against isolated `veracity_maps_qa_test`) | **PASS (129/129)** | All packages and tests passed (`245.809s`), including `TestQA_SecurityAuthIDORInjectionAndCORS` (`0.43s`) after fixing `BUG-20261201-001` and `BUG-20261201-002` |
| Go Statement Coverage (`go tool cover -func=coverage.out`) | **60.0%** | Overall statement coverage across `./...` |
| Frontend Unit & Contract Tests (`npm test`) | **PASS** | 58/58 tests passed (`568.15ms`) |
| Frontend Production Build (`vite build`) | **PASS** | Built cleanly in `13.36s` (`8805` modules) |
| Playwright E2E (`desktop-chromium`, `auth-navigation.spec.js`) | **PASS** | 1/1 passed (`10.9s`); screenshot saved to `reports/qa/evidence/auth-navigation.png` |
| Live Chrome Extension / CDP Exploratory Testing | **BLOCKED** | Chrome remote debugging (`DevToolsActivePort`) not enabled on host |

---

## 2. Reports Index
- [`backend-function-inventory.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/backend-function-inventory.md)
- [`api-route-inventory.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/api-route-inventory.md)
- [`dependency-and-environment-inventory.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/dependency-and-environment-inventory.md)
- [`ERROR_LOG.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/ERROR_LOG.md)
- [`TEST_CASES.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/TEST_CASES.md)
- [`API_COVERAGE.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/API_COVERAGE.md)
- [`FUNCTION_COVERAGE.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/FUNCTION_COVERAGE.md)
- [`SECURITY_REVIEW.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/SECURITY_REVIEW.md)
- [`PERFORMANCE_REPORT.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/PERFORMANCE_REPORT.md)
- [`BROWSER_TEST_REPORT.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/BROWSER_TEST_REPORT.md)
