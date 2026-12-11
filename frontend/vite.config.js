import { defineConfig, loadEnv } from "vite"
import react from "@vitejs/plugin-react"
import fs from "fs"
import path from "path"

function readRootMapplsEnv(rootEnvPath) {
  const result = { sdkKey: "", wmsToken: "" }
  if (!fs.existsSync(rootEnvPath)) return result
  const lines = fs.readFileSync(rootEnvPath, "utf8").split(/\r?\n/)
  for (const raw of lines) {
    const line = raw.trim()
    if (!line || line.startsWith("#")) continue
    const eqIdx = line.indexOf("=")
    if (eqIdx > 0) {
      const k = line.slice(0, eqIdx).trim()
      const v = line.slice(eqIdx + 1).trim().replace(/^["']|["']$/g, "")
      if ((k === "VITE_MAPPLS_SDK_KEY" || k === "VITE_MAPPLS_API_KEY" || k === "MAPPLS_SDK_KEY" || k === "MAPPLS_API_KEY") && v) {
        result.sdkKey = v
      } else if ((k === "VITE_MAPPLS_WMS_TOKEN" || k === "MAPPLS_WMS_TOKEN") && v) {
        result.wmsToken = v
      }
    } else if (/^[a-zA-Z0-9_-]{24,64}$/.test(line) && !result.sdkKey) {
      result.sdkKey = line
    }
  }
  return result
}

export default defineConfig(({ mode }) => {
  const frontendEnv = loadEnv(mode, import.meta.dirname, "VITE_")
  const rootMappls = readRootMapplsEnv(path.resolve(import.meta.dirname, "../.env"))
  const sdkKey = frontendEnv.VITE_MAPPLS_SDK_KEY || frontendEnv.VITE_MAPPLS_API_KEY || rootMappls.sdkKey || ""
  const wmsToken = frontendEnv.VITE_MAPPLS_WMS_TOKEN || rootMappls.wmsToken || ""

  const define = {}
  if (sdkKey) {
    define["import.meta.env.VITE_MAPPLS_SDK_KEY"] = JSON.stringify(sdkKey)
  }
  if (wmsToken) {
    define["import.meta.env.VITE_MAPPLS_WMS_TOKEN"] = JSON.stringify(wmsToken)
  }

  return {
    plugins: [react()],
    define,
    server: {
      host: true,
      proxy: Object.fromEntries(
        [
          "/api",
          "/arcgis",
          "/sessions",
          "/datasets",
          "/upload",
          "/icons",
          "/icon-points",
          "/buildings",
          "/map-projects",
          "/maps",
          "/export",
          "/health",
          "/basemap",
          "/shared",
        ].map((prefix) => [
          prefix,
          {
            target: "http://127.0.0.1:8000",
            changeOrigin: false,
            ...(prefix === "/shared"
              ? {
                  bypass(req) {
                    if (req.headers?.accept?.includes("text/html")) {
                      return req.url
                    }
                  },
                }
              : {}),
          },
        ])
      ),
    },
    build: {
      // MapLibre is intentionally kept as a lazy map chunk. The stricter,
      // executable limits live in scripts/check-bundle-budget.mjs.
      chunkSizeWarningLimit: 1050,
    },
    resolve: {
      alias: {
        "@": path.resolve(import.meta.dirname, "./src"),
      },
    },
  }
})
