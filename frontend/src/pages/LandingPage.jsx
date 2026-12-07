import React, { useEffect, useState } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight, Check, Copy, Terminal } from "lucide-react"

// Hex color helpers for scroll-driven whole-page polarity interpolation
function hexToRgb(hex) {
  const clean = hex.replace("#", "")
  const num = parseInt(clean, 16)
  return [(num >> 16) & 255, (num >> 8) & 255, num & 255]
}

function lerpColor(hexA, hexB, t) {
  const clamped = Math.max(0, Math.min(1, t))
  const [r1, g1, b1] = hexToRgb(hexA)
  const [r2, g2, b2] = hexToRgb(hexB)
  const r = Math.round(r1 + (r2 - r1) * clamped)
  const g = Math.round(g1 + (g2 - g1) * clamped)
  const b = Math.round(b1 + (b2 - b1) * clamped)
  return `rgb(${r}, ${g}, ${b})`
}

// Compute light-register blend factor (0 = #0a0a0c dark, 1 = #efedef light)
function computePolarityFactor(progress) {
  // Dark on Hero & Comparison (0..0.28), cross-fade to Light across Formats/Features/Guide (0.35..0.72),
  // then cross-fade back to Dark for Closing & Footer (0.80..1.0)
  if (progress <= 0.24) return 0
  if (progress < 0.36) return (progress - 0.24) / 0.12
  if (progress <= 0.72) return 1
  if (progress < 0.84) return 1 - (progress - 0.72) / 0.12
  return 0
}

// Consistent 3D isometric tile marker: identical geometry, camera & lighting; one hue per section
function TileMarker({ top, left, right, label }) {
  return (
    <div className="flex items-center gap-3 mb-7">
      <svg
        width="28"
        height="28"
        viewBox="0 0 28 28"
        fill="none"
        aria-hidden="true"
        className="shrink-0"
      >
        <polygon points="14,2 26,8.5 14,15 2,8.5" fill={top} />
        <polygon points="2,8.5 14,15 14,26 2,19.5" fill={left} />
        <polygon points="26,8.5 14,15 14,26 26,19.5" fill={right} />
      </svg>
      <span
        className="text-[12px] uppercase tracking-[0.08em]"
        style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}
      >
        {label}
      </span>
    </div>
  )
}

function SectionHeader({ marker, titlePrimary, titleMuted, actionLabel, actionTo, actionHref }) {
  const actionClass =
    "inline-flex items-center gap-2 px-4 py-2.5 text-[14px] font-medium border transition-opacity hover:opacity-85 shrink-0 self-start md:self-end"
  const actionStyle = {
    backgroundColor: "var(--lp-btn-bg)",
    color: "var(--lp-btn-label)",
    borderColor: "var(--lp-hairline)",
  }

  return (
    <div className="mb-14">
      <TileMarker {...marker} />
      <div className="flex flex-col md:flex-row md:items-end justify-between gap-6">
        <h2
          className="font-medium tracking-[-0.03em] leading-[1.05] max-w-[920px]"
          style={{ fontSize: "clamp(38px, 4.2vw, 60px)" }}
        >
          <span>{titlePrimary} </span>
          <span style={{ color: "var(--lp-muted)" }}>{titleMuted}</span>
        </h2>
        {actionTo ? (
          <Link to={actionTo} className={actionClass} style={actionStyle}>
            <span>{actionLabel}</span>
            <ArrowUpRight className="size-4" />
          </Link>
        ) : actionHref ? (
          <a href={actionHref} className={actionClass} style={actionStyle}>
            <span>{actionLabel}</span>
            <ArrowUpRight className="size-4" />
          </a>
        ) : null}
      </div>
    </div>
  )
}

function FramedScreenshot({ src, alt, caption }) {
  return (
    <figure
      className="border p-3"
      style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
    >
      <img
        src={src}
        alt={alt}
        className="w-full block border"
        style={{ borderColor: "var(--lp-hairline)" }}
      />
      {caption && (
        <figcaption
          className="pt-3 text-[13px]"
          style={{ color: "var(--lp-muted)", fontFamily: "'JetBrains Mono', monospace" }}
        >
          {caption}
        </figcaption>
      )}
    </figure>
  )
}

const COMPARISON_ROWS = [
  {
    aspect: "Startup & Storage",
    veracity: "Single Go binary + React UI. Zero database; ephemeral session directories.",
    traditional: "Heavy desktop installer, project lockfiles, or cloud account sign-in.",
  },
  {
    aspect: "Unreferenced Rasters",
    veracity: "Built-in GCP point picker computes affine transforms and Slippy tiles.",
    traditional: "Separate georeferencer plugin, manual CRS dialogs, and sidecar exports.",
  },
  {
    aspect: "Base Layer Composition",
    veracity: "Switch OSM, Mappls SDK v3.0, and custom WMS/WMTS in one modal.",
    traditional: "Manual XML/TMS connection strings and per-layer projection debugging.",
  },
  {
    aspect: "Offline Tile Packaging",
    veracity: "Exports EPSG:3857 256×256 PNG tiles + Leaflet/MapLibre viewer + .mtmap.",
    traditional: "Multi-step tile pyramid scripts and separate HTML viewer assembly.",
  },
  {
    aspect: "Vector & CAD Formats",
    veracity: "Ingests GeoTIFF, SHP, GPKG, GeoJSON, KML, OSM, DXF, PDF, and MBTiles.",
    traditional: "Format-specific importers or commercial CAD interoperability extensions.",
  },
  {
    aspect: "Processing & Terrain",
    veracity: "Spatial join, buffer, clip, intersection, union, contours, slope, and hillshade.",
    traditional: "Scattered toolbox menus across multiple plugins and external scripts.",
  },
]

const FORMAT_MARKS = [
  { code: "GeoTIFF", detail: "COG, worldfile & PRJ sidecars", crs: "EPSG:3857 / 4326" },
  { code: "MapLibre GL", detail: "Hardware-accelerated vector & raster canvas", crs: "WebGL2" },
  { code: "MBTiles", detail: "SQLite tile pyramid read & reopen", crs: "XYZ / TMS" },
  { code: "GeoPackage", detail: "Multi-layer OGC vector & attribute tables", crs: "GPKG 1.2+" },
  { code: "Mappls WMS", detail: "India SDK v3.0 & composite WMS overlays", crs: "WMS 1.1.1 / WMTS" },
  { code: "DXF / SHP", detail: "CAD drawings, Shapefiles, KML & GeoJSON", crs: "GDAL / OGR" },
]

const FEATURE_ROWS = [
  {
    id: "ingestion",
    tag: "01 · INGESTION & GEOREFERENCING",
    title: "Drop any raster, CAD drawing, or vector archive.",
    body: "Veracity Maps inspects uploaded files on the Go backend, detects embedded GeoTIFF projection metadata or .pgw/.prj sidecars, and routes georeferenced layers straight to the map. Unreferenced PNGs, JPGs, or PDFs open in the control-point georeferencer so you can pin pixel coordinates to real-world longitudes and latitudes.",
    points: [
      "ZIP-slip safe archive extraction with automatic multi-file bundle detection",
      "Affine transformation matrix [a, -b, c, d, -e, f] with live RMS residual feedback",
      "Reopen saved .mtmap, .mbtiles, or project folders without re-uploading",
    ],
    image: "/guide/imports.png",
    caption: "FIG 02 — /import · Drag-and-drop dataset ingestion & project folder reopen",
  },
  {
    id: "baselayers",
    tag: "02 · BASE LAYER ENGINE",
    title: "Compose OpenStreetMap, Mappls v3.0, and custom WMS.",
    body: "Manage geographic reference layers from a dedicated Base Layer switcher. Pair the default global OpenStreetMap reference with Mappls India vector maps, composite Mappls + Ujjain CCTV WMS layers, or custom WMTS/XYZ endpoints with live bounding-box preview and opacity sliders.",
    points: [
      "Normalized WMS 1.1.1 GetMap URL parser with in-memory Bearer token vault",
      "Persistent local tile cache for fast pan/zoom across composite layers",
      "Strict [west, south, east, north] bounds alignment below all workspace overlays",
    ],
    image: "/guide/baselayers.png",
    caption: "FIG 03 — Base Layer Selection Modal · Provider cards, extent & live preview",
  },
  {
    id: "export",
    tag: "03 · OFFLINE TILE EXPORT",
    title: "Package self-contained Slippy tiles and offline viewers.",
    body: "Export your active workspace or custom base layer as a root-level EPSG:3857 256×256 PNG tile pyramid (Custom_Local_Tiles.zip) complete with metadata.json, tilemapresource.xml, leaflet.html, and index.html—or bundle everything into a portable .mtmap / XtraMapCache package.",
    points: [
      "Configurable min/max zoom levels and parallel worker pool (2–16 workers)",
      "Custom_Base_Layer.zip export for offline WMS/WMTS & Mappls composite regions",
      "Read-only shareable map links and ArcGIS REST tile URL generation",
    ],
    image: "/guide/export-modal.png",
    caption: "FIG 04 — Export Local Map · Custom Local Tiles ZIP & Base Layer tile downloader",
  },
]

const GUIDE_ITEMS = [
  {
    id: "guide-imports",
    step: "GUIDE 01",
    title: "Importing & Georeferencing Unreferenced Maps",
    summary:
      "Open /import to upload GeoTIFF, PNG, JPG, PDF, DXF, SHP, GPKG, GeoJSON, KML, or MBTiles. If no spatial reference is found, launch the Georeference view, place 3+ ground control points between image pixels and the reference map, and run the affine transform to generate Slippy tiles.",
    image: "/guide/imports.png",
    route: "/import",
    routeLabel: "Open /import",
  },
  {
    id: "guide-baselayers",
    step: "GUIDE 02",
    title: "Configuring Mappls Composite & Custom WMS Base Layers",
    summary:
      "In the Workspace Layers panel under Base Layer, click Change to open the Base Layer modal. Choose Global OpenStreetMap, Mappls India SDK v3.0, or register a custom WMS/WMTS URL. Composite layers render Mappls tiles beneath live WMS overlays with synchronized opacity.",
    image: "/guide/baselayers.png",
    route: "/workspace",
    routeLabel: "Open /workspace",
  },
  {
    id: "guide-overlays",
    step: "GUIDE 03",
    title: "Inspecting Overlays, Digitizing Features & Exporting",
    summary:
      "Use the top digitizing bar to draw points, lines, or polygons, edit vertices, and inspect attribute tables on /overlays. Open the right-hand Toolbox for Spatial Join, Buffer, Clip, Union, Contours, Slope, and Hillshade, then click Export Local Map to package offline tiles.",
    image: "/guide/overlays.png",
    route: "/overlays",
    routeLabel: "Open /overlays",
  },
]

export default function LandingPage() {
  const [lightMix, setLightMix] = useState(0)
  const [copiedCmd, setCopiedCmd] = useState("")
  const [platform, setPlatform] = useState("windows")

  useEffect(() => {
    const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches
    if (reduced) {
      setLightMix(0)
      return
    }

    let rafId = 0
    const updateScroll = () => {
      rafId = 0
      const maxScroll = Math.max(1, document.documentElement.scrollHeight - window.innerHeight)
      const progress = window.scrollY / maxScroll
      setLightMix(computePolarityFactor(progress))
    }

    const onScroll = () => {
      if (!rafId) {
        rafId = window.requestAnimationFrame(updateScroll)
      }
    }

    updateScroll()
    window.addEventListener("scroll", onScroll, { passive: true })
    window.addEventListener("resize", onScroll, { passive: true })
    return () => {
      window.removeEventListener("scroll", onScroll)
      window.removeEventListener("resize", onScroll)
      if (rafId) window.cancelAnimationFrame(rafId)
    }
  }, [])

  const themeVars = {
    "--lp-bg": lerpColor("#0a0a0c", "#efedef", lightMix),
    "--lp-surface": lerpColor("#121315", "#e4e2e4", lightMix),
    "--lp-hairline": lerpColor("#222325", "#ceccce", lightMix),
    "--lp-text": lerpColor("#faf8f9", "#040404", lightMix),
    "--lp-text-sec": lerpColor("#e5e5e4", "#1f1f23", lightMix),
    "--lp-muted": lerpColor("#d6d6d5", "#4a4a4e", lightMix),
    "--lp-btn-bg": lerpColor("#16161a", "#0a0a0c", lightMix),
    "--lp-btn-label": "#fcfcfd",
    "--lp-accent": "#05fa6f",
    fontFamily: "'Host Grotesk', 'Inter Variable', system-ui, sans-serif",
  }

  const platformCommands = {
    windows: "powershell -ExecutionPolicy Bypass -File scripts/start.ps1",
    macos: "chmod +x scripts/start.sh && ./scripts/start.sh",
    linux: "chmod +x scripts/start.sh && ./scripts/start.sh",
  }

  const handleCopy = (key, text) => {
    navigator.clipboard?.writeText(text).catch(() => {})
    setCopiedCmd(key)
    window.setTimeout(() => setCopiedCmd(""), 1800)
  }

  return (
    <div
      className="min-h-screen text-[16px] leading-[1.55] antialiased selection:bg-[#05fa6f] selection:text-[#040404]"
      style={{
        ...themeVars,
        backgroundColor: "var(--lp-bg)",
        color: "var(--lp-text)",
      }}
    >
      {/* 1. SITE HEADER: Brand row above full-width navigation */}
      <header className="border-b" style={{ borderColor: "var(--lp-hairline)" }}>
        <div className="max-w-[1376px] mx-auto px-6">
          <div
            className="flex flex-wrap items-center justify-between gap-4 py-4 border-b"
            style={{ borderColor: "var(--lp-hairline)" }}
          >
            <Link to="/" className="flex items-center gap-2.5 font-semibold text-[15px] tracking-[-0.01em]">
              <span className="size-[22px] bg-[#05fa6f] text-[#040404] grid place-items-center font-bold text-[13px]">
                V
              </span>
              <span>Veracity Maps</span>
            </Link>
            <span
              className="text-[12px] tracking-[0.04em]"
              style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}
            >
              STANDALONE GIS WORKSPACE · GO + GDAL + MAPLIBRE GL
            </span>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 py-3.5">
            <nav aria-label="Primary" className="flex flex-wrap items-center gap-6 md:gap-8 text-[14px] font-medium">
              <a href="#overview" className="hover:opacity-75 transition-opacity" style={{ color: "var(--lp-text-sec)" }}>
                Overview
              </a>
              <a href="#features" className="hover:opacity-75 transition-opacity" style={{ color: "var(--lp-text-sec)" }}>
                Features
              </a>
              <a href="#guide" className="hover:opacity-75 transition-opacity" style={{ color: "var(--lp-text-sec)" }}>
                In-Depth Guide
              </a>
              <Link to="/import" className="hover:opacity-75 transition-opacity" style={{ color: "var(--lp-text-sec)" }}>
                Imports
              </Link>
            </nav>

            <div className="flex items-center gap-3">
              <Link
                to="/import"
                className="px-4 py-2 text-[14px] font-medium border transition-opacity hover:opacity-85"
                style={{
                  backgroundColor: "var(--lp-btn-bg)",
                  color: "var(--lp-btn-label)",
                  borderColor: "var(--lp-hairline)",
                }}
              >
                Import Dataset
              </Link>
              <Link
                to="/workspace"
                className="px-4 py-2 text-[14px] font-semibold bg-[#05fa6f] text-[#040404] border border-[#05fa6f] transition-opacity hover:opacity-90"
              >
                Open Workspace
              </Link>
            </div>
          </div>
        </div>
      </header>

      <main className="max-w-[1376px] mx-auto px-6">
        {/* 2. HERO */}
        <section id="overview" className="pt-20 pb-20 lg:pt-[128px] lg:pb-[85px]">
          <TileMarker
            top="#05fa6f"
            left="#04b852"
            right="#027a36"
            label="01 · Standalone Spatial Workspace"
          />

          <h1
            className="font-medium tracking-[-0.03em] leading-[1.03] max-w-[1140px] mb-9"
            style={{ fontSize: "clamp(46px, 5.1vw, 74px)" }}
          >
            Georeference, tile, and inspect maps locally.{" "}
            <span style={{ color: "var(--lp-muted)" }}>No database, no cloud lock-in.</span>
          </h1>

          <div className="flex flex-wrap items-center justify-between gap-6 mb-12">
            <div className="flex flex-wrap items-center gap-3">
              <Link
                to="/workspace"
                className="px-5 py-3 text-[15px] font-semibold bg-[#05fa6f] text-[#040404] border border-[#05fa6f] transition-opacity hover:opacity-90"
              >
                Open Map Workspace
              </Link>
              <a
                href="#guide"
                className="px-5 py-3 text-[15px] font-medium border transition-opacity hover:opacity-85"
                style={{
                  backgroundColor: "var(--lp-btn-bg)",
                  color: "var(--lp-btn-label)",
                  borderColor: "var(--lp-hairline)",
                }}
              >
                Read the Full Guide
              </a>
            </div>

            <button
              type="button"
              onClick={() => handleCopy("hero", "./scripts/start.ps1")}
              className="flex items-center gap-4 px-4 py-2.5 border text-[13px] cursor-pointer transition-opacity hover:opacity-85"
              style={{
                backgroundColor: "var(--lp-surface)",
                borderColor: "var(--lp-hairline)",
                color: "var(--lp-text-sec)",
                fontFamily: "'JetBrains Mono', monospace",
              }}
              title="Copy local start command"
            >
              <span className="text-[#05fa6f]">$</span>
              <span>./scripts/start.ps1</span>
              {copiedCmd === "hero" ? (
                <Check className="size-3.5 text-[#05fa6f]" />
              ) : (
                <Copy className="size-3.5 opacity-60" />
              )}
            </button>
          </div>

          <div
            className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 border-t border-b mb-12"
            style={{ borderColor: "var(--lp-hairline)" }}
          >
            <div className="py-5 lg:pr-6 lg:border-r" style={{ borderColor: "var(--lp-hairline)" }}>
              <div className="text-[13px]" style={{ color: "var(--lp-muted)" }}>
                Architecture
              </div>
              <div className="text-[17px] font-medium mt-1">Zero-database Go + GDAL + MapLibre GL</div>
            </div>
            <div className="py-5 lg:px-6 lg:border-r" style={{ borderColor: "var(--lp-hairline)" }}>
              <div className="text-[24px] font-medium tracking-[-0.02em]">12+ Formats</div>
              <div className="text-[13px] mt-0.5" style={{ color: "var(--lp-muted)" }}>
                GeoTIFF, SHP, GPKG, DXF, PDF, MBTiles
              </div>
            </div>
            <div className="py-5 lg:px-6 lg:border-r" style={{ borderColor: "var(--lp-hairline)" }}>
              <div className="text-[24px] font-medium tracking-[-0.02em]">EPSG:3857</div>
              <div className="text-[13px] mt-0.5" style={{ color: "var(--lp-muted)" }}>
                256×256 Slippy &amp; offline tile export
              </div>
            </div>
            <div className="py-5 lg:pl-6">
              <div className="text-[24px] font-medium tracking-[-0.02em]">Mappls + WMS</div>
              <div className="text-[13px] mt-0.5" style={{ color: "var(--lp-muted)" }}>
                Composite India &amp; custom base layers
              </div>
            </div>
          </div>

          <FramedScreenshot
            src="/guide/workspace.png"
            alt="Veracity Maps Workspace showing three-group layer panel, MapLibre GL canvas, and GIS processing toolbox"
            caption="FIG 01 — /workspace · Live Map Workspace with Vector, Raster, Base Layer groups & Processing Toolbox"
          />
        </section>

        {/* 3. COMPARISON */}
        <section className="pt-20 pb-16 lg:pt-[128px] lg:pb-[85px]">
          <SectionHeader
            marker={{ top: "#38bdf8", left: "#0284c7", right: "#0369a1", label: "02 · Workflow Comparison" }}
            titlePrimary="Built for fast spatial delivery."
            titleMuted="Without desktop GIS overhead."
            actionLabel="Open Workspace"
            actionTo="/workspace"
          />

          <div
            className="border"
            style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
          >
            <div
              className="grid grid-cols-1 md:grid-cols-12 border-b text-[12px] uppercase tracking-[0.08em]"
              style={{ borderColor: "var(--lp-hairline)", fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}
            >
              <div className="md:col-span-3 px-6 py-4 md:border-r" style={{ borderColor: "var(--lp-hairline)" }}>
                Capability
              </div>
              <div className="md:col-span-5 px-6 py-4 md:border-r text-[#05fa6f]" style={{ borderColor: "var(--lp-hairline)" }}>
                Veracity Maps
              </div>
              <div className="md:col-span-4 px-6 py-4">Traditional Desktop GIS</div>
            </div>

            {COMPARISON_ROWS.map((row, idx) => (
              <div
                key={row.aspect}
                className={`grid grid-cols-1 md:grid-cols-12 ${idx < COMPARISON_ROWS.length - 1 ? "border-b" : ""}`}
                style={{ borderColor: "var(--lp-hairline)" }}
              >
                <div
                  className="md:col-span-3 px-6 py-5 font-medium md:border-r"
                  style={{ borderColor: "var(--lp-hairline)" }}
                >
                  {row.aspect}
                </div>
                <div
                  className="md:col-span-5 px-6 py-5 md:border-r"
                  style={{ borderColor: "var(--lp-hairline)", color: "var(--lp-text-sec)" }}
                >
                  {row.veracity}
                </div>
                <div className="md:col-span-4 px-6 py-5" style={{ color: "var(--lp-muted)" }}>
                  {row.traditional}
                </div>
              </div>
            ))}
          </div>

          <p className="mt-4 text-[13px]" style={{ color: "var(--lp-muted)" }}>
            Note: All processing runs locally against your active temporary session directory; existing storage/ and exports/ folders remain untouched.
          </p>
        </section>

        {/* 4. LOGO CLOUD (Supported Standards & Engines) */}
        <section className="pt-20 pb-16 lg:pt-[128px] lg:pb-[85px]">
          <SectionHeader
            marker={{ top: "#a78bfa", left: "#7c3aed", right: "#5b21b6", label: "03 · Supported Formats & Engines" }}
            titlePrimary="Open geospatial standards."
            titleMuted="Ready out of the box."
            actionLabel="Import a File"
            actionTo="/import"
          />

          <div
            className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 border-t border-l"
            style={{ borderColor: "var(--lp-hairline)" }}
          >
            {FORMAT_MARKS.map((item) => (
              <div
                key={item.code}
                className="p-8 border-r border-b flex flex-col justify-between min-h-[164px]"
                style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
              >
                <div className="flex items-center justify-between gap-4">
                  <span className="text-[22px] font-medium tracking-[-0.02em]">{item.code}</span>
                  <span
                    className="text-[11px] px-2 py-0.5 border"
                    style={{
                      borderColor: "var(--lp-hairline)",
                      color: "var(--lp-muted)",
                      fontFamily: "'JetBrains Mono', monospace",
                    }}
                  >
                    {item.crs}
                  </span>
                </div>
                <p className="text-[14px] mt-6" style={{ color: "var(--lp-muted)" }}>
                  {item.detail}
                </p>
              </div>
            ))}
          </div>

          <p className="mt-4 text-[13px]" style={{ color: "var(--lp-muted)" }}>
            Powered by GDAL/OGR, MapLibre GL v6, and an in-memory Go session repository.
          </p>
        </section>

        {/* 5. FEATURES (3 alternating image & text rows) */}
        <section id="features" className="pt-20 pb-16 lg:pt-[128px] lg:pb-[85px]">
          <SectionHeader
            marker={{ top: "#f59e0b", left: "#d97706", right: "#b45309", label: "04 · Core Capabilities" }}
            titlePrimary="From raw upload to offline map."
            titleMuted="Three focused stages."
            actionLabel="Try Imports"
            actionTo="/import"
          />

          <div className="space-y-24">
            {FEATURE_ROWS.map((feat, idx) => {
              const reversed = idx % 2 === 1
              return (
                <div
                  key={feat.id}
                  className="grid grid-cols-1 lg:grid-cols-12 gap-10 lg:gap-12 items-center"
                >
                  <div className={`lg:col-span-5 ${reversed ? "lg:order-2" : "lg:order-1"}`}>
                    <div
                      className="text-[12px] uppercase tracking-[0.08em] mb-3"
                      style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}
                    >
                      {feat.tag}
                    </div>
                    <h3 className="text-[30px] md:text-[34px] font-medium tracking-[-0.02em] leading-[1.12] mb-4">
                      {feat.title}
                    </h3>
                    <p className="mb-6" style={{ color: "var(--lp-text-sec)" }}>
                      {feat.body}
                    </p>
                    <ul className="space-y-3 border-t pt-5" style={{ borderColor: "var(--lp-hairline)" }}>
                      {feat.points.map((pt) => (
                        <li key={pt} className="flex items-start gap-3 text-[14px]" style={{ color: "var(--lp-muted)" }}>
                          <span className="size-1.5 bg-[#05fa6f] mt-2 shrink-0" />
                          <span>{pt}</span>
                        </li>
                      ))}
                    </ul>
                  </div>

                  <div className={`lg:col-span-7 ${reversed ? "lg:order-1" : "lg:order-2"}`}>
                    <FramedScreenshot src={feat.image} alt={feat.title} caption={feat.caption} />
                  </div>
                </div>
              )
            })}
          </div>
        </section>

        {/* 6. DOWNLOAD / LOCAL SETUP */}
        <section className="pt-20 pb-16 lg:pt-[128px] lg:pb-[85px]">
          <SectionHeader
            marker={{ top: "#ec4899", left: "#db2777", right: "#9d174d", label: "05 · Local Runtime" }}
            titlePrimary="Run locally in one command."
            titleMuted="Windows, macOS, and Linux."
            actionLabel="Open Workspace"
            actionTo="/workspace"
          />

          <div
            className="grid grid-cols-1 lg:grid-cols-12 border"
            style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
          >
            <div className="lg:col-span-7 p-8 lg:border-r flex flex-col justify-between gap-6" style={{ borderColor: "var(--lp-hairline)" }}>
              <div>
                <div className="flex items-center gap-2 text-[13px] mb-3" style={{ color: "var(--lp-muted)", fontFamily: "'JetBrains Mono', monospace" }}>
                  <Terminal className="size-4 text-[#05fa6f]" />
                  <span>START BACKEND &amp; WORKSPACE UI</span>
                </div>
                <div
                  className="p-4 border flex items-center justify-between gap-4"
                  style={{ backgroundColor: "var(--lp-bg)", borderColor: "var(--lp-hairline)", fontFamily: "'JetBrains Mono', monospace" }}
                >
                  <code className="text-[14px] break-all">{platformCommands[platform]}</code>
                  <button
                    type="button"
                    onClick={() => handleCopy("dl", platformCommands[platform])}
                    className="px-3 py-1.5 border text-[12px] shrink-0 cursor-pointer"
                    style={{ backgroundColor: "var(--lp-btn-bg)", color: "var(--lp-btn-label)", borderColor: "var(--lp-hairline)" }}
                  >
                    {copiedCmd === "dl" ? "Copied" : "Copy"}
                  </button>
                </div>
              </div>
              <p className="text-[14px]" style={{ color: "var(--lp-muted)" }}>
                Requires Go 1.22+, Node 20+, and GDAL on PATH for raster reprojection and terrain analysis.
              </p>
            </div>

            <div className="lg:col-span-5 grid grid-cols-1 divide-y" style={{ borderColor: "var(--lp-hairline)" }}>
              {[
                { id: "windows", name: "Windows (PowerShell)", note: "Uses scripts/start.ps1 & cmd.exe npm wrapper" },
                { id: "macos", name: "macOS (Homebrew GDAL)", note: "Uses scripts/start.sh with zsh/bash" },
                { id: "linux", name: "Linux (Debian / Ubuntu)", note: "Uses scripts/start.sh with libgdal-dev" },
              ].map((plat) => {
                const active = platform === plat.id
                return (
                  <button
                    key={plat.id}
                    type="button"
                    onClick={() => setPlatform(plat.id)}
                    className="p-6 text-left flex items-center justify-between gap-4 cursor-pointer transition-colors"
                    style={{
                      backgroundColor: active ? "var(--lp-bg)" : "transparent",
                      borderColor: "var(--lp-hairline)",
                    }}
                  >
                    <div>
                      <div className="font-medium text-[16px] flex items-center gap-2">
                        {active && <span className="size-2 bg-[#05fa6f]" />}
                        <span>{plat.name}</span>
                      </div>
                      <div className="text-[13px] mt-1" style={{ color: "var(--lp-muted)" }}>
                        {plat.note}
                      </div>
                    </div>
                    <span
                      className="text-[12px]"
                      style={{ fontFamily: "'JetBrains Mono', monospace", color: active ? "#05fa6f" : "var(--lp-muted)" }}
                    >
                      {active ? "SELECTED" : "SELECT"}
                    </span>
                  </button>
                )
              })}
            </div>
          </div>
        </section>

        {/* 7. IN-DEPTH TOOL GUIDE (Blog Index structure: 1 featured + 3 deep dives) */}
        <section id="guide" className="pt-20 pb-16 lg:pt-[128px] lg:pb-[85px]">
          <SectionHeader
            marker={{ top: "#05fa6f", left: "#10b981", right: "#047857", label: "06 · In-Depth Tool Guide" }}
            titlePrimary="Complete walkthrough."
            titleMuted="Every panel, tool, and export."
            actionLabel="Launch /workspace"
            actionTo="/workspace"
          />

          {/* Featured Guide: Full Workspace Architecture */}
          <article
            className="grid grid-cols-1 lg:grid-cols-12 border mb-10"
            style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
          >
            <div className="lg:col-span-7 p-4 lg:border-r" style={{ borderColor: "var(--lp-hairline)" }}>
              <img
                src="/guide/workspace.png"
                alt="Full Veracity Maps Workspace interface"
                className="w-full block border"
                style={{ borderColor: "var(--lp-hairline)" }}
              />
            </div>
            <div className="lg:col-span-5 p-8 flex flex-col justify-between gap-6">
              <div>
                <div
                  className="text-[12px] uppercase tracking-[0.08em] mb-3 text-[#05fa6f]"
                  style={{ fontFamily: "'JetBrains Mono', monospace" }}
                >
                  FEATURED GUIDE · WORKSPACE ANATOMY
                </div>
                <h3 className="text-[28px] font-medium tracking-[-0.02em] leading-[1.15] mb-4">
                  Understanding the Three-Group Layer Stack &amp; GIS Toolbox
                </h3>
                <p className="text-[15px] mb-5" style={{ color: "var(--lp-text-sec)" }}>
                  The `/workspace` canvas organizes every map into three strict z-order groups: Vector Layer (top),
                  Raster Layer (middle), and Base Layer (bottom). Toggle `Vector Top` or `Raster Top`, adjust per-layer
                  opacity, digitize points/lines/polygons from the top toolbar, and run GDAL or vector algorithms from
                  the right-hand Toolbox.
                </p>
                <div className="grid grid-cols-2 gap-3 text-[13px] pt-4 border-t" style={{ borderColor: "var(--lp-hairline)" }}>
                  <div>
                    <div className="font-medium">Left Panel</div>
                    <div style={{ color: "var(--lp-muted)" }}>3-group layers, visibility &amp; opacity</div>
                  </div>
                  <div>
                    <div className="font-medium">Bottom Bar</div>
                    <div style={{ color: "var(--lp-muted)" }}>Live Coord, Scale, Zoom &amp; EPSG:4326</div>
                  </div>
                </div>
              </div>
              <Link
                to="/workspace"
                className="inline-flex items-center gap-2 text-[14px] font-medium hover:opacity-80"
                style={{ color: "var(--lp-text)" }}
              >
                <span>Open /workspace now</span>
                <ArrowUpRight className="size-4 text-[#05fa6f]" />
              </Link>
            </div>
          </article>

          {/* 3 Deep-Dive Guide Cards */}
          <div className="grid grid-cols-1 lg:grid-cols-3 gap-6">
            {GUIDE_ITEMS.map((item) => (
              <article
                key={item.id}
                className="border flex flex-col justify-between"
                style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
              >
                <div>
                  <div className="p-3 border-b" style={{ borderColor: "var(--lp-hairline)" }}>
                    <img
                      src={item.image}
                      alt={item.title}
                      className="w-full aspect-[16/10] object-cover object-top block border"
                      style={{ borderColor: "var(--lp-hairline)" }}
                    />
                  </div>
                  <div className="p-6">
                    <div
                      className="text-[11px] uppercase tracking-[0.08em] mb-2"
                      style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}
                    >
                      {item.step}
                    </div>
                    <h4 className="text-[20px] font-medium tracking-[-0.015em] leading-[1.2] mb-3">
                      {item.title}
                    </h4>
                    <p className="text-[14px]" style={{ color: "var(--lp-muted)" }}>
                      {item.summary}
                    </p>
                  </div>
                </div>
                <div className="px-6 py-4 border-t" style={{ borderColor: "var(--lp-hairline)" }}>
                  <Link
                    to={item.route}
                    className="inline-flex items-center gap-2 text-[14px] font-medium hover:opacity-80"
                  >
                    <span>{item.routeLabel}</span>
                    <ArrowUpRight className="size-4 text-[#05fa6f]" />
                  </Link>
                </div>
              </article>
            ))}
          </div>
        </section>

        {/* 8. CLOSING */}
        <section className="pt-20 pb-20 lg:pt-[128px] lg:pb-[85px]">
          <div
            className="border p-10 md:p-16 text-center"
            style={{ backgroundColor: "var(--lp-surface)", borderColor: "var(--lp-hairline)" }}
          >
            <div className="flex justify-center">
              <TileMarker
                top="#05fa6f"
                left="#04b852"
                right="#027a36"
                label="07 · Start Mapping"
              />
            </div>
            <h2
              className="font-medium tracking-[-0.03em] leading-[1.06] max-w-[780px] mx-auto mb-5"
              style={{ fontSize: "clamp(36px, 4.4vw, 60px)" }}
            >
              Ready to open your first map?{" "}
              <span style={{ color: "var(--lp-muted)" }}>Start in seconds.</span>
            </h2>
            <p className="max-w-[560px] mx-auto mb-8" style={{ color: "var(--lp-muted)" }}>
              Jump straight into the interactive MapLibre workspace or import a GeoTIFF, CAD drawing, or MBTiles archive.
            </p>
            <div className="flex flex-wrap items-center justify-center gap-3">
              <Link
                to="/workspace"
                className="px-6 py-3 text-[15px] font-semibold bg-[#05fa6f] text-[#040404] border border-[#05fa6f] transition-opacity hover:opacity-90"
              >
                Open Map Workspace
              </Link>
              <Link
                to="/import"
                className="px-6 py-3 text-[15px] font-medium border transition-opacity hover:opacity-85"
                style={{
                  backgroundColor: "var(--lp-btn-bg)",
                  color: "var(--lp-btn-label)",
                  borderColor: "var(--lp-hairline)",
                }}
              >
                Import Dataset
              </Link>
            </div>
          </div>
        </section>
      </main>

      {/* 9. FOOTER */}
      <footer className="border-t pt-16 pb-12" style={{ borderColor: "var(--lp-hairline)" }}>
        <div className="max-w-[1376px] mx-auto px-6">
          <div className="grid grid-cols-1 md:grid-cols-12 gap-10 pb-12 border-b" style={{ borderColor: "var(--lp-hairline)" }}>
            <div className="md:col-span-5">
              <div className="flex items-center gap-2.5 font-semibold text-[16px] mb-3">
                <span className="size-[22px] bg-[#05fa6f] text-[#040404] grid place-items-center font-bold text-[13px]">
                  V
                </span>
                <span>Veracity Maps</span>
              </div>
              <p className="text-[14px] max-w-[360px]" style={{ color: "var(--lp-muted)" }}>
                Local-first spatial workspace for raster georeferencing, Slippy tile generation, Mappls composite base layers, and offline GIS delivery.
              </p>
            </div>

            <div className="md:col-span-2 space-y-2.5 text-[14px]">
              <div className="text-[12px] uppercase tracking-[0.08em] mb-3" style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}>
                Workspace
              </div>
              <div><Link to="/workspace" className="hover:opacity-75">Map Workspace</Link></div>
              <div><Link to="/import" className="hover:opacity-75">Import Dataset</Link></div>
              <div><Link to="/overlays" className="hover:opacity-75">GIS Overlays</Link></div>
            </div>

            <div className="md:col-span-2 space-y-2.5 text-[14px]">
              <div className="text-[12px] uppercase tracking-[0.08em] mb-3" style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}>
                Guide
              </div>
              <div><a href="#overview" className="hover:opacity-75">Overview</a></div>
              <div><a href="#features" className="hover:opacity-75">Core Features</a></div>
              <div><a href="#guide" className="hover:opacity-75">Step-by-Step Guide</a></div>
            </div>

            <div className="md:col-span-3 space-y-2.5 text-[14px]">
              <div className="text-[12px] uppercase tracking-[0.08em] mb-3" style={{ fontFamily: "'JetBrains Mono', monospace", color: "var(--lp-muted)" }}>
                Repository
              </div>
              <div>
                <a
                  href="https://github.com/malikharman0823/veracity-maps"
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1.5 hover:opacity-75"
                >
                  <span>GitHub · veracity-maps</span>
                  <ArrowUpRight className="size-3.5" />
                </a>
              </div>
              <div className="text-[13px]" style={{ color: "var(--lp-muted)" }}>
                Go 1.22+ · React 19 · MapLibre GL
              </div>
            </div>
          </div>

          <div className="pt-8 flex flex-wrap items-center justify-between gap-4 text-[13px]" style={{ color: "var(--lp-muted)" }}>
            <span>© {new Date().getFullYear()} Veracity Maps. Standalone local-first GIS workspace.</span>
            <span>All coordinates conform to EPSG:3857 / EPSG:4326 [west, south, east, north].</span>
          </div>
        </div>
      </footer>
    </div>
  )
}
