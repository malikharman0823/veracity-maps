package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/malikharman0823/veracity-maps/api"
	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/gis"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

func main() {
	cfg := config.LoadConfig()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("Invalid configuration: %v", err)
	}
	storage.CleanupAbandonedRunDirs(cfg.SessionStorageDir, cfg.SessionMaxLifetime)
	sm, cleanupWorkspace, err := storage.NewTemporaryStorageManager(cfg.SessionStorageDir)
	if err != nil {
		log.Fatalf("Failed to initialize temporary workspace: %v", err)
	}
	defer func() {
		if err := cleanupWorkspace(); err != nil {
			log.Printf("Temporary workspace cleanup failed: %v", err)
		}
	}()
	repo := repository.NewSessionRepository()
	router := api.NewStandaloneRouter(cfg, repo, sm)

	// Background session cleaner
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			removed, err := router.CleanupExpiredWorkspaces(cfg.SessionIdleTimeout, cfg.SessionMaxLifetime)
			if err != nil {
				log.Printf("Temporary workspace cleanup failed: %v", err)
			}
			if len(removed) > 0 {
				log.Printf("Cleaned up %d expired sessions", len(removed))
			}
		}
	}()

	addr := fmt.Sprintf("%s:%s", cfg.Host, cfg.Port)
	server := &http.Server{
		Addr:         addr,
		Handler:      router.BuildHandler(),
		ReadTimeout:  10 * time.Minute,
		WriteTimeout: 10 * time.Minute,
	}

	gdal := gis.DetectGDAL()
	distDir := api.ResolveFrontendDistDir()
	log.Printf("==================================================")
	log.Printf(" Veracity Maps starting on http://localhost:%s", cfg.Port)
	if distDir != "" {
		log.Printf(" Frontend UI: Embedded SPA enabled (%s)", distDir)
	} else {
		log.Printf(" Frontend UI: API-only mode (run 'npm run build' in frontend/ to serve UI here)")
	}
	if gdal.Available {
		log.Printf(" GDAL Status: Available (%s)", gdal.VersionMessage)
	} else {
		log.Printf(" GDAL Status: %s", gdal.VersionMessage)
	}
	log.Printf(" Workspace: temporary (cleared on shutdown)")
	log.Printf("==================================================")

	// Graceful shutdown handling
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed to listen: %v", err)
		}
	}()

	<-stop
	log.Println("Shutting down server gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Server shutdown error: %v", err)
	}
	log.Println("Server stopped")
}
