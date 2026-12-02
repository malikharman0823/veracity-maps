# Offline Viewing & Browser Cache Storage

Veracity Maps supports offline viewing of shared maps and application assets using:

1. **Service Worker ([`frontend/public/sw.js`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/public/sw.js))**: Versioned caches (`veracity-maps-shell-v1`, `veracity-maps-offline-v1`) serving the app shell and cached `/shared/*` resources when offline.
2. **Cache Storage + IndexedDB ([`frontend/src/lib/offlineCache.js`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src/lib/offlineCache.js))**:
   - `saveMapOffline(shareId, name, onProgress)` caches the manifest, `.mtmap` package, overlays, and raster resources into Cache Storage and records size/timestamp metadata in `veracity_maps_offline_db`.
   - `listOfflineMaps()`, `removeOfflineMap(shareId)`, and `clearAllOfflineMaps()` manage cached maps.

> **Browser Storage Limitation:** Browser Cache Storage and IndexedDB can be evicted by the browser under storage pressure. Always keep the downloadable `.mtmap` package as the reliable offline backup.
