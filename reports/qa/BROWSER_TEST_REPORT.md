# Browser Test Report

**Date:** 2026-12-01  
**Commit:** `81e482737e7685be45a07ebaaa1199bc7dfadb1d`  

---

## 1. Automated Playwright E2E Coverage (PASS)
- **Runner:** `@playwright/test ^1.65.0` (`desktop-chromium` against Vite dev server `http://127.0.0.1:4173`)
- **Scenario (`TEST-E2E-001`):** `e2e/auth-navigation.spec.js` — *public auth flow preserves input and protects private routes*
  - Verified `/dashboard` redirects unauthenticated users to `/login?redirect=%2Fdashboard`.
  - Verified email input preservation across `/login` <-> `/register` navigation.
  - Verified theme toggle (`data-theme="light"`).
  - Verified 0 console errors, 0 `pageerror` exceptions, and 0 `>=400` network responses.
  - **Outcome:** **PASS** (`10.9s`)
  - **Evidence:** [`reports/qa/evidence/auth-navigation.png`](file:///c:/Users/harma/OneDrive/Desktop/veracity-maps/reports/qa/evidence/auth-navigation.png)

## 2. Live Chrome Extension / CDP Exploratory Testing (BLOCKED)
- **Tooling:** `chrome-devtools-mcp` / Chrome remote debugging (`DevToolsActivePort`)
- **Status:** **BLOCKED** — `DevToolsActivePort` is not present at `C:\Users\harma\AppData\Local\Google\Chrome\User Data\DevToolsActivePort` (Chrome remote debugging is not enabled in the current environment).
- **Manual / Next Steps to Unblock:**
  1. Open Chrome and navigate to `chrome://inspect/#remote-debugging`, enable remote debugging, and start the backend (`backend\veracity-maps.exe`) + frontend (`npm run dev`).
  2. Re-run exploratory UI verification across Workspace MapLibre canvas, Layer Panel, Attribute Table / Workspace Records (F6), Georeferencing, Processing Toolbox, and Export modals.
