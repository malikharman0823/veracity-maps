const SHELL_CACHE = "veracity-maps-shell-v1"
const OFFLINE_MAPS_CACHE = "veracity-maps-offline-v1"

const SHELL_ASSETS = ["/", "/index.html"]

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches.open(SHELL_CACHE).then((cache) => cache.addAll(SHELL_ASSETS).catch(() => undefined)),
  )
  self.skipWaiting()
})

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(
        keys
          .filter((k) => k !== SHELL_CACHE && k !== OFFLINE_MAPS_CACHE)
          .map((k) => caches.delete(k)),
      ),
    ),
  )
  self.clients.claim()
})

self.addEventListener("fetch", (event) => {
  const { request } = event
  if (request.method !== "GET") return
  const url = new URL(request.url)

  // Never intercept backend API, ArcGIS REST, or tile endpoints
  if (url.pathname.startsWith("/arcgis/") || url.pathname.startsWith("/api/") || url.pathname.startsWith("/tiles/")) {
    return
  }

  // Serve cached offline shared map resources first when offline
  if (url.pathname.startsWith("/shared/") || url.pathname.startsWith("/assets/") || url.pathname.startsWith("/icons/")) {
    event.respondWith(
      caches.open(OFFLINE_MAPS_CACHE).then(async (offlineCache) => {
        const cached = await offlineCache.match(request)
        if (cached) return cached
        try {
          return await fetch(request)
        } catch {
          const shellCache = await caches.open(SHELL_CACHE)
          return (await shellCache.match(request)) || Response.error()
        }
      }),
    )
    return
  }

  // App-shell navigation fallback when offline
  if (request.mode === "navigate") {
    event.respondWith(
      fetch(request).catch(async () => {
        const cache = await caches.open(SHELL_CACHE)
        return (await cache.match("/index.html")) || (await cache.match("/")) || Response.error()
      }),
    )
  }
})
