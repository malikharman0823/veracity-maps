# Temporary configuration and lifecycle

`GET /api/workspace` returns `{session_id, configuration}` in the normal response envelope. `PATCH /api/workspace` accepts `{configuration: {...partial fields}}` (64 KiB maximum), validates map metadata and same-workspace dataset references, and atomically merges changes. Supported fields: `name`, `primary_dataset_id`, `members`, `camera`, `layer_order`, `active_view`. The old session `map-config` route returns 410 in standalone mode. Clear/end/delete aliases and `CleanupExpiredWorkspaces` share coordinated cleanup. Busy workers yield `409 WORKSPACE_BUSY`; external source references yield `409 WORKSPACE_IN_USE`. Expiration skips both and retries later. Dataset DELETE uses the same worker/reference guards. `force=true` only bypasses same-workspace GIS dependencies. Legacy end aliases require POST and return 405 for GET.

---

# Standalone API

`overlays.go` provides the anonymous overlay collection, strict multipart import,
main-map reference add/detach and dedicated layer deletion under the temporary
workspace lifecycle guard. Main generic overlay deletion detaches its reference.
See [`docs/gis-overlays.md`](../../docs/gis-overlays.md) for payloads and methods.

`NewStandaloneRouter(cfg, repo, sm)` is the application constructor. It exposes anonymous GIS routes and `DELETE /api/workspace` for explicit cleanup using `X-Session-ID`. Account, personal-file and collaboration APIs return `410 FEATURE_RETIRED`. Workspace references must match random `sess_` IDs. Untrusted browser origins are rejected before mutation. Legacy `NewRouter` remains for migration regression fixtures; its account routes are not active in application startup.

See `AUDIT_REPORT.md` and `FINAL_QA_REPORT.md` at the repository root for current status.

---

# Package: `api`

Located in [`backend/api/`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/api)

The `api` package provides the central HTTP request multiplexer, routing logic, path parameter parsing, and middleware chain for the Veracity Maps Go backend.

`NewRouter` accepts an optional final `*profile.Handler`; production supplies it.
Authenticated account routes are `GET/PATCH /api/profile`,
`POST /api/profile/password`, `POST /api/profile/email-change`, and
`GET/POST /api/profile/avatar`. `POST /api/auth/verify-email` consumes the JSON
token without authentication. These routes do not require a GIS session.
Authenticated `POST /api/auth/resend-verification` rotates initial account
verification subject to the shared SQL-enforced mail request window.
See [`functions/profile/README.md`](../functions/profile/README.md) for payloads
and response behavior.

---

## Files in Package

### 1. `router.go`
- **Purpose**: Defines the `Router` struct and dispatches incoming HTTP requests to their appropriate functional handlers based on path and method.
- **Key Structs**:
  - `Router`: Holds references to `SessionRepository`, `Middleware`, and functional handlers (`uploadH`, `datasetsH`, `georefH`, `exportH`).
- **Core Functions**:
  - `NewRouter(...) *Router`: Constructs a new router with dependency injection.
    It receives session, authentication (`AuthRepo`), and project repositories plus middleware and upload, dataset, georeference, export, authentication, and project handlers.
  - `BuildHandler() http.Handler`: Wraps the core routing dispatcher with `Session`, `Recovery`, and `CORS` middleware.
  - `route(w http.ResponseWriter, r *http.Request)`: Implements URL path matching:
    - `/api/projects`: Authenticated user-owned project listing and creation; project sharing uses owner, editor, and viewer roles.
    - `/api/invitations`: Returns only `project_invitations` and their `total`; accept/reject endpoints handle project invitations.
    - `/api/organizations` and its former subroutes are removed and return HTTP 404.
    - `/health` & `/api/health`: Dispatches to `health.HealthHandler`.
    - `/sessions`: Anonymous session creation (`POST`).
    - `/sessions/current`: Retrieves active session metadata (`GET`).
    - `/sessions/{id}/map-config`: Gets or updates viewport zoom and center (`GET`, `PUT`).
    - `/upload`, `/datasets/import-zip`: Dispatches multipart upload to `uploadH.UploadFile`.
    - `/datasets`: Enumerates active datasets for the caller's session (`GET`).
    - `/datasets/{id}`: Retrieves or deletes a dataset (`GET`, `DELETE`).
    - `/datasets/{id}/source-image`: Streams raw raster image bytes (`GET`).
    - `/datasets/{id}/control-points`: Lists or adds control points (`GET`, `POST`).
    - `/control-points/{id}`: Updates or removes a control point (`PUT`, `DELETE`).
    - `/datasets/{id}/georeference`: Computes or inspects affine georeferencing (`GET`, `POST`).
    - `/datasets/{id}/layers`: Retrieves dataset layers (`GET`).
    - `/datasets/{id}/layers/{layer_id}`: Updates layer opacity or visibility (`PATCH`).
    - `/datasets/{id}/export`: Generates GIS export bundle (`GET`).
    - `/datasets/{id}/export/progress`: Polls live 8-stage export progress, tile counters, and remaining time (`GET`).
    - `/datasets/{id}/export/cancel`: Cancels an in-flight background export (`POST`).
    - `/api/exports/{id}/download`: Streams downloadable ZIP/VRT artifact (`GET`).
    - `/datasets/{id}/workspace`: Retrieves the workspace manifest (`GET`).
    - `/datasets/{id}/workspace/members`: Attaches a multi-layer member (`POST`).
    - `/datasets/{id}/workspace/members/{member_id}`: Patches or detaches a member (`PATCH`, `DELETE`).
    - `/datasets/{id}/workspace/state`: Updates workspace view/camera configuration (`PATCH`).
    - `/datasets/{id}/workspace/records`: Returns searchable/paginated database records (`GET`).
    - `/processing/*`, `/analysis/*`, `/raster/*`, `/terrain/*`, `/jobs*`: Public discovery/validation (`GET /processing/algorithms*`, `POST /processing/validate`, `GET /terrain/engines`) plus authenticated (`401 UNAUTHORIZED` when unauthenticated) GIS processing, terrain analysis, and job management endpoints.
    - `/icons`: Lists available map icons (`GET`).
    - `/icons/{name}`: Streams icon image asset (`GET`).
- **Error Handling**: Non-matching routes return HTTP 404 `NOT_FOUND` via `models.WriteError`.

### 2. `middleware.go`
- **Purpose**: Provides cross-cutting concerns: CORS header injection, panic recovery, and session token resolution.
- Bearer-token validation receives the HTTP request context, so cancelled requests cancel MSSQL auth lookups.
- **Key Structs**:
  - `Middleware`: Holds a reference to the `SessionRepository`.
- **Core Functions**:
  - `CORS(next http.Handler) http.Handler`: Enforces an origin allowlist via `isAllowedOrigin(origin, r)` (same-host `r.Host`, loopback/`localhost` dev origins, `APP_PUBLIC_URL`, and comma-separated `ALLOWED_ORIGINS`). Sets `Vary: Origin`, `Access-Control-Allow-Origin`, `Access-Control-Allow-Credentials: true`, `Access-Control-Allow-Methods`, and `Access-Control-Allow-Headers` for allowed origins; omits CORS allow headers for untrusted origins and returns `403 Forbidden` on disallowed preflight `OPTIONS` requests.
  - `Recovery(next http.Handler) http.Handler`: Captures runtime panics, logs stack traces, and returns HTTP 500 `INTERNAL_ERROR`.
  - `Session(next http.Handler) http.Handler`: Checks for `X-Session-ID` header or `session_id` query parameter; if absent or expired, creates a fresh session automatically and sets the response header.

---

## Testing & Dependencies

- **Dependencies**: Depends on standard `net/http`, [`models`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/models/README.md), [`repository`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/repository/README.md), and functional handlers in [`functions/`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/functions/README.md).
- **Tests**: Covered comprehensively by [`backend/tests/api_full_matrix_test.go`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/backend/tests/README.md) and `api_integration_test.go`.
