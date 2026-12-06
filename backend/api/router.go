package api

import (
	"log"
	"net/http"
	"runtime/debug"

	"github.com/malikharman0823/veracity-maps/functions/baselayers"
	"github.com/malikharman0823/veracity-maps/functions/tileurl"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/services/jobs"
)

// SetupRouter initializes handlers and registers all HTTP routes on a net/http ServeMux.
func SetupRouter() http.Handler {
	mux := http.NewServeMux()

	tileURLHandler := tileurl.NewHandler()
	mgr, err := jobs.NewManager()
	if err != nil {
		log.Fatalf("failed to initialize job manager: %v", err)
	}
	baseLayerHandler := baselayers.NewHandler(mgr)

	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			models.WriteError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Only GET method is supported", nil, nil)
			return
		}
		models.WriteJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": "veracity-maps",
		})
	})

	mux.HandleFunc("/api/export/tile-url", tileURLHandler.Export)

	mux.HandleFunc("/api/base-layer/analyze-url", baseLayerHandler.AnalyzeURL)
	mux.HandleFunc("/api/base-layer/test-url", baseLayerHandler.TestURL)
	mux.HandleFunc("/api/base-layer/upload", baseLayerHandler.Upload)
	mux.HandleFunc("/api/base-layer/file/", baseLayerHandler.FileRoutes)
	mux.HandleFunc("/api/base-layer/georeference", baseLayerHandler.Georeference)
	mux.HandleFunc("/api/base-layer/export", baseLayerHandler.StartExport)
	mux.HandleFunc("/api/base-layer/export/", baseLayerHandler.ExportRoutes)
	mux.HandleFunc("/api/base-layer/job/", baseLayerHandler.JobRoutes)

	return recoverMiddleware(mux)
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic recovered in %s %s: %v\n%s", r.Method, r.URL.Path, rec, debug.Stack())
				models.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected error occurred", nil, nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
