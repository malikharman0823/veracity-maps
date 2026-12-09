package services

import (
	"context"
	"strings"
	"testing"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
)

func TestGetBaseLayerPreview_ProviderAwareAPIConfig(t *testing.T) {
	svc := NewBaseLayerService(nil, nil, nil, nil)
	ctx := context.Background()

	// 1. Default World Map -> maplibre provider & tile_url
	worldPrev, err := svc.GetBaseLayerPreview(ctx, "standalone", models.BaseLayerTypeWorldMap)
	if err != nil {
		t.Fatalf("GetBaseLayerPreview world_map failed: %v", err)
	}
	if worldPrev.Provider != "maplibre" {
		t.Fatalf("expected provider=maplibre, got %q", worldPrev.Provider)
	}
	if worldPrev.APIConfig["provider"] != "maplibre" || worldPrev.APIConfig["renderer"] != "maplibre" {
		t.Fatalf("unexpected world_map api_config: %+v", worldPrev.APIConfig)
	}

	// 2. Mappls + Ujjain CCTV -> mappls provider & sdk_config_endpoint (no secret values)
	mapplsPrev, err := svc.GetBaseLayerPreview(ctx, "standalone", models.BaseLayerIDMapplsUjjainCCTV)
	if err != nil {
		t.Fatalf("GetBaseLayerPreview mappls_ujjain_cctv failed: %v", err)
	}
	if mapplsPrev.Provider != "mappls" {
		t.Fatalf("expected provider=mappls, got %q", mapplsPrev.Provider)
	}
	if mapplsPrev.APIConfig["provider"] != "mappls" || mapplsPrev.APIConfig["sdk_config_endpoint"] != "/api/base-layers/mappls/sdk-config" {
		t.Fatalf("unexpected mappls api_config: %+v", mapplsPrev.APIConfig)
	}
	if mapplsPrev.APIConfig["include_wms"] != true {
		t.Fatalf("expected include_wms=true for composite mappls layer, got %+v", mapplsPrev.APIConfig)
	}

	// 3. USCL Kumbh Mela WMTS -> wmts provider & tile_url
	wmtsPrev, err := svc.GetBaseLayerPreview(ctx, "standalone", models.BaseLayerIDUSCLKumbhMela)
	if err != nil {
		t.Fatalf("GetBaseLayerPreview uscl_kumbh_mela failed: %v", err)
	}
	if wmtsPrev.APIConfig["provider"] != "wmts" || wmtsPrev.APIConfig["renderer"] != "maplibre" {
		t.Fatalf("unexpected wmts api_config: %+v", wmtsPrev.APIConfig)
	}
	if wmtsPrev.TileURL == "" || wmtsPrev.APIConfig["tile_url"] != wmtsPrev.TileURL {
		t.Fatalf("expected matching tile_url in preview and api_config")
	}
}

func TestGetLiveMapDisplay_ReflectsSelectedBaseLayer(t *testing.T) {
	blRepo := repository.NewMemoryBaseLayerRepository()
	svc := NewBaseLayerService(blRepo, nil, nil, nil)
	ctx := context.Background()

	// 1. Direct base layer live map for Mappls + Ujjain CCTV
	directLive, err := svc.GetBaseLayerLiveMapDisplay(ctx, "standalone", models.BaseLayerIDMapplsUjjainCCTV, "http://localhost:8000")
	if err != nil {
		t.Fatalf("GetBaseLayerLiveMapDisplay failed: %v", err)
	}
	if directLive.BaseLayerID != models.BaseLayerIDMapplsUjjainCCTV {
		t.Fatalf("expected base_layer_id=%q, got %q", models.BaseLayerIDMapplsUjjainCCTV, directLive.BaseLayerID)
	}
	if directLive.Display.Mode != "mappls_composite" {
		t.Fatalf("expected mode=mappls_composite, got %q", directLive.Display.Mode)
	}
	if directLive.Display.Overlay == nil || len(directLive.Display.Overlay.Tiles) == 0 {
		t.Fatalf("expected non-empty WMS overlay for composite Mappls base layer")
	}
	if !strings.HasPrefix(directLive.Endpoints.ViewURL, "http://localhost:8000/api/base-layers/") {
		t.Fatalf("unexpected view_url: %q", directLive.Endpoints.ViewURL)
	}

	// 2. Workspace-scoped live map reflects selected base layer & updates when selection changes
	wsID := "ws_live_map_test"
	opacity := 0.75
	visible := true
	if _, err := svc.SelectWorkspaceBaseLayer(ctx, "standalone", wsID, models.SelectWorkspaceBaseLayerRequest{
		BaseLayerID: models.BaseLayerIDMapplsUjjainCCTV,
		Opacity:     &opacity,
		Visibility:  &visible,
	}); err != nil {
		t.Fatalf("SelectWorkspaceBaseLayer mappls_ujjain_cctv failed: %v", err)
	}

	wsLive1, err := svc.GetWorkspaceLiveMapDisplay(ctx, "standalone", wsID, "http://localhost:8000")
	if err != nil {
		t.Fatalf("GetWorkspaceLiveMapDisplay failed: %v", err)
	}
	if wsLive1.WorkspaceID != wsID || wsLive1.BaseLayerID != models.BaseLayerIDMapplsUjjainCCTV {
		t.Fatalf("unexpected workspace live map selection: %+v", wsLive1)
	}
	if wsLive1.Opacity != 0.75 || !wsLive1.Visible {
		t.Fatalf("expected opacity=0.75 visible=true, got opacity=%v visible=%v", wsLive1.Opacity, wsLive1.Visible)
	}

	// Switch to USCL Kumbh Mela Basemap and verify live map reflects it
	if _, err := svc.SelectWorkspaceBaseLayer(ctx, "standalone", wsID, models.SelectWorkspaceBaseLayerRequest{
		BaseLayerID: models.BaseLayerIDUSCLKumbhMela,
	}); err != nil {
		t.Fatalf("SelectWorkspaceBaseLayer uscl_kumbh_mela failed: %v", err)
	}
	wsLive2, err := svc.GetWorkspaceLiveMapDisplay(ctx, "standalone", wsID, "http://localhost:8000")
	if err != nil {
		t.Fatalf("GetWorkspaceLiveMapDisplay after switch failed: %v", err)
	}
	if wsLive2.BaseLayerID != models.BaseLayerIDUSCLKumbhMela || wsLive2.Display.Mode != "mappls_overlay" {
		t.Fatalf("expected uscl_kumbh_mela in mappls_overlay mode, got id=%q mode=%q", wsLive2.BaseLayerID, wsLive2.Display.Mode)
	}
	if wsLive2.Display.Overlay == nil || len(wsLive2.Display.Overlay.Tiles) == 0 || !strings.Contains(wsLive2.Display.Overlay.Tiles[0], "uscl_kumbh_mela") {
		t.Fatalf("expected USCL WMTS tile URL in overlay, got %+v", wsLive2.Display.Overlay)
	}

	htmlOut := RenderLiveMapHTML(wsLive2)
	if !strings.Contains(htmlOut, "window.mappls.Map") || !strings.Contains(htmlOut, "USCL Kumbh Mela Basemap") {
		t.Fatalf("expected rendered HTML to include Mappls.Map and selected base layer name")
	}
}
