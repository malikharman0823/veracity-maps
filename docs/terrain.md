# Terrain & Analytical Overlays

Veracity Maps supports five terrain and analytical overlays via GDAL (`rasterio`/`pyogrio`), WhiteboxTools, and MapLibre GL:

1. **Hillshade** (`POST /api/terrain/hillshade`) — raster shaded-relief GeoTIFF/PNG output supporting azimuth, altitude, Z-factor, scale, multidirectional illumination, and edge handling.
2. **Contours** (`POST /api/terrain/contours`) — GeoJSON & GeoPackage LineString isolines with configurable interval, base elevation, min/max elevation, index interval, and smoothing.
3. **Slope** (`POST /api/terrain/slope`) — simplified polygonized GeoJSON zones (`min_slope`, `max_slope`, `mean_slope`, `slope_class`, `units`: `degrees` or `percent`, `color`) plus GeoTIFF output.
4. **Aspect** (`POST /api/terrain/aspect`) — simplified polygonized GeoJSON zones (`aspect_degrees`, `aspect_direction` across 8 compass directions + `Flat terrain`, `aspect_class`, `color`) plus GeoTIFF output.
5. **Heatmap** (`POST /api/analysis/heatmap`) — point density heatmap overlay using GeoJSON point sources.

## Elevation Validity

Ordinary RGB PNG/JPG images are rejected by strict DEM validation (`INVALID_DEM_RASTER`) unless an explicit associated DEM or reconstruction mode (`ai_assisted` / `accurate`) is selected; inferred surfaces are flagged with `is_estimated: true`.
