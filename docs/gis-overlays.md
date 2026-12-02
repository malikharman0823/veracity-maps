# GIS Overlays

Open **GIS Overlays** from the workspace navigation to prepare vector data on a
separate map. Its importer accepts `.geojson`, `.gpkg` and `.kml`. The backend
checks the actual GIS driver against the filename extension before registration;
renaming another format does not make it an accepted overlay.

Imports use the existing complete vector extraction pipeline, including
multilayer GeoPackages and supported latitude/longitude tables. Features retain
separate IDs even when their coordinates coincide. Dedicated overlays use
editable feature sources instead of generated vector tiles.

Select a layer to inspect features, open its paginated attribute table, change
its style or use the existing geometry and vertex tools. The analysis toolbox
uses the real processing service; installed Python GIS tools determine available
operations. Processing failures are shown as errors.

**Add to Map** exposes the same layer in the main workspace. Feature data and
style are shared, so an edit does not require importing another copy. Removing
that main-map reference leaves the layer available in GIS Overlays. Deleting a
layer in GIS Overlays removes the layer; removing its source file also removes
dependent layers, subject to processing and shared-source protection.

Original imports remain temporary workspace files until explicit removal,
workspace clear or expiration. This is not a persistent personal library. The
current local export is still the legacy XYZ ZIP; portable `.mtmap` packaging
and offline reopening belong to later migration stages.

## API

All routes use the active anonymous workspace and the normal JSON response
envelope (`success`, `data`). Layer operations reject a foreign workspace's
layer.

| Method and path | Behavior |
| --- | --- |
| `GET /api/overlays` | Collection `{workspace_id, layers, files, count}`; file entries expose IDs and filenames |
| `POST /api/overlays/import` | One multipart `file`; returns `{dataset_id, filename, layers}` with status 201 |
| `POST /api/overlays/{layerId}/map` | Add a shared main-map reference |
| `DELETE /api/overlays/{layerId}/map` | Detach the main-map reference |
| `DELETE /api/overlays/{layerId}` | Delete the overlay layer while retaining its source file |

Existing feature, attribute, field and style routes operate on these same layer
IDs. `DELETE /api/layers/{layerId}` detaches an overlay from the main map. Source
files use the existing dataset removal route. Prepared layers carry
`metadata.overlay_workspace=true` and `metadata.overlay_workspace_only=true`;
adding them sets the latter to false. Main-map listings and export selection
exclude preparation-only layers.

The overlay toolbox submits `POST /api/processing/execute` with
`output_scope:"overlays"`. Supported vector-producing operations mark their
output at creation so it appears in GIS Overlays without entering the main map.
The normal empty scope preserves existing main-workspace behavior. Unsupported
output types and mismatched workspace IDs are rejected.

See [testing.md](testing.md) and the root [QA report](../FINAL_QA_REPORT.md) for
executed checks and the limits of browser acceptance.
