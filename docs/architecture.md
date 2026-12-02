# Current standalone architecture

Go `net/http` serves the React/Vite application and existing GIS REST handlers.
Python remains the raster/vector/CAD/PDF processing bridge. Standalone startup
constructs memory GIS, processing, basemap and registry repositories directly;
it does not initialize SQL, users, passwords, OTP or email services.

`SessionRepository` holds active dataset references, GCPs, buildings, icons and
temporary map configuration. Uploaded originals and processed resources live in
a fresh server-run directory. `GET/PATCH /api/workspace` reads/merges the map
configuration under its mutex and returns detached snapshots. Dataset references
must belong to that workspace. No account ownership or map permissions apply.

React restores the selected dataset, members, name, camera, stacking and view
before rendering. Queued partial writes prevent a later read from overtaking a
pending edit. The root GIS layer registry stays keyed to the session, while an
explicit dataset route uses its dataset registry. Only small browser UI settings
and the active workspace reference use browser storage; original files are not
stored there.

Explicit clear, session-end aliases and idle expiration use one coordinated
cleanup path. Active HTTP work and worker lifetimes protect against deleting
files still in use. A cancelled task remains busy until its runner returns. Submission workspace IDs
remain on in-memory jobs through terminal state; source references do not transfer
cleanup ownership. Dataset/layer identifiers remain available for reclamation even
after deletion, without retaining source files. Dataset deletion also checks active
workers and external references; forced deletion cannot override them.
Shared-source references prevent source deletion from breaking another workspace.
Cleanup reclaims corresponding memory records and completed job directories.
Graceful shutdown removes the complete temporary run directory. Forced shutdown
can leave abandoned run directories; automatic recovery is still outstanding.

The `/overlays` editor uses the same session and GIS layers as the main map.
Preparation-only layers carry explicit metadata and stay out of main-map lists
and export selection until added. Adding/detaching changes membership rather
than copying features. The dedicated importer validates real GIS content, uses
the existing complete extraction pipeline and skips generated vector tiles so
geometry edits render from the current features. Source files remain in the
temporary session until explicit removal or cleanup. See [gis-overlays.md](gis-overlays.md).

Legacy backend SQL/account implementations and fixtures remain during migration.
The frontend account source and the obsolete SQL configuration-promotion command
have been retired. The final `.mtmap` project, public read-only package serving,
service-worker/cache architecture are subsequent
stages, not current implementation claims. See the root audit and QA reports.
