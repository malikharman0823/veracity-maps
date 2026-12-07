# DESIGN.md — Veracity Maps Landing & Guide

## Palette
- **Dark register**: Page ground `#0a0a0c`, raised surface / alternate ground `#121315`, hairline `#222325`.
- **Light register (scroll-fade target)**: Ground `#efedef`, surface `#e5e3e5`, hairline `#d2d0d2`, ink `#040404`.
- **Dark register ink**: Primary `#faf8f9`, secondary `#e5e5e4`, muted `#d6d6d5`.
- **Accent**: `#05fa6f` (used strictly for primary action emphasis and imagery highlights).
- **Primary action**: Fill `#16161a`, label `#fcfcfd`, `1px solid #222325` (or `#05fa6f` accent CTA).

## Typography
- **Font family**: `Host Grotesk` for both display and body.
- **Display**: `74px` at `>=1440px`, `56px` at `390px`, weight `500`, tight leading (`1.04`). Second half of display headlines uses muted ink.
- **Body**: `16px`, weight `400`, leading `1.55`. Monospace (`JetBrains Mono`) for coordinates, CRS codes, and CLI commands.

## Layout, Spacing & Corners
- **Container**: `1376px` max-width, `24px` horizontal page margin at all widths.
- **Band padding**: `128px` top / `85px` bottom on desktop (`1440px`); `85px` top / `64px` bottom on mobile (`390px`).
- **Corners**: Sharp `0px` on surfaces, panels, frames, and controls.
- **Dividers**: None between bands; structure relies on spacing, hairlines inside grids/cards, and scroll-driven ground polarity.

## Imagery & Mechanisms
- **Imagery**: Framed real product screenshots (`/guide/workspace.png`, `/guide/imports.png`, `/guide/baselayers.png`, `/guide/export-modal.png`, `/guide/overlays.png`) with `1px solid #222325` sharp frames.
- **Actions beside headings**: Every non-hero, non-closing section opens with a two-line display heading on the left and a single small action pinned to the right end of the heading's last line.
- **3D section markers**: Consistent isometric tile marker (identical geometry, camera angle, and lighting) with one section-specific hue per chapter.
- **Colour fade on scroll**: Whole-page background and ink interpolate smoothly between `#0a0a0c` (dark) and `#efedef` (light) bound to scroll progress.
