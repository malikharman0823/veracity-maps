# API Route Coverage Report

**Total Dispatch Points in `backend/api/router.go`:** 272 (see [`api-route-inventory.md`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/api-route-inventory.md)).

## Summary by Route Group

| Route Group | Paths / Prefixes | Aliases Tested | Auth / IDOR Tested | Outcome |
|---|---|---|---|---|
| Health | `/health`, `/api/health`, `/api/v1/health` | Yes | Public | **PASS** |
| Auth & OTP | `/auth/register`, `/auth/login`, `/auth/send-otp`, `/auth/verify-otp`, `/auth/logout`, `/auth/me` | `/api`, `/api/v1` | Public + Bearer/Cookie | **PASS** |
| Sessions & Datasets | `/sessions`, `/upload`, `/datasets/*`, `/control-points/*`, `/icon-points/*` | `/api`, `/api/v1` | Session + User + IDOR | **PASS** |
| Georeference & Export | `/datasets/:id/georeference`, `/datasets/:id/export`, `/export/custom-local-tiles`, `/map-projects/import` | `/api`, `/api/v1` | Session + Ownership | **PASS** |
| Maps, Locks & Sharing | `/maps/*`, `/maps/:id/save`, `/maps/:id/lock`, `/maps/:id/share`, `/invitations/*`, `/share/*` | `/api`, `/api/v1` | Owner/Editor/Viewer + Share Token | **PASS** |
| Projects & Members | `/projects/*`, `/projects/:id/members/*`, `/projects/:id/share` | `/api`, `/api/v1` | Owner/Member + IDOR | **PASS** |
| GIS Layers & Features | `/maps/:id/layers`, `/layers/:id/*` (fields, features, attributes, style) | `/api`, `/api/v1` | Map Access + IDOR | **PASS** |
| Processing & Analysis | `/processing/*`, `/analysis/*`, `/raster/*`, `/jobs/*` | `/api`, `/api/v1` | Public discovery + Auth (`BUG-20261201-001` fixed) | **PASS** |
| Terrain Analysis | `/terrain/engines`, `/terrain/inspect`, `/terrain/inspect-layer`, `/terrain/reconstruct`, `/terrain/recommend`, `/terrain/hillshade`, `/terrain/contours`, `/terrain/jobs/:id/download` | `/api`, `/api/v1` | Public engines + Auth (`BUG-20261201-001` fixed) | **PASS** |
| Workspace Registry | `/workspaces/:id/layers/*`, `/workspaces/:id/records/*`, `/workspaces/:id/rasters/*` | `/api`, `/api/v1` | Map Access + IDOR | **PASS** |
| Base Layers & Map Views | `/base-layers/*`, `/map-views`, `/workspaces/:id/base-layer`, `/workspaces/:id/map-view` | `/api`, `/api/v1` | Auth + Ownership | **PASS** |
| Publishing & Public Tiles | `/maps/:id/publish`, `/published/:slug/*`, `/tiles/:mapId/composite/{z}/{x}/{y}.png` | `/api`, `/api/v1` | Owner + Public Slug + Revocation | **PASS** |
