# Feature status

| Area | Current status |
| --- | --- |
| Anonymous launch | Direct map editor; no account UI |
| Temporary map configuration | Name, selected dataset, members, camera, order and view restore during the active session |
| Temporary cleanup | Scoped state/file cleanup, idle expiration, running-worker and shared-source protection |
| Raster, GCP, PDF/CAD, vector, terrain, floors, icons | Existing implementations retained; complete standalone acceptance remains open |
| Dataset management | Temporary imports, inspection and removal; no personal archive |
| Export | Existing local XYZ ZIP retained; excludes point annotations and is not the final project package |
| Dedicated overlay editor | `/overlays`: strict GeoJSON/GPKG/KML import, vector tools, attributes, styles and shared main-map references; see `gis-overlays.md` |
| Portable `.mtmap` reopening | Outstanding |
| Public package sharing | Outstanding |
| Browser offline storage/service worker | Outstanding |
| Backend legacy dependency removal | Outstanding; SQL/account modules remain for regression consumers |

Verification evidence and limitations are in `FINAL_QA_REPORT.md` at the root.
