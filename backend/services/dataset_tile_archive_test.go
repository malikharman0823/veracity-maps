package services

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/malikharman0823/veracity-maps/config"
	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
	"github.com/malikharman0823/veracity-maps/storage"
)

func makeTestPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 5, G: 250, B: 111, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestImportTileArchiveZip_XYZAndXtraMapCache(t *testing.T) {
	tmpDir := t.TempDir()
	sm, err := storage.NewStorageManager(
		filepath.Join(tmpDir, "sessions"),
		filepath.Join(tmpDir, "processed"),
		filepath.Join(tmpDir, "exports"),
	)
	if err != nil {
		t.Fatalf("NewStorageManager: %v", err)
	}
	repo := repository.NewSessionRepository()
	cfg := &config.Config{MaxUploadSizeBytes: 100 << 20}
	dsSvc := NewDatasetService(cfg, repo, sm)
	blRepo := repository.NewMemoryBaseLayerRepository()
	blSvc := NewBaseLayerService(blRepo, repo, nil, cfg)

	sess := repo.CreateSession()
	sessionID := sess.ID

	pngBytes := makeTestPNGBytes(t)

	// 1. XYZ Slippy Tile ZIP (like Custom_Base_Layer_(3).zip)
	xyzZip := filepath.Join(tmpDir, "xyz_tiles.zip")
	{
		f, err := os.Create(xyzZip)
		if err != nil {
			t.Fatalf("Create xyzZip: %v", err)
		}
		zw := zip.NewWriter(f)
		for _, name := range []string{"11/1445/893.png", "11/1445/894.png", "metadata.json"} {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatalf("zw.Create(%s): %v", name, err)
			}
			if name == "metadata.json" {
				_, _ = w.Write([]byte(`{"name":"test"}`))
			} else {
				_, _ = w.Write(pngBytes)
			}
		}
		_ = zw.Close()
		_ = f.Close()
	}

	ds1Dir := filepath.Join(tmpDir, "ds1")
	ds1, err := dsSvc.handleZipDataset(sessionID, "ds_xyz_1", ds1Dir, xyzZip, "Custom_Base_Layer_(3).zip", 1024, "hash1")
	if err != nil {
		t.Fatalf("handleZipDataset(XYZ): %v", err)
	}
	if ds1.TileStatus != "completed" || ds1.GeoreferenceStatus != "completed" {
		t.Fatalf("unexpected status: tile=%s georef=%s", ds1.TileStatus, ds1.GeoreferenceStatus)
	}
	if _, err := os.Stat(filepath.Join(ds1Dir, "tiles_xyz", "11", "1445", "893.png")); err != nil {
		t.Fatalf("expected extracted tile 11/1445/893.png: %v", err)
	}
	bl1, err := blSvc.RegisterBaseLayer(context.Background(), sessionID, models.CreateBaseLayerRequest{
		DatasetID: ds1.ID,
		Name:      "XYZ Base Layer",
	})
	if err != nil {
		t.Fatalf("RegisterBaseLayer(XYZ): %v", err)
	}
	if bl1.RenderingSource["mode"] != "tiles" {
		t.Fatalf("expected rendering mode=tiles, got %v", bl1.RenderingSource["mode"])
	}

	// 2. .xtramapcache ZIP
	xtraZip := filepath.Join(tmpDir, "custom_xtramapcache.zip")
	{
		f, err := os.Create(xtraZip)
		if err != nil {
			t.Fatalf("Create xtraZip: %v", err)
		}
		zw := zip.NewWriter(f)
		w1, _ := zw.Create("custom_layer/custom_layer_1445_893_11.xtramapcache")
		_, _ = w1.Write(pngBytes)
		w2, _ := zw.Create("custom_layer/dxcache.map")
		_, _ = w2.Write([]byte("custom_layer_1445_893_11.xtramapcache:1:100\r\n"))
		_ = zw.Close()
		_ = f.Close()
	}

	ds2Dir := filepath.Join(tmpDir, "ds2")
	ds2, err := dsSvc.handleZipDataset(sessionID, "ds_xtra_2", ds2Dir, xtraZip, "custom_xtramapcache.zip", 1024, "hash2")
	if err != nil {
		t.Fatalf("handleZipDataset(xtramapcache): %v", err)
	}
	if ds2.ExtractedMetadata["source_format"] != "xtramapcache" {
		t.Fatalf("expected source_format=xtramapcache, got %v", ds2.ExtractedMetadata["source_format"])
	}
	if _, err := os.Stat(filepath.Join(ds2Dir, "tiles_xyz", "11", "1445", "893.png")); err != nil {
		t.Fatalf("expected extracted xtramapcache tile 11/1445/893.png: %v", err)
	}

	// 3. Direct .xtramapcache tile upload (single tile file)
	singleTilePath := filepath.Join(tmpDir, "uscl_1445_893_11.xtramapcache")
	if err := os.WriteFile(singleTilePath, pngBytes, 0644); err != nil {
		t.Fatalf("WriteFile single tile: %v", err)
	}
	ds3Dir := filepath.Join(tmpDir, "ds3")
	ds3, err := dsSvc.handleXtraMapCacheUpload(sessionID, "ds_xtra_single", ds3Dir, singleTilePath, "uscl_1445_893_11.xtramapcache", int64(len(pngBytes)), "hash3")
	if err != nil {
		t.Fatalf("handleXtraMapCacheUpload(single): %v", err)
	}
	if ds3.ExtractedMetadata["source_format"] != "xtramapcache" || ds3.TileStatus != "completed" {
		t.Fatalf("unexpected single xtramapcache metadata/status: %+v %s", ds3.ExtractedMetadata, ds3.TileStatus)
	}

	// 4. Vector .pbf tile archive wrapped as .xtramapcache (like odisha4kgeo.xtramapcache)
	pbfZip := filepath.Join(tmpDir, "odisha4kgeo.xtramapcache")
	{
		f, err := os.Create(pbfZip)
		if err != nil {
			t.Fatalf("Create pbfZip: %v", err)
		}
		zw := zip.NewWriter(f)
		w1, _ := zw.Create("12/3009/1805.pbf")
		_, _ = w1.Write([]byte{0x1a, 0x00})
		w2, _ := zw.Create("metadata.json")
		_, _ = w2.Write([]byte(`{"name":"odisha4kgeo"}`))
		_ = zw.Close()
		_ = f.Close()
	}
	ds4Dir := filepath.Join(tmpDir, "ds4")
	ds4, err := dsSvc.handleXtraMapCacheUpload(sessionID, "ds_pbf_4", ds4Dir, pbfZip, "odisha4kgeo.xtramapcache", 512, "hash4")
	if err != nil {
		t.Fatalf("handleXtraMapCacheUpload(pbf): %v", err)
	}
	if ds4.ExtractedMetadata["tile_format"] != "pbf" {
		t.Fatalf("expected tile_format=pbf, got %v", ds4.ExtractedMetadata["tile_format"])
	}
	if _, err := os.Stat(filepath.Join(ds4Dir, "tiles_xyz", "12", "3009", "1805.pbf")); err != nil {
		t.Fatalf("expected extracted pbf tile 12/3009/1805.pbf: %v", err)
	}
}
