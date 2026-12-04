package api

import (
	"log"
	"net/http"
	"runtime/debug"

	"github.com/malikharman0823/veracity-maps/functions/tileurl"
	"github.com/malikharman0823/veracity-maps/models"
)

// SetupRouter initializes handlers and registers all HTTP routes on a net/http ServeMux.
func SetupRouter() http.Handler {
	mux := http.NewServeMux()

	tileURLHandler := tileurl.NewHandler()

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
