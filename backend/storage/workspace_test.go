package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTemporaryStorageIsolatedAndCleanupPreservesExistingFiles(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "existing-source.png")
	if err := os.WriteFile(legacy, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	sm, closeWorkspace, err := NewTemporaryStorageManager(base)
	if err != nil {
		t.Fatal(err)
	}
	defer closeWorkspace()
	for _, dir := range []string{sm.BaseSessionDir, sm.BaseProjectDir, sm.UploadDir, sm.ProcessedDir} {
		rel, err := filepath.Rel(base, dir)
		if err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("storage outside temporary base: %q", dir)
		}
	}
	if err := os.WriteFile(filepath.Join(sm.UploadDir, "new-source.png"), []byte("temporary"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := closeWorkspace(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sm.UploadDir); !os.IsNotExist(err) {
		t.Fatalf("run directory remains: %v", err)
	}
	data, err := os.ReadFile(legacy)
	if err != nil || string(data) != "keep" {
		t.Fatalf("existing source changed: %v", err)
	}
}

func TestCleanupAbandonedRunDirsRemovesOnlyExpiredRunDirs(t *testing.T) {
	base := t.TempDir()
	stale := filepath.Join(base, "run-stale")
	fresh := filepath.Join(base, "run-fresh")
	unrelated := filepath.Join(base, "exports")
	for _, d := range []string{stale, fresh, unrelated} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(stale, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	removed := CleanupAbandonedRunDirs(base, 24*time.Hour)
	if removed != 1 {
		t.Fatalf("expected 1 abandoned run dir removed, got %d", removed)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("expected stale run dir removed, got %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("expected fresh run dir preserved, got %v", err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("expected unrelated dir preserved, got %v", err)
	}
}
