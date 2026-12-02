# Directory: `frontend/src`

Located in [`frontend/src/`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/frontend/src)

This directory contains the primary JavaScript and CSS source code for the Veracity Maps client-side application.

---

## Files in Directory

### 1. `main.jsx`
- **Purpose**: Application entry point. Mounts the root React component tree into the `#root` DOM element using `ReactDOM.createRoot`. Imports `@fontsource-variable/inter` typography and `index.css`.

### 2. `App.jsx`

The root and `/workspace` routes open the anonymous GIS editor. `/imports` lists
temporary datasets. `/datasets/:id/workspace` and the georeferencer route retain
their dataset-specific behavior. Account/dashboard/profile routes and their
unused source components have been removed.

### 3. `api.js`

The Axios client sends `X-Session-ID` for temporary processing state, with no
bearer token or account API. `getWorkspaceConfiguration()` and queued
`patchWorkspaceConfiguration(configuration)` use `GET/PATCH /api/workspace` to
restore/update the active map name, dataset/member references, camera, stacking
and view. `clearWorkspace()` waits for queued configuration writes, clears the
workspace and discards its browser reference. This is not durable project storage.
The existing GIS/upload/processing/export APIs remain in use.

### 4. `index.css`
- **Purpose**: Core design tokens, TailwindCSS configuration, Apple-inspired minimalist dark and light mode UI themes, glassmorphism blur tokens, and custom scrollbars.
