# Veracity Maps API Reference

## 1. Live Mappls Display (Ujjain CCTV — Direct)
Live Interactive Mappls View (Browser / Shareable URL):
- Network IP:
  `http://10.192.0.210:5173/api/base-layers/mappls_ujjain_cctv/live-map/view`
- Localhost:
  `http://localhost:5173/api/base-layers/mappls_ujjain_cctv/live-map/view`

Live Mappls Display JSON (Config, Viewport, SDK & Overlay):
- Network IP:
  `http://10.192.0.210:5173/api/base-layers/mappls_ujjain_cctv/live-map`
- Localhost:
  `http://localhost:5173/api/base-layers/mappls_ujjain_cctv/live-map`

---

## 2. Session-Based Temporary Workspaces

Each browser tab creates an isolated temporary workspace session stored in `sessionStorage` (`X-Session-ID` + `X-Session-Secret`). Temporary uploads, imports, processed files, and layers are stored under `temp/sessions/run-<id>/sessions/<session_id>/` and are deleted automatically on tab close (after `SESSION_REATTACH_GRACE`), explicit clear, or idle/max-lifetime expiration.

### Lifecycle States
- `active`: Normal workspace operations permitted.
- `closing`: Tab close beacon received; new mutations return `409 Conflict` (`SESSION_CLOSING`). A page refresh within `SESSION_REATTACH_GRACE` (default `15s`) cancels `closing` via `/api/sessions/current` or `/api/sessions/heartbeat`.
- `expired` / `deleted`: Temporary files and in-memory state removed.

### Session Endpoints
| Method | Endpoint | Purpose | Headers / Auth |
|---|---|---|---|
| `POST` | `/api/sessions` | Create a new tab-scoped session | None (returns `session_id` + `session_secret`) |
| `GET` | `/api/sessions/current` | Retrieve current session & reattach on refresh | `X-Session-ID`, `X-Session-Secret` |
| `GET` | `/api/sessions/status` | Retrieve status, dataset/layer counts, `storage_usage` | `X-Session-ID`, `X-Session-Secret` |
| `POST` | `/api/sessions/heartbeat` | Extend TTL and reattach if `closing` | `X-Session-ID`, `X-Session-Secret` |
| `POST` | `/api/sessions/close` | Mark `closing` (`sendBeacon`-compatible) and schedule cleanup | Body `{ session_id, session_secret, immediate? }` or headers |
| `DELETE` | `/api/sessions/clear` | Immediately delete temporary workspace | `X-Session-ID`, `X-Session-Secret` |

Example `POST /api/sessions` response:
```json
{
  "success": true,
  "data": {
    "session_id": "sess_a1b2c3d4e5f6...",
    "session_secret": "sec_...",
    "status": "active",
    "created_at": "2026-12-11T07:00:00Z",
    "last_active_at": "2026-12-11T07:00:00Z",
    "expires_at": "2026-12-11T08:00:00Z",
    "heartbeat_interval_seconds": 30,
    "reattach_grace_seconds": 15
  }
}
```

---

## 3. Unified Shareable Map API

Published maps create an independent immutable snapshot under `published/map-<id>/` (`manifest.json`, `base-layer/`, `raster/`, `vector/`), indexed by SHA-256 hash of a high-entropy `shr_...` token in `published/tokens.json`. Published maps remain accessible after the originating session is closed or deleted until revoked or expired.

### Publishing & Management Endpoints
| Method | Endpoint | Purpose |
|---|---|---|
| `POST` | `/api/sessions/{id}/maps/publish` | Publish unified snapshot (base + raster + vector) |
| `GET` | `/api/sessions/{id}/maps/publish` | List active publications for the session |
| `DELETE` | `/api/sessions/{id}/maps/{mapId}/publish` | Revoke share token & clean up snapshot |

### Public Read-Only Shared Map Endpoints
| Method | Endpoint | Purpose |
|---|---|---|
| `GET` | `/api/shared/maps/{token}` | Complete unified map configuration JSON |
| `GET` | `/api/shared/maps/{token}/style.json` | MapLibre GL v8 compatible style JSON |
| `GET` | `/api/shared/maps/{token}/layers` | Published base, raster, and vector layer list |
| `GET` | `/api/shared/maps/{token}/base` | Sanitized base-layer configuration |
| `GET` | `/api/shared/maps/{token}/raster/{layerId}/{z}/{x}/{y}` | Raster tile PNG serving |
| `GET` | `/api/shared/maps/{token}/vector/{layerId}/{z}/{x}/{y}.pbf` | MVT v2 `.pbf` vector tile serving |

Example `GET /api/shared/maps/shr_xxxxx` response:
```json
{
  "success": true,
  "data": {
    "map_id": "map_1234abcd",
    "name": "Ujjain GIS Map",
    "status": "published",
    "version": 1,
    "crs": "EPSG:3857",
    "base_layer": {
      "id": "mappls_ujjain_cctv",
      "type": "mappls",
      "name": "Mappls + Ujjain CCTV",
      "source": "configured-basemap",
      "visible": true,
      "opacity": 1
    },
    "raster_layers": [
      {
        "id": "ds_raster01",
        "name": "orthophoto.tif",
        "type": "raster",
        "url": "/api/shared/maps/shr_xxxxx/raster/ds_raster01/{z}/{x}/{y}",
        "visible": true,
        "opacity": 1
      }
    ],
    "vector_layers": [
      {
        "id": "lyr_vector01",
        "name": "CCTV Locations",
        "type": "vector",
        "url": "/api/shared/maps/shr_xxxxx/vector/lyr_vector01/{z}/{x}/{y}.pbf",
        "visible": true
      }
    ],
    "viewport": {
      "center": [75.7885, 23.1765],
      "zoom": 12
    }
  }
}
```
