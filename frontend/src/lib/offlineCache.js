export const OFFLINE_MAPS_CACHE = "veracity-maps-offline-v1"
const IDB_NAME = "veracity_maps_offline_db"
const IDB_STORE = "offline_maps"

function openOfflineDB() {
  return new Promise((resolve, reject) => {
    if (typeof indexedDB === "undefined") {
      reject(new Error("IndexedDB is not available"))
      return
    }
    const req = indexedDB.open(IDB_NAME, 1)
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(IDB_STORE)) {
        db.createObjectStore(IDB_STORE, { keyPath: "id" })
      }
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error || new Error("Failed opening IndexedDB"))
  })
}

export function buildOfflineResourceUrls(shareId, manifest, apiBase = "") {
  const base = String(apiBase || "").replace(/\/+$/, "")
  const urls = [
    `${base}/shared/${encodeURIComponent(shareId)}`,
    `${base}/shared/${encodeURIComponent(shareId)}/package.mtmap`,
  ]
  const overlays = Array.isArray(manifest?.overlays) ? manifest.overlays : []
  for (const ov of overlays) {
    if (ov?.resource_path) {
      urls.push(`${base}/shared/${encodeURIComponent(shareId)}/${ov.resource_path}`)
    }
  }
  const rasters = Array.isArray(manifest?.rasters) ? manifest.rasters : []
  for (const r of rasters) {
    if (r?.resource_path) {
      urls.push(`${base}/shared/${encodeURIComponent(shareId)}/${r.resource_path}`)
    }
  }
  return Array.from(new Set(urls))
}

export function formatBytes(bytes) {
  const n = Number(bytes) || 0
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / (1024 * 1024)).toFixed(2)} MB`
}

export async function listOfflineMaps() {
  try {
    const db = await openOfflineDB()
    return await new Promise((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, "readonly")
      const store = tx.objectStore(IDB_STORE)
      const req = store.getAll()
      req.onsuccess = () => resolve(req.result || [])
      req.onerror = () => reject(req.error)
    })
  } catch {
    return []
  }
}

export async function saveMapOffline(shareId, name, onProgress, apiBase = "") {
  if (typeof caches === "undefined") {
    throw new Error("Browser Cache Storage is unavailable in this context")
  }
  const base = String(apiBase || "").replace(/\/+$/, "")
  const manifestRes = await fetch(`${base}/shared/${encodeURIComponent(shareId)}`)
  if (!manifestRes.ok) {
    throw new Error("Failed to fetch shared map manifest")
  }
  const manifest = await manifestRes.clone().json()
  const urls = buildOfflineResourceUrls(shareId, manifest, base)
  const cache = await caches.open(OFFLINE_MAPS_CACHE)

  let totalBytes = 0
  for (let i = 0; i < urls.length; i += 1) {
    const u = urls[i]
    const res = await fetch(u)
    if (res.ok) {
      const cloned = res.clone()
      const buf = await cloned.arrayBuffer()
      totalBytes += buf.byteLength
      await cache.put(u, res)
    }
    if (typeof onProgress === "function") {
      onProgress({
        completed: i + 1,
        total: urls.length,
        percent: Math.round(((i + 1) / urls.length) * 100),
        bytes: totalBytes,
      })
    }
  }

  const record = {
    id: shareId,
    name: name || manifest?.name || shareId,
    cached_at: new Date().toISOString(),
    size_bytes: totalBytes,
    resource_urls: urls,
  }
  const db = await openOfflineDB()
  await new Promise((resolve, reject) => {
    const tx = db.transaction(IDB_STORE, "readwrite")
    tx.objectStore(IDB_STORE).put(record)
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
  return record
}

export async function removeOfflineMap(shareId) {
  const maps = await listOfflineMaps()
  const target = maps.find((m) => m.id === shareId)
  if (typeof caches !== "undefined" && target?.resource_urls) {
    const cache = await caches.open(OFFLINE_MAPS_CACHE)
    await Promise.all(target.resource_urls.map((u) => cache.delete(u)))
  }
  const db = await openOfflineDB()
  await new Promise((resolve, reject) => {
    const tx = db.transaction(IDB_STORE, "readwrite")
    tx.objectStore(IDB_STORE).delete(shareId)
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
}

export async function clearAllOfflineMaps() {
  if (typeof caches !== "undefined") {
    await caches.delete(OFFLINE_MAPS_CACHE)
  }
  const db = await openOfflineDB()
  await new Promise((resolve, reject) => {
    const tx = db.transaction(IDB_STORE, "readwrite")
    tx.objectStore(IDB_STORE).clear()
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
}

export async function readCachedManifest(shareId, apiBase = "") {
  if (typeof caches === "undefined") return null
  const base = String(apiBase || "").replace(/\/+$/, "")
  const url = `${base}/shared/${encodeURIComponent(shareId)}`
  const cache = await caches.open(OFFLINE_MAPS_CACHE)
  const hit = (await cache.match(url)) || (await cache.match(`/shared/${encodeURIComponent(shareId)}`))
  if (!hit) return null
  return hit.json()
}
