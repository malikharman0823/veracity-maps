# Standalone GIS migration implementation plan

The supplied product specification authorizes implementation in the existing
checkout. `AUDIT_REPORT.md` records the initial dependency graph and feature
preservation requirements. No legacy datasets or user exports may be deleted.

## First migration boundary: anonymous temporary workspace

- [x] Inspect main, config, router, middleware, session storage, GIS services,
  imports, export/reopen, frontend navigation and validation runner.
- [x] Add failing tests for production configuration without SQL/email, retired
  account endpoints, anonymous layer creation and temporary workspace clearing.
- [x] Change startup to memory GIS/processing/basemap/registry repositories;
  remove SQL, auth, profile, durable project and mailer construction.
- [x] Allocate a fresh temporary run directory and clean only that directory on
  shutdown. Do not call `SessionRepository.SetStorageDir` in standalone startup.
- [x] Expose anonymous GIS routes without fabricating a user. Keep the old
  constructor available during migration for existing GIS regression fixtures.
- [x] Open the editor directly and remove authentication from its route tree.
- [x] Run focused contracts, full Go suite, vet, formatting, frontend tests/build
  and the complete runner; record actual results and remaining gaps.

## Subsequent independently verified boundaries

1. Remove remaining account-specific editor actions and legacy implementations
   after migrating workspace map configuration, basemaps and registry APIs.
2. Separate overlay import/editor, preserving paginated attributes and editing.
3. Complete DEM terrain output and heatmap contracts with GIS fixtures.
4. Define the single `.mtmap` schema, strict reader/writer and round-trip tests.
5. Publish validated packages through an independent read-only resource surface.
6. Add versioned offline caches and disconnected browser acceptance.
7. Remove retired dependencies/docs and run final feature preservation matrix.

Each boundary must produce working behavior and report its limits; none can be
marked complete solely because its UI or handler exists.

Results and remaining acceptance work are recorded in `FINAL_QA_REPORT.md`. Stage 2 below is implemented; remaining boundaries are tracked in the QA report.

## Stage 2: complete anonymous workspace state

Scope: finish the state and lifecycle migration before the separate overlay editor.
Continue in this checkout to preserve the existing uncommitted first-stage work.
Do not commit, discard existing changes, delete legacy runtime data, add a
database or restore accounts. SQL implementation removal follows once shared
consumers and regression fixtures have been migrated.

- [x] Add session-scoped `GET/PATCH /api/workspace` configuration for name,
  active dataset, members, camera, layer order and view. Validate input and retain
  state only for the lifetime of the active in-memory workspace.
- [x] Wire the editor to restore that temporary configuration on refresh and
  save changes without personal libraries, ownership, revisions or map locks.
- [x] Remove dead account-specific editor actions, unreachable account UI and
  their unused API wrappers after checking imports. Preserve GIS operations.
- [x] Clear dependent GIS layers/features/styles, registry records, basemap
  selections and completed processing state when a workspace ends or expires.
  Protect running processing; cleanup must not delete another workspace's data.
- [x] Add behavioral API, repository and rendered-browser regression coverage;
  review the combined change, run relevant gates and update audit/QA documents.

Stage 2 review: all five findings resolved; spec and quality review passed. Full backend and focused package checks passed. Repository runner remains blocked by unrelated formatting. Next implementation boundary: dedicated GIS overlay workspace.

## Stage 3: dedicated GIS overlay workspace

Continue in this checkout without commits or discarding previous changes. Reuse
the complete vector import pipeline and existing GIS editing/style/attribute
components; preserve GeoPackage discovery through EOF and coincident features.

- [ ] Add an anonymous `/api/overlays` collection and strict multipart importer
  for `.geojson`, `.gpkg`, `.kml`, validating real content with the existing GIS
  bridge. Roll back failed imports. No raster/CAD/archive formats in this importer.
- [ ] Track overlay preparation and main-map membership on the same GIS layer.
  Prepared overlays stay out of the main-map list until explicitly added. Main-map
  removal detaches the reference; deletion in GIS Overlays removes the layer.
  Keep feature IDs, attributes and style shared rather than cloning feature data.
- [ ] Add `/overlays` with a vector map, file/layer panel, paginated searchable
  attributes, styling, selection/inspection, geometry and vertex editing, and
  vector analysis controls. Add navigation between it and the main workspace.
- [ ] Route main vector-import actions to GIS Overlays while retaining general
  imports for other supported formats. Load visible vector layers on demand;
  dedicated overlays remain editable instead of using stale generated tile data.
- [ ] Verify GeoJSON, KML and multilayer GPKG import, rejection/rollback, complete
  points, editing, metadata/style, main-map membership and lifecycle cleanup with
  behavioral API and rendered-browser tests. Review and update audit/QA/docs.

The current export remains the legacy XYZ ZIP until the package stage. This stage
must preserve the overlay source in the active map's layer graph so the upcoming
`.mtmap` writer can serialize it; it does not certify portable export or offline.
