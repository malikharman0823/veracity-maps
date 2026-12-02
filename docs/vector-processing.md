# Vector Processing

Vector overlays in Veracity Maps support spatial analysis and editing via `pyogrio`, `shapely`, `geopandas`, and in-memory `MemoryGISRepository`:

- **Spatial Operations (`POST /api/analysis/*`):** Buffer, intersection, union, difference, clip, dissolve, symmetrical difference, spatial join, proximity/distance matrix, nearest facility, topology validation/repair, and KDE heatmap.
- **Editing:** Create, update, delete features, vertex editing, attribute table search/filter/sort/pagination, and MapLibre styling.
