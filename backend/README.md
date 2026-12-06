# Veracity Maps Backend

Go CLI and `net/http` backend for tile URL analysis, authentication, concurrent tile downloading, and `.zip` base-layer export.

---

## Project Structure

```text
backend/
├── cmd/
│   └── veracity-maps/     # CLI entrypoint
├── cli/                   # Interactive & flag-driven CLI commands (tiles import/analyze/test/preview)
├── services/
│   ├── tileauth/          # URL analyzer, provider/auth detector, JSON credentials, OAuth2 & access tester
│   ├── export_tile_url.go # Request model
│   ├── url_validation.go  # URL, bounds, zoom, worker, and tile-count validation
│   ├── xyz_tiles.go       # Web Mercator XYZ tile coordinate calculation
│   ├── tile_url_http.go   # SSRF-safe HTTP client (blocks private/loopback/reserved IPs & cross-host redirects)
│   ├── tile_url_downloader.go # Single-tile fetcher with auth, retries, PNG/JPEG/PBF validation
│   ├── tile_url_batch.go  # Concurrent batch downloader for HTTP API
│   ├── tile_url_zip.go    # Viewscape-compatible .zip builder (metadata.json, tilemapresource.xml, HTML)
│   └── tile_url_cli_export.go # Streaming temp-disk CLI exporter & offline preview extractor
├── api/                   # net/http router (/api/health, /api/export/tile-url)
├── functions/tileurl/     # HTTP handler for POST /api/export/tile-url
├── models/                # Standard JSON response & error helpers
└── main.go                # HTTP server entrypoint
```

---

## Build & Run

### Build CLI

```powershell
go build -o veracity-maps.exe ./cmd/veracity-maps
.\veracity-maps.exe --help
```

### Run HTTP Server (Optional)

```powershell
go run .
```

Listens on `:8080` (configurable via `PORT`).

---

## Run Tests & Checks

```powershell
gofmt -w .
go vet ./...
go build ./...
go test -v ./...
```
