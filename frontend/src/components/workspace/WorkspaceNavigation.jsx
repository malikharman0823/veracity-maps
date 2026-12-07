import React from "react"
import { Link, useLocation } from "react-router-dom"
import { Button } from "@/components/ui/button"

export default function WorkspaceNavigation({ onNavigateToOverlays }) {
  const { pathname } = useLocation()
  const overlaysActive = pathname === "/overlays"
  const mapActive = !overlaysActive && (pathname.startsWith("/workspace") || /^\/datasets\/[^/]+\/workspace/.test(pathname))

  return (
    <nav
      aria-label="Workspaces"
      className="flex shrink-0 items-center gap-1.5 border-b border-neutral-300 bg-white px-2.5 py-1.5 dark:border-[#2e2e2e] dark:bg-[#1c1c1c]"
    >
      <Button asChild variant="ghost" size="xs" className="text-neutral-600 dark:text-neutral-300">
        <Link to="/">Home</Link>
      </Button>
      <Button
        asChild
        variant={mapActive ? "default" : "ghost"}
        size="xs"
        className={mapActive ? "bg-[#3ecf8e] text-[#141414] hover:bg-[#24b47e]" : "text-neutral-600 dark:text-neutral-300"}
      >
        <Link to="/workspace" aria-current={mapActive ? "page" : undefined}>
          Map Workspace
        </Link>
      </Button>
      <Button
        asChild
        variant={overlaysActive ? "default" : "ghost"}
        size="xs"
        className={overlaysActive ? "bg-[#3ecf8e] text-[#141414] hover:bg-[#24b47e]" : "text-neutral-600 dark:text-neutral-300"}
      >
        <Link to="/overlays" aria-current={overlaysActive ? "page" : undefined} onClick={onNavigateToOverlays}>
          GIS Overlays
        </Link>
      </Button>
      <Button asChild variant="ghost" size="xs" className="text-neutral-600 dark:text-neutral-300">
        <Link to="/import">Imports</Link>
      </Button>
    </nav>
  )
}
