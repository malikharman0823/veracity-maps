package storage

import (
	"os"
	"path/filepath"
	"testing"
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
