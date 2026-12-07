import React, { Suspense, lazy } from "react"
import { BrowserRouter, Navigate, Route, Routes, useParams } from "react-router-dom"
import { ThemeProvider } from "./context/ThemeContext"
import { TooltipProvider } from "@/components/ui/tooltip"

const LandingPage = lazy(() => import("./pages/LandingPage"))
const OverlaysPage = lazy(() => import("./pages/OverlaysPage"))
const HomePage = lazy(() => import("./pages/HomePage"))
const WorkspacePage = lazy(() => import("./pages/WorkspacePage"))
const GeoreferencePage = lazy(() => import("./pages/GeoreferencePage"))
const SharedMapPage = lazy(() => import("./pages/SharedMapPage"))

function DatasetWorkspaceRedirect() {
  const { id } = useParams()
  return <Navigate to={`/datasets/${encodeURIComponent(id)}/workspace`} replace />
}

export default function App() {
  return (
    <ThemeProvider>
      <TooltipProvider>
        <BrowserRouter>
          <Suspense fallback={<div className="flex min-h-screen items-center justify-center text-sm">Loading Veracity Maps...</div>}>
            <Routes>
              <Route path="/" element={<LandingPage />} />
              <Route path="/workspace" element={<WorkspacePage />} />
              <Route path="/workspace/*" element={<WorkspacePage />} />
              <Route path="/overlays" element={<OverlaysPage />} />
              <Route path="/import" element={<HomePage />} />
              <Route path="/imports" element={<Navigate to="/import" replace />} />
              <Route path="/upload" element={<Navigate to="/import" replace />} />
              <Route path="/datasets/:id" element={<DatasetWorkspaceRedirect />} />
              <Route path="/datasets/:id/workspace" element={<WorkspacePage />} />
              <Route path="/datasets/:id/georeference" element={<GeoreferencePage />} />
              <Route path="/shared/:id" element={<SharedMapPage />} />
              <Route path="*" element={<Navigate to="/" replace />} />
            </Routes>
          </Suspense>
        </BrowserRouter>
      </TooltipProvider>
    </ThemeProvider>
  )
}
