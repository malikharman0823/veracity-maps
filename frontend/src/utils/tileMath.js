export function calculateTileBreakdown(bounds, minZoom, maxZoom) {
  if (!Array.isArray(bounds) || bounds.length !== 4) {
    return { total: 0, perZoom: [] }
  }
  const [w, s, e, n] = bounds.map(Number)
  if ([w, s, e, n].some((v) => Number.isNaN(v)) || w >= e || s >= n) {
    return { total: 0, perZoom: [] }
  }
  if (minZoom < 0 || maxZoom > 21 || minZoom > maxZoom) {
    return { total: 0, perZoom: [] }
  }

  const latClamp = (lat) => Math.max(-85.05112878, Math.min(85.05112878, lat))
  let total = 0
  const perZoom = []

  for (let z = minZoom; z <= maxZoom; z++) {
    const scale = Math.pow(2, z)
    const x0 = Math.floor(((w + 180) / 360) * scale)
    const x1 = Math.floor(((e + 180) / 360) * scale)
    const toY = (lat) => {
      const r = (latClamp(lat) * Math.PI) / 180
      return Math.floor(((1 - Math.asinh(Math.tan(r)) / Math.PI) / 2) * scale)
    }
    const y0 = toY(n)
    const y1 = toY(s)
    const count = (Math.max(x0, x1) - Math.min(x0, x1) + 1) * (Math.max(y0, y1) - Math.min(y0, y1) + 1)
    total += count
    perZoom.push({ zoom: z, count })
  }

  return { total, perZoom }
}
