package config

import (
	"testing"
	"time"
)

func TestStandaloneConfigDoesNotRequireAccountsDatabaseOrEmail(t *testing.T) {
	cfg := &Config{Environment: "production", WorkspaceTTL: time.Hour, MaxUploadSizeBytes: 1024}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("standalone production configuration rejected: %v", err)
	}
}

func TestStandaloneConfigRejectsInvalidResourceLimits(t *testing.T) {
	for _, cfg := range []Config{
		{WorkspaceTTL: 0, MaxUploadSizeBytes: 1024},
		{WorkspaceTTL: time.Hour, MaxUploadSizeBytes: 0},
		{WorkspaceTTL: time.Hour, MaxUploadSizeBytes: -1},
	} {
		if err := cfg.Validate(); err == nil {
			t.Errorf("invalid resource limits accepted: ttl=%v upload=%d", cfg.WorkspaceTTL, cfg.MaxUploadSizeBytes)
		}
	}
}
