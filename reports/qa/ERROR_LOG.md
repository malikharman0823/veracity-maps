# Veracity Maps — QA Defect Register (`ERROR_LOG.md`)

**Audited Branch:** `main`  
**Audited Commit:** `81e482737e7685be45a07ebaaa1199bc7dfadb1d`  
**Audit Date:** 2026-12-01  

---

## [BUG-20261201-001] Unauthenticated requests to `/api/processing/execute` and `/api/terrain/inspect` return 400 instead of 401

- **Status:** VERIFIED
- **Severity:** P2
- **Priority:** High
- **First detected:** 2026-12-01 12:22 +05:30
- **Last reproduced:** 2026-12-01 12:22 +05:30
- **Fixed & Verified:** 2026-12-01 12:37 +05:30
- **Environment:** Windows 10 (10.0.26300.0), Go 1.27.2, SQL Server 2019 (15.0.2000.5), GDAL 3.12.2 (`rasterio 1.5.2`)
- **Branch / commit:** `main` / `81e482737e7685be45a07ebaaa1199bc7dfadb1d`
- **Area:** auth / API
- **Route:** `POST /api/processing/execute`, `POST /api/terrain/inspect` (and sibling `rt.procH`/`rt.terrainH` state-changing endpoints)
- **Function:** `api.(*Router).ServeHTTP`
- **Source location:** `backend/api/router.go:1792-1975`
- **Related test IDs:** `TestQA_SecurityAuthIDORInjectionAndCORS`
- **Affected workflow:** Processing Toolbox & Raster Terrain endpoints authentication enforcement
- **Reproducibility:** Always
- **User impact:** Unauthenticated callers receive malformed-JSON `400 Bad Request` errors instead of `401 Unauthorized`, violating REST auth semantics.
- **Technical impact:** Handler-level JSON decoding runs before authentication checks when `user == nil`.
- **Preconditions:** No `Authorization: Bearer ...` header or session cookie provided.

### Steps to reproduce
1. Send `POST /api/processing/execute` with an empty body and no `Authorization` header.
2. Send `POST /api/terrain/inspect` with an empty body and no `Authorization` header.

### Expected result
HTTP `401 Unauthorized` with `{"success": false, "error": {"code": "UNAUTHORIZED", ...}}`.

### Actual result
HTTP `400 Bad Request` (`INVALID_JSON`).

### Evidence
- Request/response (redacted): `POST /api/processing/execute -> 400`, `POST /api/terrain/inspect -> 400`
- Reproduction command: `cd backend && go test -v -count=1 ./tests -run TestQA_SecurityAuthIDORInjectionAndCORS`

### Root cause
`rt.procH` and `rt.terrainH` route blocks inside `Router.ServeHTTP` call `GetUser(r)` without enforcing `user != nil` via `RequireActiveAccount` / `401` guard prior to invoking handler methods.

### Proposed fix
Enforce `if rt.authRepo != nil && user == nil` -> `401 Unauthorized` at the entry of protected `/processing/execute`, `/analysis/*`, `/raster/*`, and `/terrain/*` (excluding public discovery `GET /processing/algorithms` and `GET /terrain/engines`) in `backend/api/router.go`.

### Regression coverage
Covered by `TestQA_SecurityAuthIDORInjectionAndCORS` in `backend/tests/qa_security_contract_test.go`.

### Resolution history
- 2026-12-01 — Discovered and documented in `TestQA_SecurityAuthIDORInjectionAndCORS` (`81e482737e7685be45a07ebaaa1199bc7dfadb1d`).
- 2026-12-01 — Fixed in `backend/api/router.go` by enforcing `requireProcAuth()` (`401 UNAUTHORIZED` when `rt.authRepo != nil && user == nil`) on all protected `rt.procH` and `rt.terrainH` routes while preserving public discovery/validation endpoints (`GET /processing/algorithms*`, `POST /processing/validate`, `GET /terrain/engines`). Verified via `TestQA_SecurityAuthIDORInjectionAndCORS` (`PASS`, `0.43s`) and full `./tests/...` suite (`PASS`, `245.809s`).

---

## [BUG-20261201-002] CORS middleware reflects arbitrary untrusted `Origin` headers with `Access-Control-Allow-Credentials: true`

- **Status:** VERIFIED
- **Severity:** P2
- **Priority:** High
- **First detected:** 2026-12-01 12:22 +05:30
- **Last reproduced:** 2026-12-01 12:22 +05:30
- **Fixed & Verified:** 2026-12-01 12:37 +05:30
- **Environment:** Windows 10 (10.0.26300.0), Go 1.27.2
- **Branch / commit:** `main` / `81e482737e7685be45a07ebaaa1199bc7dfadb1d`
- **Area:** security / middleware
- **Route:** `OPTIONS /*` (all routes wrapped by `Middleware.CORS`)
- **Function:** `api.(*Middleware).CORS`
- **Source location:** `backend/api/middleware.go:34-57`
- **Related test IDs:** `TestQA_SecurityAuthIDORInjectionAndCORS`
- **Affected workflow:** Cross-origin browser security policy
- **Reproducibility:** Always
- **User impact:** Any third-party website can make credentialed cross-origin requests if the user holds an auth cookie.
- **Technical impact:** Reflecting arbitrary `Origin` with `Access-Control-Allow-Credentials: true` bypasses Same-Origin Policy protections against malicious origins.
- **Preconditions:** HTTP request includes `Origin: https://evil.example.com`.

### Steps to reproduce
1. Send `OPTIONS /api/health` with `Origin: https://evil.example.com` and `Access-Control-Request-Method: GET`.

### Expected result
Untrusted origin is not echoed in `Access-Control-Allow-Origin` when `Access-Control-Allow-Credentials: true` is set; only configured origins (`APP_PUBLIC_URL` / `ALLOWED_ORIGINS` / localhost dev origins) should be allowed.

### Actual result
Response returned `Access-Control-Allow-Origin: https://evil.example.com` and `Access-Control-Allow-Credentials: true`.

### Evidence
- Request/response (redacted): `OPTIONS /api/health` with `Origin: https://evil.example.com` returned `Access-Control-Allow-Origin: https://evil.example.com`.
- Reproduction command: `cd backend && go test -v -count=1 ./tests -run TestQA_SecurityAuthIDORInjectionAndCORS`

### Root cause
`Middleware.CORS` in `backend/api/middleware.go:36-48` unconditionally assigns `origin := r.Header.Get("Origin")` to `Access-Control-Allow-Origin` without checking an allowlist.

### Proposed fix
Validate `origin` against configured `ALLOWED_ORIGINS` / `APP_PUBLIC_URL` (plus explicit localhost dev origins only in `development` mode), and omit `Access-Control-Allow-Origin` / `Access-Control-Allow-Credentials` for disallowed origins.

### Regression coverage
Covered by `TestQA_SecurityAuthIDORInjectionAndCORS` in `backend/tests/qa_security_contract_test.go`.

### Resolution history
- 2026-12-01 — Discovered and documented in `TestQA_SecurityAuthIDORInjectionAndCORS` (`81e482737e7685be45a07ebaaa1199bc7dfadb1d`).
- 2026-12-01 — Fixed in `backend/api/middleware.go` by adding `isAllowedOrigin(origin, r)` (allowing same-host, loopback/localhost dev origins, `APP_PUBLIC_URL`, and `ALLOWED_ORIGINS`), adding `Vary: Origin`, omitting `Access-Control-Allow-Origin`/`Access-Control-Allow-Credentials` for untrusted origins, and returning `403 Forbidden` on disallowed preflight `OPTIONS` requests. Verified via `TestQA_SecurityAuthIDORInjectionAndCORS` (`PASS`, `0.43s`) and full `./tests/...` suite (`PASS`, `245.809s`).
