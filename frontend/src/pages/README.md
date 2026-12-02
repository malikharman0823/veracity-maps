# Standalone navigation

The root route renders `WorkspacePage`; `HomePage` is the temporary import screen at `/imports`. `WorkspacePage` starts an anonymous processing workspace and supports explicit clearing. Login/register/profile/dashboard/setup pages have been removed after their routes and consumers were retired. Temporary map name, selected dataset, members, camera, layer order and active view are restored through the anonymous configuration API. The root GIS scope stays attached to its session when the selected dataset changes.

See `AUDIT_REPORT.md` and `FINAL_QA_REPORT.md` at the repository root for current status.

---

# Directory: `frontend/src/pages`

Located in [`frontend/src/pages/`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/pages)

This directory contains the top-level route views in the Veracity Maps application.

---

## Route Pages

| Page Component | Route Path | Responsibility |
| :--- | :--- | :--- |
| **`HomePage.jsx`** | `/imports` (`/upload` redirects here) | General temporary dataset upload, inspection and removal. |
| **`OverlaysPage.jsx`** | `/overlays` | GeoJSON/GPKG/KML preparation map, layers, attributes, styles, vector editing and shared main-map references. |
| **`WorkspacePage.jsx`** | `/`, `/workspace`, `/datasets/:id/workspace` | Main map and records view with temporary configuration restoration. Vector import actions open GIS Overlays. |
| **`GeoreferencePage.jsx`**| `/datasets/:id/georeference` | Dual-pane Visual Georeferencer view supporting interactive GCP pairing, direct Google Maps `Lat, Lng` placement (Center + Ground Width/Rotation or NW/SE Corners), inline coordinate pairing/editing, live raster preview overlay, and publishing to workspace. |
