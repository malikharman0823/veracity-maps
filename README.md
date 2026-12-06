# Veracity Maps — URL-to-Tile CLI (`url-to-tile`)

A Go CLI and backend service for analyzing XYZ/TMS tile URLs, detecting authentication requirements, validating credentials, downloading raster (`.png`/`.jpg`) and vector (`.pbf`/`.mvt`) tiles, generating an offline HTML preview, and exporting Viewscape-compatible `.zip` base-layer packages.

---

## Interactive Workflow

1. **Enter Tile URL** — User provides a base map tile URL template (`{z}/{x}/{y}` or `{z}/{x}/{-y}`).
2. **Analyze & Probe** — CLI inspects the URL and probes the endpoint to detect provider, tile scheme, format, and whether credentials are required.
3. **Credentials (if required)** — CLI prompts for a JSON credentials file (API key, Bearer token, OAuth2 client credentials, Basic auth, or custom headers) and verifies tile access before downloading.
4. **Confirm Download** — User enters layer name, zoom range, and geographic bounds, then confirms **`Start download? [Y/n]`**.
5. **Download, Preview & Export** — Tiles download concurrently with progress reporting into a `.zip` archive (`metadata.json`, `tilemapresource.xml`, `leaflet.html`, `index.html`, and `{z}/{x}/{y}.png` or `.pbf`), with an optional offline browser preview.

---

## Quick Start

From `backend/`:

```powershell
# Build the CLI
go build -o veracity-maps.exe ./cmd/veracity-maps

# Run interactive import
.\veracity-maps.exe tiles import
```

Or run non-interactively:

```powershell
.\veracity-maps.exe tiles import `
  --url "https://tile.openstreetmap.org/{z}/{x}/{y}.png" `
  --name "osm_sample" `
  --bounds "75.70,23.10,75.90,23.30" `
  --min-zoom 10 `
  --max-zoom 12 `
  --output "./exports" `
  --yes
```

---

## Documentation

- [Installation Guide](docs/INSTALL.md)
- [Usage & Commands Guide](docs/USAGE.md)
- [Backend Architecture & Development](backend/README.md)
