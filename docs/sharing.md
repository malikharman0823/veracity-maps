# Public Shareable Map Links

Veracity Maps provides database-free, read-only public map sharing backed by `.mtmap` packages on temporary filesystem storage:

- **Create Share Link (`POST /api/publish`)**: Packages the active temporary workspace into `.mtmap`, stores it under an opaque random `map_<24hex>` ID, enforces per-IP rate limiting, and returns `share_path` (`/shared/<id>`), `share_url`, and `package_url`.
- **Read-Only Viewer (`GET /shared/<id>`)**: Renders [`SharedMapPage.jsx`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/pages/SharedMapPage.jsx) for browser requests (`Accept: text/html`) or returns `manifest.json` for API clients. Includes layer visibility toggles, offline caching (`Save Offline`), and `.mtmap` download.
- **Resource Serving (`GET /shared/<id>/<resource_path>`)**: Validates archive paths against `..` and absolute prefixes before streaming GeoJSON overlays or `.mtmap` packages.
- **Invalidate Link (`DELETE /api/publish/<id>`)**: Deletes the published package directory so subsequent requests return `404 Not Found`.

> **Note:** A `localhost` or LAN share URL is only reachable from devices on the same host/network. Internet-wide sharing requires hosting behind a public domain.
