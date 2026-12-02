import React from "react"
import { Link, useLocation } from "react-router-dom"

export default function WorkspaceNavigation({ onNavigateToOverlays }) {
  const { pathname } = useLocation()
  const mapActive = pathname !== "/overlays"
  const linkClass = (active) =>
    `rounded px-2.5 py-1 text-xs font-semibold ${active
      ? "bg-emerald-100 text-emerald-950 dark:bg-emerald-950 dark:text-emerald-200"
      : "text-neutral-600 hover:bg-neutral-100 dark:text-neutral-300 dark:hover:bg-neutral-800"}`

  return (
    <nav aria-label="Workspaces" className="flex shrink-0 items-center gap-1 border-b border-neutral-300 bg-white px-2 py-1 dark:border-neutral-700 dark:bg-neutral-900">
      <Link to="/" className={linkClass(mapActive)} aria-current={mapActive ? "page" : undefined}>Map Workspace</Link>
      <Link to="/overlays" className={linkClass(!mapActive)} aria-current={!mapActive ? "page" : undefined} onClick={onNavigateToOverlays}>GIS Overlays</Link>
    </nav>
  )
}
