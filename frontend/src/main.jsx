import React from "react"
import ReactDOM from "react-dom/client"

import App from "./App"
import "@fontsource-variable/inter"
import "maplibre-gl/dist/maplibre-gl.css"
import "./index.css"

ReactDOM.createRoot(document.getElementById("root")).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
)

if (typeof window !== "undefined" && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch(() => undefined)
  })
}
