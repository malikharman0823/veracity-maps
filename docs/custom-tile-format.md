# Custom `.mtmap` Package Specification

Veracity Maps exports a single portable local map package (`.mtmap`) via `POST /api/export` and `POST /api/export/mtmap`, and reopens packages via `POST /api/maps/open` without requiring original server-side datasets.

## Package Layout

```text
<map_name>.mtmap (ZIP archive)
├── manifest.json
├── metadata/
│   ├── map.json
│   ├── bounds.json
│   ├── crs.json
│   └── settings.json
├── styles/
│   └── style.json
├── overlays/
│   └── <layer_slug>_<layer_id>.geojson
├── buildings/
│   └── buildings.json
├── icons/
│   └── icon_points.json
└── resources/
    ├── rasters/
    │   └── <dataset_id>_<filename>
    └── control_points/
        └── <dataset_id>.json
```

## Validation & Security

- `ValidateMTMapPackage` verifies ZIP integrity, rejects `..` or absolute entry paths (ZIP-slip protection), requires `manifest.format === "veracity-mtmap"`, and verifies every path listed in `manifest.resources` exists inside the archive before returning `200 OK`.
- `OpenMTMapPackage` restores workspace settings, rasters, control points, GeoJSON overlays, styles, buildings, and icon points into an isolated temporary workspace.
