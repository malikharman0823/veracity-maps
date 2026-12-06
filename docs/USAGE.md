# How to Use & Commands Guide — Veracity Maps CLI

The `veracity-maps` CLI analyzes tile server URLs, detects authentication requirements, validates credentials, downloads XYZ/TMS tiles, generates an offline HTML preview, and exports a Viewscape-compatible `.zip` archive.

---

## Commands Overview

```text
veracity-maps tiles import    # Interactive or flag-driven full workflow -> .zip
veracity-maps tiles analyze   # Inspect URL, provider, scheme, format, and auth requirements
veracity-maps tiles test      # Verify tile endpoint access (with optional credentials JSON)
veracity-maps tiles preview   # Open an offline HTML preview from an exported .zip file
```

---

## 1. `tiles import`

### Interactive Mode (Default)

Run without flags to be guided step by step:

```powershell
veracity-maps tiles import
```

The CLI will:
1. Ask for the tile URL template (`{z}`, `{x}`, `{y}` or `{-y}`).
2. Analyze the URL and probe the endpoint to check if authentication is required.
3. If authentication is required, ask for a JSON credentials file and test access before downloading any tiles.
4. Prompt for export name, zoom range (`0`–`21`), and geographic bounds (`west`, `south`, `east`, `north`).
5. Display the tile count and output `.zip` path, then ask **`Start download? [Y/n]`** before downloading.
6. Download tiles concurrently with progress reporting and generate the `.zip` package.
7. Generate a local offline HTML preview and ask whether to open it in your browser.
8. Ask whether to save the `.zip` file locally.

### Non-Interactive Mode (Flags)

```powershell
veracity-maps tiles import `
  --url "https://tile.openstreetmap.org/{z}/{x}/{y}.png" `
  --name "osm_sample" `
  --bounds "75.70,23.10,75.90,23.30" `
  --min-zoom 10 `
  --max-zoom 12 `
  --output "./exports" `
  --yes
```

#### Available Flags for `tiles import`

| Flag | Description | Default |
|---|---|---|
| `--url` | Tile URL template (`{z}`, `{x}`, `{y}` or `{-y}`) | *(interactive prompt)* |
| `--credentials` | Path to JSON credentials file | *(none / prompted if auth required)* |
| `--name` | Human-readable layer name | `custom_base_layer` |
| `--id` | Layer identifier (`a-z`, `A-Z`, `0-9`, `_`, `-`) | Derived from `--name` |
| `--bounds` | Geographic bounds as `west,south,east,north` | *(required in non-interactive mode)* |
| `--min-zoom` | Minimum zoom level (`0`–`21`) | `10` (non-interactive) |
| `--max-zoom` | Maximum zoom level (`0`–`21`) | `12` (non-interactive) |
| `--workers` | Concurrent download workers (`1`–`16`) | `8` |
| `--output` | Output directory or `.zip` file path | `exports/<id>.zip` |
| `--preview` | Open offline HTML preview automatically | `false` |
| `--yes` | Save output `.zip` without prompting | `false` (interactive) / `true` (non-interactive) |

---

## 2. `tiles analyze`

Analyze a tile URL without downloading tiles:

```powershell
veracity-maps tiles analyze --url "https://example.com/{z}/{x}/{y}.png?key={api_key}"
```

Reports:
- Detected provider
- Tile scheme (`XYZ` or `TMS`)
- Image format (`PNG`, `JPEG`, `WEBP`)
- Whether authentication is required, detected auth type, and required variables

---

## 3. `tiles test`

Validate access to a tile server (optionally with a credentials JSON file):

```powershell
veracity-maps tiles test `
  --url "https://example.com/{z}/{x}/{y}.png" `
  --credentials "./credentials.json"
```

Checks HTTP status, `Content-Type` (rejects HTML login/error pages), image format, and `256x256` dimensions.

---

## 4. `tiles preview`

Unpack and open the offline HTML viewer from an existing `.zip` file:

```powershell
veracity-maps tiles preview --file "./exports/my_base_layer.zip"
```

Use `--no-open` to print the extracted `index.html` path without launching a browser.

---

## Credentials JSON Formats

### API Key

```json
{
  "provider": "custom",
  "authentication": {
    "type": "api_key",
    "api_key": "YOUR_API_KEY"
  }
}
```

Optional overrides: `"query_param": "apikey"` or `"header_name": "X-API-Key"`.

### Bearer / Access Token

```json
{
  "provider": "custom",
  "authentication": {
    "type": "bearer",
    "access_token": "YOUR_ACCESS_TOKEN"
  }
}
```

### OAuth2 Client Credentials

```json
{
  "provider": "custom",
  "authentication": {
    "type": "oauth2_client_credentials",
    "client_id": "YOUR_CLIENT_ID",
    "client_secret": "YOUR_CLIENT_SECRET",
    "token_url": "https://example.com/oauth/token",
    "grant_type": "client_credentials",
    "scope": ""
  }
}
```

### Basic Authentication

```json
{
  "provider": "custom",
  "authentication": {
    "type": "basic",
    "username": "YOUR_USERNAME",
    "password": "YOUR_PASSWORD"
  }
}
```

### Custom Headers / Query Parameters

```json
{
  "provider": "custom",
  "authentication": {
    "type": "custom_headers"
  },
  "headers": {
    "X-Custom-Auth": "YOUR_VALUE"
  },
  "query_parameters": {}
}
```

> **Security Notes:**
> - Credentials are kept in memory only and are never written into `.xtramapcache` metadata, HTML previews, logs, or error messages.
> - Private, loopback, link-local, and reserved IP ranges are blocked to prevent SSRF.
> - Cross-host redirects are rejected so credentials are never forwarded to untrusted hosts.

---

## Output Format (`.zip`)

Every export produces a `.zip` archive containing:
- `metadata.json` (`EPSG:3857`, `xyz`, `tile_size: 256`, bounds, zoom range, export statistics)
- `tilemapresource.xml` (`global-mercator` TMS resource definition)
- `leaflet.html` and `index.html` (self-contained offline pan/zoom viewer)
- `{z}/{x}/{y}.png` (or `{z}/{x}/{y}.pbf` for vector tiles), stored uncompressed
