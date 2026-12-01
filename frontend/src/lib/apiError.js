/**
 * Normalizes backend error.details (which may be a string, array, or structured object
 * such as { dataset_id, referenced_layers } on 409 Conflict) into a safe string for React rendering.
 */
export function formatApiErrorDetails(details, fallback = "") {
  if (!details) return fallback
  if (typeof details === "string") return details
  if (Array.isArray(details)) {
    return details.map((d) => formatApiErrorDetails(d, "")).filter(Boolean).join("; ") || fallback
  }
  if (typeof details === "object") {
    if (details.referenced_layers !== undefined) {
      const count = Number(details.referenced_layers)
      const dsLabel = details.dataset_id ? `Dataset "${details.dataset_id}"` : "This dataset"
      return `${dsLabel} is still referenced by ${Number.isFinite(count) ? count : details.referenced_layers} active map layer(s). Remove those layers first.`
    }
    const parts = Object.entries(details)
      .filter(([, v]) => v !== undefined && v !== null && v !== "")
      .map(([k, v]) => `${k}: ${typeof v === "object" ? JSON.stringify(v) : String(v)}`)
    return parts.join(", ") || fallback
  }
  return String(details)
}
