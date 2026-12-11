package config

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port                     string
	Host                     string
	SessionStorageDir        string
	PublishedStorageDir      string
	UploadDir                string
	ProcessedDir             string
	MaxUploadSizeBytes       int64
	SessionHeartbeatInterval time.Duration
	SessionIdleTimeout       time.Duration
	SessionMaxLifetime       time.Duration
	SessionReattachGrace     time.Duration
	Environment              string
	AppPublicURL             string
	WorkspaceTTL             time.Duration
	BasemapTileURL           string
	BasemapAttribution       string
	SatelliteTileURL         string
	StreetsTileURL           string
	TerrainTileURL           string
	LightTileURL             string
	DarkTileURL              string
}

func (c *Config) Validate() error {
	if c.WorkspaceTTL <= 0 {
		return errors.New("WORKSPACE_TTL must be positive")
	}
	if c.MaxUploadSizeBytes <= 0 {
		return errors.New("MAX_UPLOAD_SIZE_BYTES must be positive")
	}
	return nil
}

func loadEnvFiles() {
	if os.Getenv("APP_ENV") == "test" {
		return
	}
	for _, p := range []string{".env", "../.env"} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				k := strings.TrimSpace(parts[0])
				v := strings.TrimSpace(parts[1])
				if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
					v = v[1 : len(v)-1]
				}
				if os.Getenv(k) == "" {
					_ = os.Setenv(k, v)
				}
			}
		}
		if err := scanner.Err(); err != nil {
			// Ignore read error from truncated env file
		}
		_ = f.Close()
	}
}

func LoadConfig() *Config {
	loadEnvFiles()
	workspaceTTL, err := time.ParseDuration(getEnv("WORKSPACE_TTL", "24h"))
	if err != nil {
		workspaceTTL = 0 // Validate rejects malformed durations before startup.
	}
	port := getEnv("PORT", "8000")
	host := getEnv("HOST", "0.0.0.0")

	baseDir, err := os.Getwd()
	if err != nil || os.Getenv("VERCEL") != "" || os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" {
		baseDir = os.TempDir()
	}

	sessionStorageDir := getEnv("SESSION_STORAGE_DIR", filepath.Join(baseDir, "temp", "sessions"))
	publishedStorageDir := getEnv("PUBLISHED_STORAGE_DIR", filepath.Join(baseDir, "published"))
	uploadDir := getEnv("UPLOAD_DIR", filepath.Join(baseDir, "temp", "uploads"))
	processedDir := getEnv("PROCESSED_DIR", filepath.Join(baseDir, "temp", "processed"))

	heartbeatInterval, err := time.ParseDuration(getEnv("SESSION_HEARTBEAT_INTERVAL", "30s"))
	if err != nil || heartbeatInterval <= 0 {
		heartbeatInterval = 30 * time.Second
	}
	idleTimeout, err := time.ParseDuration(getEnv("SESSION_IDLE_TIMEOUT", "1h"))
	if err != nil || idleTimeout <= 0 {
		idleTimeout = workspaceTTL
	}
	maxLifetime, err := time.ParseDuration(getEnv("SESSION_MAX_LIFETIME", "24h"))
	if err != nil || maxLifetime <= 0 {
		maxLifetime = 24 * time.Hour
	}
	reattachGrace, err := time.ParseDuration(getEnv("SESSION_REATTACH_GRACE", "15s"))
	if err != nil || reattachGrace < 0 {
		reattachGrace = 15 * time.Second
	}

	maxUploadBytes := int64(500 * 1024 * 1024) // 500 MB default
	if envMax := os.Getenv("MAX_UPLOAD_SIZE_BYTES"); envMax != "" {
		if val, err := strconv.ParseInt(envMax, 10, 64); err == nil && val > 0 {
			maxUploadBytes = val
		}
	}

	return &Config{
		Port:                     port,
		Host:                     host,
		SessionStorageDir:        sessionStorageDir,
		PublishedStorageDir:      publishedStorageDir,
		UploadDir:                uploadDir,
		ProcessedDir:             processedDir,
		MaxUploadSizeBytes:       maxUploadBytes,
		SessionHeartbeatInterval: heartbeatInterval,
		SessionIdleTimeout:       idleTimeout,
		SessionMaxLifetime:       maxLifetime,
		SessionReattachGrace:     reattachGrace,
		Environment:              getEnv("APP_ENV", "development"),
		AppPublicURL:             os.Getenv("APP_PUBLIC_URL"),
		WorkspaceTTL:             workspaceTTL,
		BasemapTileURL:           getEnv("BASEMAP_TILE_URL", "https://tile.openstreetmap.org/{z}/{x}/{y}.png"),
		BasemapAttribution:       getEnv("BASEMAP_ATTRIBUTION", "© OpenStreetMap contributors"),
		SatelliteTileURL:         getEnv("MAP_VIEW_SATELLITE_URL", "https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}"),
		StreetsTileURL:           getEnv("MAP_VIEW_STREETS_URL", "https://tile.openstreetmap.org/{z}/{x}/{y}.png"),
		TerrainTileURL:           getEnv("MAP_VIEW_TERRAIN_URL", "https://tile.opentopomap.org/{z}/{x}/{y}.png"),
		LightTileURL:             getEnv("MAP_VIEW_LIGHT_URL", "https://tile.openstreetmap.org/{z}/{x}/{y}.png"),
		DarkTileURL:              getEnv("MAP_VIEW_DARK_URL", "https://tile.openstreetmap.org/{z}/{x}/{y}.png"),
	}
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
