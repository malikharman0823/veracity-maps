package services

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

var (
	ErrUnifiedMapNotFound = errors.New("PUBLISHED_MAP_NOT_FOUND")
	ErrUnifiedMapRevoked  = errors.New("PUBLISHED_MAP_REVOKED")
	ErrUnifiedMapExpired  = errors.New("PUBLISHED_MAP_EXPIRED")
)

type UnifiedBaseLayerSnapshot struct {
	ID          string                 `json:"id"`
	Type        string                 `json:"type"`
	Name        string                 `json:"name"`
	Source      string                 `json:"source"`
	TileURL     string                 `json:"tile_url,omitempty"`
	Visible     bool                   `json:"visible"`
	Opacity     float64                `json:"opacity"`
	Attribution string                 `json:"attribution,omitempty"`
	CRS         string                 `json:"crs,omitempty"`
	Bounds      []float64              `json:"bounds,omitempty"`
	MinZoom     int                    `json:"min_zoom"`
	MaxZoom     int                    `json:"max_zoom"`
	APIConfig   map[string]interface{} `json:"api_config,omitempty"`
}

type UnifiedRasterLayerSnapshot struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Type        string                 `json:"type"`
	URL         string                 `json:"url"`
	Visible     bool                   `json:"visible"`
	Opacity     float64                `json:"opacity"`
	Bounds      []float64              `json:"bounds,omitempty"`
	MinZoom     int                    `json:"min_zoom"`
	MaxZoom     int                    `json:"max_zoom"`
	CRS         string                 `json:"crs,omitempty"`
	Attribution string                 `json:"attribution,omitempty"`
	ZIndex      int                    `json:"z_index"`
	Style       map[string]interface{} `json:"style,omitempty"`
	TilesDir    string                 `json:"-"`
	ImagePath   string                 `json:"-"`
	Corners     [][]float64            `json:"-"`
}

type UnifiedVectorLayerSnapshot struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Type         string             `json:"type"`
	URL          string             `json:"url"`
	GeometryType string             `json:"geometry_type,omitempty"`
	FeatureCount int                `json:"feature_count"`
	Visible      bool               `json:"visible"`
	Opacity      float64            `json:"opacity"`
	Bounds       []float64          `json:"bounds,omitempty"`
	MinZoom      int                `json:"min_zoom"`
	MaxZoom      int                `json:"max_zoom"`
	CRS          string             `json:"crs,omitempty"`
	ZIndex       int                `json:"z_index"`
	Style        *models.LayerStyle `json:"style,omitempty"`
	GeoJSONPath  string             `json:"-"`
	TilesDir     string             `json:"-"`
}

type UnifiedViewport struct {
	Center  [2]float64 `json:"center"`
	Zoom    float64    `json:"zoom"`
	Pitch   float64    `json:"pitch,omitempty"`
	Bearing float64    `json:"bearing,omitempty"`
}

type UnifiedMapManifest struct {
	MapID        string                       `json:"map_id"`
	Name         string                       `json:"name"`
	Status       string                       `json:"status"`
	Version      int                          `json:"version"`
	CRS          string                       `json:"crs"`
	BaseLayer    UnifiedBaseLayerSnapshot     `json:"base_layer"`
	RasterLayers []UnifiedRasterLayerSnapshot `json:"raster_layers"`
	VectorLayers []UnifiedVectorLayerSnapshot `json:"vector_layers"`
	Viewport     UnifiedViewport              `json:"viewport"`
	Bounds       []float64                    `json:"bounds,omitempty"`
	CreatedAt    time.Time                    `json:"created_at"`
	ExpiresAt    *time.Time                   `json:"expires_at,omitempty"`
	SessionID    string                       `json:"-"`
	TokenHash    string                       `json:"-"`
}

type UnifiedTokenRecord struct {
	TokenHash string     `json:"token_hash"`
	MapID     string     `json:"map_id"`
	SessionID string     `json:"session_id"`
	Name      string     `json:"name"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Revoked   bool       `json:"revoked"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

type UnifiedPublishRequest struct {
	Name             string           `json:"name"`
	WorkspaceID      string           `json:"workspace_id"`
	ExpiresInSeconds int64            `json:"expires_in_seconds,omitempty"`
	ExpiresAt        *time.Time       `json:"expires_at,omitempty"`
	Viewport         *UnifiedViewport `json:"viewport,omitempty"`
	RasterLayerIDs   []string         `json:"raster_layer_ids,omitempty"`
	VectorLayerIDs   []string         `json:"vector_layer_ids,omitempty"`
}

type UnifiedPublishResult struct {
	ShareToken string              `json:"share_token"`
	MapID      string              `json:"map_id"`
	Name       string              `json:"name"`
	Status     string              `json:"status"`
	SharePath  string              `json:"share_path"`
	ShareURL   string              `json:"share_url"`
	StyleURL   string              `json:"style_url"`
	LayersURL  string              `json:"layers_url"`
	BaseURL    string              `json:"base_url"`
	CreatedAt  time.Time           `json:"created_at"`
	ExpiresAt  *time.Time          `json:"expires_at,omitempty"`
	Manifest   *UnifiedMapManifest `json:"manifest"`
}

type UnifiedPublishService struct {
	mu           sync.RWMutex
	publishedDir string
	repo         *repository.SessionRepository
	storage      *storage.StorageManager
	gis          *GISService
	baseLayers   *BaseLayerService
	publishSvc   *PublishService
	tokens       map[string]*UnifiedTokenRecord // tokenHash -> record
	manifests    map[string]*UnifiedMapManifest // mapID -> manifest
}

func NewUnifiedPublishService(
	publishedDir string,
	repo *repository.SessionRepository,
	sm *storage.StorageManager,
	gis *GISService,
	baseLayers *BaseLayerService,
	publishSvc *PublishService,
) *UnifiedPublishService {
	if strings.TrimSpace(publishedDir) == "" {
		publishedDir = "published"
	}
	_ = os.MkdirAll(publishedDir, 0755)
	svc := &UnifiedPublishService{
		publishedDir: publishedDir,
		repo:         repo,
		storage:      sm,
		gis:          gis,
		baseLayers:   baseLayers,
		publishSvc:   publishSvc,
		tokens:       make(map[string]*UnifiedTokenRecord),
		manifests:    make(map[string]*UnifiedMapManifest),
	}
	svc.loadFromDisk()
	return svc
}

func hashShareToken(raw string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return hex.EncodeToString(sum[:])
}

func generateUnifiedShareToken() string {
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	return "shr_" + hex.EncodeToString(buf)
}

func generateUnifiedMapID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "map_" + hex.EncodeToString(buf)
}

func (s *UnifiedPublishService) tokensIndexPath() string {
	return filepath.Join(s.publishedDir, "tokens.json")
}

func (s *UnifiedPublishService) mapSnapshotDir(mapID string) string {
	return filepath.Join(s.publishedDir, mapID)
}

func (s *UnifiedPublishService) loadFromDisk() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if raw, err := os.ReadFile(s.tokensIndexPath()); err == nil {
		var list []*UnifiedTokenRecord
		if json.Unmarshal(raw, &list) == nil {
			for _, rec := range list {
				if rec != nil && rec.TokenHash != "" {
					s.tokens[rec.TokenHash] = rec
				}
			}
		}
	}
	entries, err := os.ReadDir(s.publishedDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "map_") {
			continue
		}
		manifestPath := filepath.Join(s.publishedDir, entry.Name(), "manifest.json")
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			continue
		}
		var m UnifiedMapManifest
		if json.Unmarshal(raw, &m) == nil && m.MapID != "" {
			s.rehydrateSnapshotPaths(&m)
			s.manifests[m.MapID] = &m
		}
	}
}

func (s *UnifiedPublishService) rehydrateSnapshotPaths(m *UnifiedMapManifest) {
	snapDir := s.mapSnapshotDir(m.MapID)
	for i := range m.RasterLayers {
		rlDir := filepath.Join(snapDir, "raster", m.RasterLayers[i].ID)
		tilesDir := filepath.Join(rlDir, "tiles")
		if info, err := os.Stat(tilesDir); err == nil && info.IsDir() {
			m.RasterLayers[i].TilesDir = tilesDir
		}
		if entries, err := os.ReadDir(rlDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasPrefix(e.Name(), "source") {
					m.RasterLayers[i].ImagePath = filepath.Join(rlDir, e.Name())
					break
				}
			}
		}
	}
	for i := range m.VectorLayers {
		vlDir := filepath.Join(snapDir, "vector", m.VectorLayers[i].ID)
		gjPath := filepath.Join(vlDir, "features.geojson")
		if _, err := os.Stat(gjPath); err == nil {
			m.VectorLayers[i].GeoJSONPath = gjPath
		}
		tilesDir := filepath.Join(vlDir, "tiles")
		if info, err := os.Stat(tilesDir); err == nil && info.IsDir() {
			m.VectorLayers[i].TilesDir = tilesDir
		}
	}
}

func (s *UnifiedPublishService) saveTokensIndexLocked() error {
	list := make([]*UnifiedTokenRecord, 0, len(s.tokens))
	for _, rec := range s.tokens {
		list = append(list, rec)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.tokensIndexPath(), data)
}

func (s *UnifiedPublishService) PublishSessionMap(
	ctx context.Context,
	sessionID string,
	req UnifiedPublishRequest,
	baseURL string,
) (*UnifiedPublishResult, error) {
	sess, err := s.repo.GetSession(sessionID)
	if err != nil {
		return nil, repository.ErrSessionNotFound
	}
	workspaceID := strings.TrimSpace(req.WorkspaceID)
	if workspaceID == "" {
		workspaceID = sessionID
	}

	mapID := generateUnifiedMapID()
	rawToken := generateUnifiedShareToken()
	tokenHash := hashShareToken(rawToken)
	now := time.Now().UTC()

	var expiresAt *time.Time
	if req.ExpiresAt != nil {
		t := req.ExpiresAt.UTC()
		expiresAt = &t
	} else if req.ExpiresInSeconds > 0 {
		t := now.Add(time.Duration(req.ExpiresInSeconds) * time.Second)
		expiresAt = &t
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Published GIS Map"
	}

	snapDir := s.mapSnapshotDir(mapID)
	for _, sub := range []string{"base-layer", "raster", "vector"} {
		if err := os.MkdirAll(filepath.Join(snapDir, sub), 0755); err != nil {
			return nil, fmt.Errorf("create snapshot dir: %w", err)
		}
	}

	// 1. Base Layer Snapshot (sanitized, no credentials/secrets)
	baseSnap := UnifiedBaseLayerSnapshot{
		ID:      models.BaseLayerTypeWorldMap,
		Type:    "maplibre",
		Name:    "Default World Map",
		Source:  "configured-basemap",
		Visible: true,
		Opacity: 1.0,
		CRS:     "EPSG:3857",
		MinZoom: 0,
		MaxZoom: 19,
	}
	if s.baseLayers != nil {
		if wbl, wErr := s.baseLayers.GetWorkspaceBaseLayer(ctx, "standalone", workspaceID); wErr == nil && wbl != nil && wbl.BaseLayer != nil {
			bl := wbl.BaseLayer
			apiCfg := BuildBaseLayerAPIConfig(bl)
			prov := bl.Provider
			if p, ok := apiCfg["provider"].(string); ok && p != "" {
				prov = p
			}
			attrib, _ := bl.RenderingSource["attribution"].(string)
			if attrib == "" {
				attrib = bl.Description
			}
			baseSnap = UnifiedBaseLayerSnapshot{
				ID:          bl.ID,
				Type:        prov,
				Name:        bl.Name,
				Source:      "configured-basemap",
				TileURL:     bl.TileURL,
				Visible:     wbl.Visibility,
				Opacity:     wbl.Opacity,
				Attribution: attrib,
				CRS:         bl.SourceCRS,
				Bounds:      append([]float64(nil), bl.Extent...),
				MinZoom:     0,
				MaxZoom:     19,
				APIConfig:   apiCfg,
			}
			if bl.ID == models.BaseLayerIDMapplsUjjainCCTV || bl.ID == models.BaseLayerIDMappls {
				baseSnap.TileURL = "/api/base-layers/mappls_ujjain_cctv/wms-tile?bbox={bbox-epsg-3857}&width=256&height=256&srs=EPSG:3857"
			}
		}
	}
	if blBytes, mErr := json.MarshalIndent(baseSnap, "", "  "); mErr == nil {
		_ = writeFileAtomic(filepath.Join(snapDir, "base-layer", "base-layer.json"), blBytes)
	}

	rasterFilter := make(map[string]bool)
	for _, id := range req.RasterLayerIDs {
		if id != "" {
			rasterFilter[id] = true
		}
	}
	vectorFilter := make(map[string]bool)
	for _, id := range req.VectorLayerIDs {
		if id != "" {
			vectorFilter[id] = true
		}
	}

	// 2. Snapshot Raster & Vector Datasets / Layers from session
	var rasterLayers []UnifiedRasterLayerSnapshot
	var vectorLayers []UnifiedVectorLayerSnapshot
	var allBounds []float64

	mergeBounds := func(b []float64) {
		if len(b) != 4 {
			return
		}
		if len(allBounds) != 4 {
			allBounds = append([]float64(nil), b...)
			return
		}
		if b[0] < allBounds[0] {
			allBounds[0] = b[0]
		}
		if b[1] < allBounds[1] {
			allBounds[1] = b[1]
		}
		if b[2] > allBounds[2] {
			allBounds[2] = b[2]
		}
		if b[3] > allBounds[3] {
			allBounds[3] = b[3]
		}
	}

	datasets, _ := s.repo.ListDatasets(sessionID)
	for _, ds := range datasets {
		if ds == nil {
			continue
		}
		extLower := strings.ToLower(filepath.Ext(ds.Filename))
		isVector := ds.IsOverlaySource() || extLower == ".geojson" || extLower == ".json" || extLower == ".shp" || extLower == ".gpkg" || extLower == ".kml"
		dsBounds := extractUnifiedDatasetBounds(ds)
		if isVector {
			if len(vectorFilter) > 0 && !vectorFilter[ds.ID] {
				continue
			}
			gjRaw, gjErr := s.extractDatasetGeoJSON(sessionID, ds)
			if gjErr == nil && len(gjRaw) > 0 {
				vlDir := filepath.Join(snapDir, "vector", ds.ID)
				_ = os.MkdirAll(vlDir, 0755)
				gjPath := filepath.Join(vlDir, "features.geojson")
				if writeFileAtomic(gjPath, gjRaw) == nil {
					fc := countGeoJSONFeatures(gjRaw)
					b := computeGeoJSONBounds(gjRaw)
					if len(b) != 4 && len(dsBounds) == 4 {
						b = append([]float64(nil), dsBounds...)
					}
					mergeBounds(b)
					geomType, _ := ds.ExtractedMetadata["geometry_type"].(string)
					vectorLayers = append(vectorLayers, UnifiedVectorLayerSnapshot{
						ID:           ds.ID,
						Name:         ds.Filename,
						Type:         "vector",
						URL:          fmt.Sprintf("/api/shared/maps/%s/vector/%s/{z}/{x}/{y}.pbf", rawToken, ds.ID),
						GeometryType: geomType,
						FeatureCount: fc,
						Visible:      true,
						Opacity:      1.0,
						Bounds:       b,
						MinZoom:      0,
						MaxZoom:      22,
						CRS:          "EPSG:4326",
						GeoJSONPath:  gjPath,
					})
				}
			}
			continue
		}

		// Raster dataset
		if len(rasterFilter) > 0 && !rasterFilter[ds.ID] {
			continue
		}
		rlDir := filepath.Join(snapDir, "raster", ds.ID)
		hasData := false
		var tilesDir, imgPath string
		if ds.TilePath != "" {
			if info, statErr := os.Stat(ds.TilePath); statErr == nil && info.IsDir() {
				dstTiles := filepath.Join(rlDir, "tiles")
				if storage.CopyTree(ds.TilePath, dstTiles) == nil {
					tilesDir = dstTiles
					hasData = true
				}
			}
		}
		srcFile := ds.GeoreferencedPath
		if srcFile == "" {
			srcFile = ds.ProcessedPath
		}
		if srcFile == "" {
			srcFile = ds.StoragePath
		}
		if srcFile != "" {
			if info, statErr := os.Stat(srcFile); statErr == nil && !info.IsDir() {
				_ = os.MkdirAll(rlDir, 0755)
				ext := filepath.Ext(srcFile)
				dstImg := filepath.Join(rlDir, "source"+ext)
				if storage.CopyFile(srcFile, dstImg) == nil {
					imgPath = dstImg
					hasData = true
				}
			}
		}
		if hasData {
			b := append([]float64(nil), dsBounds...)
			mergeBounds(b)
			rasterLayers = append(rasterLayers, UnifiedRasterLayerSnapshot{
				ID:        ds.ID,
				Name:      ds.Filename,
				Type:      "raster",
				URL:       fmt.Sprintf("/api/shared/maps/%s/raster/%s/{z}/{x}/{y}", rawToken, ds.ID),
				Visible:   true,
				Opacity:   1.0,
				Bounds:    b,
				MinZoom:   0,
				MaxZoom:   22,
				CRS:       "EPSG:3857",
				TilesDir:  tilesDir,
				ImagePath: imgPath,
			})
		}
	}

	// Include GIS vector layers created in the session (e.g. via POST /api/maps/:id/layers)
	if s.gis != nil {
		if gisLayers, _, gErr := s.gis.GetLayers(ctx, workspaceID, "standalone"); gErr == nil {
			for _, gl := range gisLayers {
				if gl == nil {
					continue
				}
				if len(vectorFilter) > 0 && !vectorFilter[gl.LayerID] {
					continue
				}
				if features, fErr := s.gis.GetFeatures(ctx, gl.LayerID, "standalone", nil, 0); fErr == nil && len(features) > 0 {
					fc := map[string]interface{}{
						"type":     "FeatureCollection",
						"features": features,
					}
					if raw, mErr := json.Marshal(fc); mErr == nil {
						vlDir := filepath.Join(snapDir, "vector", gl.LayerID)
						_ = os.MkdirAll(vlDir, 0755)
						gjPath := filepath.Join(vlDir, "features.geojson")
						if writeFileAtomic(gjPath, raw) == nil {
							b := computeGeoJSONBounds(raw)
							mergeBounds(b)
							vectorLayers = append(vectorLayers, UnifiedVectorLayerSnapshot{
								ID:           gl.LayerID,
								Name:         gl.LayerName,
								Type:         "vector",
								URL:          fmt.Sprintf("/api/shared/maps/%s/vector/%s/{z}/{x}/{y}.pbf", rawToken, gl.LayerID),
								GeometryType: gl.GeometryType,
								FeatureCount: len(features),
								Visible:      gl.IsVisible,
								Opacity:      gl.Opacity,
								Bounds:       b,
								MinZoom:      0,
								MaxZoom:      22,
								CRS:          "EPSG:4326",
								ZIndex:       gl.DisplayOrder,
								Style:        gl.Style,
								GeoJSONPath:  gjPath,
							})
						}
					}
				}
			}
		}
	}

	// Include session IconPoints as a vector layer if present
	if len(sess.IconPoints) > 0 {
		feats := make([]map[string]interface{}, 0, len(sess.IconPoints))
		for _, ip := range sess.IconPoints {
			if ip == nil {
				continue
			}
			feats = append(feats, map[string]interface{}{
				"type": "Feature",
				"geometry": map[string]interface{}{
					"type":        "Point",
					"coordinates": []float64{ip.Longitude, ip.Latitude},
				},
				"properties": map[string]interface{}{
					"id":      ip.ID,
					"name":    ip.Name,
					"icon_id": ip.IconID,
					"scope":   ip.Scope,
				},
			})
		}
		if len(feats) > 0 {
			if raw, mErr := json.Marshal(map[string]interface{}{"type": "FeatureCollection", "features": feats}); mErr == nil {
				vlDir := filepath.Join(snapDir, "vector", "icon_points")
				_ = os.MkdirAll(vlDir, 0755)
				gjPath := filepath.Join(vlDir, "features.geojson")
				if writeFileAtomic(gjPath, raw) == nil {
					b := computeGeoJSONBounds(raw)
					mergeBounds(b)
					vectorLayers = append(vectorLayers, UnifiedVectorLayerSnapshot{
						ID:           "icon_points",
						Name:         "Icon Points",
						Type:         "vector",
						URL:          fmt.Sprintf("/api/shared/maps/%s/vector/icon_points/{z}/{x}/{y}.pbf", rawToken),
						GeometryType: "Point",
						FeatureCount: len(feats),
						Visible:      true,
						Opacity:      1.0,
						Bounds:       b,
						MinZoom:      0,
						MaxZoom:      22,
						CRS:          "EPSG:4326",
						GeoJSONPath:  gjPath,
					})
				}
			}
		}
	}

	viewport := UnifiedViewport{
		Center: [2]float64{75.7885, 23.1765},
		Zoom:   12,
	}
	if req.Viewport != nil {
		viewport = *req.Viewport
	} else if len(allBounds) == 4 {
		viewport.Center = [2]float64{(allBounds[0] + allBounds[2]) / 2.0, (allBounds[1] + allBounds[3]) / 2.0}
	} else if len(baseSnap.Bounds) == 4 {
		viewport.Center = [2]float64{(baseSnap.Bounds[0] + baseSnap.Bounds[2]) / 2.0, (baseSnap.Bounds[1] + baseSnap.Bounds[3]) / 2.0}
	}

	manifest := &UnifiedMapManifest{
		MapID:        mapID,
		Name:         name,
		Status:       "published",
		Version:      1,
		CRS:          "EPSG:3857",
		BaseLayer:    baseSnap,
		RasterLayers: rasterLayers,
		VectorLayers: vectorLayers,
		Viewport:     viewport,
		Bounds:       allBounds,
		CreatedAt:    now,
		ExpiresAt:    expiresAt,
		SessionID:    sessionID,
		TokenHash:    tokenHash,
	}

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(snapDir, "manifest.json"), manifestBytes); err != nil {
		return nil, err
	}

	rec := &UnifiedTokenRecord{
		TokenHash: tokenHash,
		MapID:     mapID,
		SessionID: sessionID,
		Name:      name,
		CreatedAt: now,
		ExpiresAt: expiresAt,
	}

	s.mu.Lock()
	s.manifests[mapID] = manifest
	s.tokens[tokenHash] = rec
	if err := s.saveTokensIndexLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Unlock()

	sharePath := "/api/shared/maps/" + rawToken
	return &UnifiedPublishResult{
		ShareToken: rawToken,
		MapID:      mapID,
		Name:       name,
		Status:     "published",
		SharePath:  sharePath,
		ShareURL:   prefixLiveBaseURL(baseURL, sharePath),
		StyleURL:   prefixLiveBaseURL(baseURL, sharePath+"/style.json"),
		LayersURL:  prefixLiveBaseURL(baseURL, sharePath+"/layers"),
		BaseURL:    prefixLiveBaseURL(baseURL, sharePath+"/base"),
		CreatedAt:  now,
		ExpiresAt:  expiresAt,
		Manifest:   manifest,
	}, nil
}

func (s *UnifiedPublishService) ResolveByToken(rawToken string) (*UnifiedMapManifest, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, ErrUnifiedMapNotFound
	}
	tokenHash := hashShareToken(rawToken)

	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.tokens[tokenHash]
	if !ok {
		return nil, ErrUnifiedMapNotFound
	}
	if rec.Revoked {
		return nil, ErrUnifiedMapRevoked
	}
	if rec.ExpiresAt != nil && time.Now().UTC().After(*rec.ExpiresAt) {
		_ = storage.SafeRemoveAll(s.mapSnapshotDir(rec.MapID))
		delete(s.manifests, rec.MapID)
		delete(s.tokens, tokenHash)
		_ = s.saveTokensIndexLocked()
		return nil, ErrUnifiedMapExpired
	}
	m, ok := s.manifests[rec.MapID]
	if !ok {
		return nil, ErrUnifiedMapNotFound
	}
	return m, nil
}

func (s *UnifiedPublishService) ListSessionPublications(sessionID string) []*UnifiedTokenRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*UnifiedTokenRecord
	now := time.Now().UTC()
	for _, rec := range s.tokens {
		if rec == nil || rec.SessionID != sessionID || rec.Revoked {
			continue
		}
		if rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
			continue
		}
		out = append(out, rec)
	}
	return out
}

func (s *UnifiedPublishService) RevokePublication(sessionID, mapID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var targetHash string
	for h, rec := range s.tokens {
		if rec != nil && rec.MapID == mapID {
			if sessionID != "" && rec.SessionID != "" && rec.SessionID != sessionID {
				return fmt.Errorf("publication does not belong to this session")
			}
			targetHash = h
			break
		}
	}
	if targetHash == "" {
		return ErrUnifiedMapNotFound
	}
	now := time.Now().UTC()
	s.tokens[targetHash].Revoked = true
	s.tokens[targetHash].RevokedAt = &now
	delete(s.manifests, mapID)
	_ = storage.SafeRemoveAll(s.mapSnapshotDir(mapID))
	return s.saveTokensIndexLocked()
}

func extractUnifiedDatasetBounds(ds *models.Dataset) []float64 {
	if ds == nil {
		return nil
	}
	for _, m := range []map[string]interface{}{ds.MapLayer, ds.ExtractedMetadata} {
		if m == nil {
			continue
		}
		if rawB, ok := m["bounds"].([]float64); ok && len(rawB) == 4 {
			return rawB
		}
		if rawI, ok := m["bounds"].([]interface{}); ok && len(rawI) == 4 {
			out := make([]float64, 4)
			valid := true
			for i, v := range rawI {
				f, okF := v.(float64)
				if !okF {
					valid = false
					break
				}
				out[i] = f
			}
			if valid {
				return out
			}
		}
	}
	return nil
}

func (s *UnifiedPublishService) extractDatasetGeoJSON(sessionID string, ds *models.Dataset) ([]byte, error) {
	src := ds.ProcessedPath
	if src == "" {
		src = ds.StoragePath
	}
	if src != "" && (strings.HasSuffix(strings.ToLower(src), ".geojson") || strings.HasSuffix(strings.ToLower(src), ".json")) {
		if raw, err := os.ReadFile(src); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	if ds.MapLayer != nil {
		if gj, ok := ds.MapLayer["geojson"]; ok && gj != nil {
			if raw, err := json.Marshal(gj); err == nil && len(raw) > 0 {
				return raw, nil
			}
		}
	}
	return nil, fmt.Errorf("no geojson features for dataset %s", ds.ID)
}

func countGeoJSONFeatures(raw []byte) int {
	var fc struct {
		Features []json.RawMessage `json:"features"`
	}
	if json.Unmarshal(raw, &fc) == nil {
		return len(fc.Features)
	}
	return 0
}

func computeGeoJSONBounds(raw []byte) []float64 {
	var fc struct {
		Features []struct {
			Geometry struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if json.Unmarshal(raw, &fc) != nil {
		return nil
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	var walkCoords func(v interface{})
	walkCoords = func(v interface{}) {
		arr, ok := v.([]interface{})
		if !ok || len(arr) == 0 {
			return
		}
		if x, okX := arr[0].(float64); okX && len(arr) >= 2 {
			if y, okY := arr[1].(float64); okY {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
				return
			}
		}
		for _, item := range arr {
			walkCoords(item)
		}
	}
	for _, f := range fc.Features {
		var parsed interface{}
		if json.Unmarshal(f.Geometry.Coordinates, &parsed) == nil {
			walkCoords(parsed)
		}
	}
	if math.IsInf(minX, 1) {
		return nil
	}
	return []float64{minX, minY, maxX, maxY}
}

func (s *UnifiedPublishService) ServeRasterTile(ctx context.Context, m *UnifiedMapManifest, layerID string, z, x, y int) ([]byte, string, error) {
	for _, rl := range m.RasterLayers {
		if rl.ID != layerID {
			continue
		}
		if rl.TilesDir != "" {
			for _, ext := range []string{".png", ".jpg", ".jpeg", ".webp"} {
				p := filepath.Join(rl.TilesDir, fmt.Sprintf("%d", z), fmt.Sprintf("%d", x), fmt.Sprintf("%d%s", y, ext))
				if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
					return data, ext, nil
				}
			}
		}
		if rl.ImagePath != "" && len(rl.Bounds) == 4 && s.publishSvc != nil {
			pm := &models.PublishedMap{
				MapID: m.MapID,
				RasterLayers: []models.PublishedRasterLayer{
					{
						LayerID:   rl.ID,
						ImagePath: rl.ImagePath,
						Bounds:    rl.Bounds,
						Corners:   rl.Corners,
					},
				},
			}
			if data, err := s.publishSvc.RenderPublishedRasterTile(ctx, pm, rl.ID, z, x, y); err == nil && len(data) > 0 {
				return data, ".png", nil
			}
		}
		return nil, "", nil
	}
	return nil, "", ErrUnifiedMapNotFound
}

func (s *UnifiedPublishService) ServeVectorTile(m *UnifiedMapManifest, layerID string, z, x, y int) ([]byte, error) {
	for _, vl := range m.VectorLayers {
		if vl.ID != layerID {
			continue
		}
		if vl.TilesDir != "" {
			p := filepath.Join(vl.TilesDir, fmt.Sprintf("%d", z), fmt.Sprintf("%d", x), fmt.Sprintf("%d.pbf", y))
			if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
				return data, nil
			}
		}
		if vl.GeoJSONPath != "" {
			raw, err := os.ReadFile(vl.GeoJSONPath)
			if err != nil {
				return nil, err
			}
			return encodeGeoJSONToMVT(vl.ID, raw, z, x, y)
		}
		return nil, nil
	}
	return nil, ErrUnifiedMapNotFound
}

// encodeGeoJSONToMVT encodes GeoJSON features intersecting tile (z, x, y) into a gzip-compressed MVT v2 PBF.
func encodeGeoJSONToMVT(layerName string, raw []byte, z, x, y int) ([]byte, error) {
	var fc struct {
		Features []struct {
			Geometry struct {
				Type        string          `json:"type"`
				Coordinates json.RawMessage `json:"coordinates"`
			} `json:"geometry"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, err
	}
	const extent = 4096
	n := math.Pow(2, float64(z))
	lonLatToTileXY := func(lon, lat float64) (int32, int32) {
		tx := (lon + 180.0) / 360.0 * n
		latRad := lat * math.Pi / 180.0
		ty := (1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * n
		px := int32(math.Round((tx - float64(x)) * extent))
		py := int32(math.Round((ty - float64(y)) * extent))
		return px, py
	}
	inTile := func(px, py int32) bool {
		return px >= -256 && px <= extent+256 && py >= -256 && py <= extent+256
	}
	zigzag := func(v int32) uint64 {
		return uint64((v << 1) ^ (v >> 31))
	}
	cmd := func(id, count uint32) uint64 {
		return uint64((id & 0x7) | (count << 3))
	}
	appendVarint := func(buf *bytes.Buffer, v uint64) {
		for v >= 0x80 {
			buf.WriteByte(byte(v) | 0x80)
			v >>= 7
		}
		buf.WriteByte(byte(v))
	}
	appendTag := func(buf *bytes.Buffer, field uint32, wire uint32) {
		appendVarint(buf, uint64((field<<3)|wire))
	}
	appendBytes := func(buf *bytes.Buffer, field uint32, b []byte) {
		appendTag(buf, field, 2)
		appendVarint(buf, uint64(len(b)))
		buf.Write(b)
	}

	var featuresBuf bytes.Buffer
	featureCount := 0
	for idx, f := range fc.Features {
		var geomType uint32
		var geomCmds []uint64
		switch f.Geometry.Type {
		case "Point":
			var pt []float64
			if json.Unmarshal(f.Geometry.Coordinates, &pt) == nil && len(pt) >= 2 {
				px, py := lonLatToTileXY(pt[0], pt[1])
				if inTile(px, py) {
					geomType = 1
					geomCmds = append(geomCmds, cmd(1, 1), zigzag(px), zigzag(py))
				}
			}
		case "LineString":
			var line [][]float64
			if json.Unmarshal(f.Geometry.Coordinates, &line) == nil && len(line) >= 2 {
				var anyIn bool
				var cx, cy int32
				for i, pt := range line {
					if len(pt) < 2 {
						continue
					}
					px, py := lonLatToTileXY(pt[0], pt[1])
					if inTile(px, py) {
						anyIn = true
					}
					if i == 0 {
						geomCmds = append(geomCmds, cmd(1, 1), zigzag(px), zigzag(py))
						geomCmds = append(geomCmds, cmd(2, uint32(len(line)-1)))
					} else {
						geomCmds = append(geomCmds, zigzag(px-cx), zigzag(py-cy))
					}
					cx, cy = px, py
				}
				if anyIn {
					geomType = 2
				}
			}
		case "Polygon":
			var rings [][][]float64
			if json.Unmarshal(f.Geometry.Coordinates, &rings) == nil && len(rings) > 0 {
				var anyIn bool
				var cx, cy int32
				for _, ring := range rings {
					if len(ring) < 3 {
						continue
					}
					for i, pt := range ring {
						if len(pt) < 2 {
							continue
						}
						px, py := lonLatToTileXY(pt[0], pt[1])
						if inTile(px, py) {
							anyIn = true
						}
						if i == 0 {
							geomCmds = append(geomCmds, cmd(1, 1), zigzag(px), zigzag(py))
							geomCmds = append(geomCmds, cmd(2, uint32(len(ring)-1)))
						} else {
							geomCmds = append(geomCmds, zigzag(px-cx), zigzag(py-cy))
						}
						cx, cy = px, py
					}
					geomCmds = append(geomCmds, cmd(7, 1))
				}
				if anyIn {
					geomType = 3
				}
			}
		}
		if geomType == 0 || len(geomCmds) == 0 {
			continue
		}
		var feat bytes.Buffer
		appendTag(&feat, 1, 0)
		appendVarint(&feat, uint64(idx+1))
		appendTag(&feat, 3, 0)
		appendVarint(&feat, uint64(geomType))
		var gBuf bytes.Buffer
		for _, c := range geomCmds {
			appendVarint(&gBuf, c)
		}
		appendBytes(&feat, 4, gBuf.Bytes())
		appendBytes(&featuresBuf, 2, feat.Bytes())
		featureCount++
	}
	if featureCount == 0 {
		return nil, nil
	}

	var layer bytes.Buffer
	appendTag(&layer, 15, 0)
	appendVarint(&layer, 2) // version 2
	appendBytes(&layer, 1, []byte(layerName))
	layer.Write(featuresBuf.Bytes())
	appendTag(&layer, 5, 0)
	appendVarint(&layer, extent)

	var tile bytes.Buffer
	appendBytes(&tile, 3, layer.Bytes())

	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	_, _ = gw.Write(tile.Bytes())
	_ = gw.Close()
	return gz.Bytes(), nil
}
