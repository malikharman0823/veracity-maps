# Georeferencing

Veracity Maps georeferences PNG, JPG/JPEG, TIFF, and PDF-derived raster images without modifying the original uploaded file.

## Control Points & Transforms

- Supports up to **20 Ground Control Points (GCPs)** with `(image_x, image_y)`, `(longitude, latitude)`, name, description, and enabled state.
- **Similarity (2+ points):** Conformal 4-parameter model preserving aspect ratio and bearing.
- **Affine (3–10+ points):** 6-parameter least-squares regression (`[a, -b, c, d, -e, f]`) with collinearity and spread validation.
- Computes RMSE, per-point residuals, max error, CRS (`EPSG:4326`), and MapLibre `[west, south, east, north]` bounds, generating `.pgw`/`.jgw` world files and GDAL VRT/GeoTIFF outputs.
