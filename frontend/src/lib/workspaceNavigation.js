export function safeWorkspaceReturn(value, datasetId) {
  const fallback = `/datasets/${datasetId}/workspace?view=database`
  if (!value || typeof value !== "string") return fallback
  if (value.startsWith("//") || value.includes("://")) return fallback
  const pathname = value.split(/[?#]/, 1)[0]
  if (pathname === "/workspace" || pathname.startsWith("/workspace/") || /^\/datasets\/[^/]+\/workspace\/?$/.test(pathname)) {
    return value
  }
  return fallback
}

export function resolveActiveWorkspaceDataset(routeDatasetId, georeferencedDatasetId, savedDatasetId) {
  return routeDatasetId || georeferencedDatasetId || savedDatasetId || null
}
