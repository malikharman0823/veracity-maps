package services

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportTilesToXtraMapCacheAndPreview(t *testing.T) {
	pngBytes := makeValidPNG(t, 256, 256)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	outDir := t.TempDir()
	outPath := filepath.Join(outDir, "test_layer.xtramapcache")

	z := 2
	req := TileURLExportRequest{
		SourceType:  "xyz",
		Name:        "CLI Test Layer",
		ID:          "cli_test_layer",
		URLTemplate: srv.URL + "/{z}/{x}/{y}.png",
		Bounds:      []float64{-1, -1, 1, 1},
		MinZoom:     &z,
		MaxZoom:     &z,
		TileSize:    256,
		Workers:     2,
	}

	var progressCalls int
	count, err := ExportTilesToXtraMapCache(context.Background(), req, outPath, TileExportOptions{
		Client: srv.Client(),
		OnProgress: func(done, total int) {
			progressCalls++
		},
	})
	if err != nil {
		t.Fatalf("ExportTilesToXtraMapCache failed: %v", err)
	}
	if count != 4 || progressCalls != 4 {
		t.Fatalf("expected 4 tiles and 4 progress calls, got %d / %d", count, progressCalls)
	}

	if _, err := os.Stat(outPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary archive file should not remain after atomic rename")
	}

	zr, err := zip.OpenReader(outPath)
	if err != nil {
		t.Fatalf("zip.OpenReader: %v", err)
	}
	zr.Close()

	previewDir := filepath.Join(outDir, "preview")
	indexPath, err := ExtractXtraMapCachePreview(outPath, previewDir)
	if err != nil {
		t.Fatalf("ExtractXtraMapCachePreview failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("failed to read preview index.html: %v", err)
	}
	if !strings.Contains(string(htmlBytes), "CLI Test Layer") {
		t.Fatal("preview index.html missing layer name")
	}
}
