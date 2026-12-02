# Universal File Importing

Veracity Maps supports streaming uploads and content-verified ingestion into temporary per-workspace storage (`backend/temp/run-*/sessions/<session_id>/`).

## Supported Formats

- **Raster:** PNG, JPG/JPEG, TIFF/GeoTIFF, JPEG2000 (where supported).
- **CAD:** DXF, DWG (via conversion workflow), SVG.
- **PDF:** Single-page and multi-page floor plan and map PDFs (rendered via PyMuPDF).
- **Archives:** `.zip` containing rasters, shapefiles, CAD files, multifloor images, or sidecar metadata (`.pgw`, `.jgw`, `.wld`, `.prj`) with strict ZIP-slip path containment.
- **Dedicated GIS Overlays (`/api/overlays/import`):** Strictly `.geojson`, `.gpkg`, and `.kml`.

## Ingestion Pipeline

1. Stream multipart upload up to `MAX_UPLOAD_SIZE_BYTES`.
2. Inspect actual file headers and magic bytes (never trust extensions alone).
3. Extract dimensions, CRS, bounds, georeferencing, and sidecar files.
4. Generate on-demand previews and register in temporary workspace state.
