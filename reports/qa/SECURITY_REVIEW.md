# Security Review Report

**Branch / Commit:** `main` (`81e482737e7685be45a07ebaaa1199bc7dfadb1d`)  
**Scope:** Auth, Session, CORS, IDOR, Path Traversal / ZIP-Slip, SQL Injection, XSS, Information Disclosure.

---

## Verified Controls (PASS)
- **ZIP-Slip / Path Traversal:** Verified `zip_slip_malicious.zip` (`../../traversal_target.txt`) is rejected with `ZIP_SLIP_ATTACK` (`api_full_matrix_test.go`).
- **IDOR Across Maps, Layers & Records:** Verified cross-user `GET`/`DELETE` by Bob against Alice's `map_*`, `lyr_*`, and `/workspaces/:id/records` returns `403`/`404` (`TestQA_SecurityAuthIDORInjectionAndCORS`).
- **SQL Injection Hygiene:** Parameterized queries (`@p1..@pN`) in all `MSSQL*Repository` implementations; `' OR 1=1 --` login test rejected cleanly without SQL error leakage.
- **Password & Token Security:** `bcrypt` password hashing and SHA-256 hashed auth/verification tokens (`TestMSSQLAuthenticationHashesTokensAndRehashesLegacyPassword`).
- **Stack Trace / Secret Leakage:** Malformed JSON on `/api/auth/login` and `/api/processing/validate` returned clean JSON errors without goroutine/stack traces.
- **Processing & Terrain Auth Enforcement (`BUG-20261201-001` — VERIFIED FIXED):** Protected `rt.procH` and `rt.terrainH` routes in `backend/api/router.go` enforce `401 UNAUTHORIZED` when `rt.authRepo != nil && user == nil` (`TestQA_SecurityAuthIDORInjectionAndCORS` PASS).
- **CORS Origin Allowlist (`BUG-20261201-002` — VERIFIED FIXED):** `Middleware.CORS` in `backend/api/middleware.go` validates `Origin` via `isAllowedOrigin` (same-host, loopback/localhost, `APP_PUBLIC_URL`, `ALLOWED_ORIGINS`), rejects `https://evil.example.com` preflight without `Access-Control-Allow-Origin`, and grants CORS headers + credentials to allowed origins such as `http://localhost:5173` (`TestQA_SecurityAuthIDORInjectionAndCORS` PASS).

## Open Security Defects
- None. Both previously confirmed P2 security defects (`BUG-20261201-001` and `BUG-20261201-002`) are fixed and verified.

## Static Tooling Note
- `gosec` was not pre-installed on the host; manual AST/source & live HTTP security checks were executed instead.
