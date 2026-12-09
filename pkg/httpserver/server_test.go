package httpserver

import (
	"testing"
	"time"
)

func TestDefaultConfigIncludesRequestAndFileTimeouts(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.RequestTimeout != 3*time.Second {
		t.Fatalf("request timeout = %s, want 3s", cfg.RequestTimeout)
	}
	if cfg.FileTransferTimeout <= cfg.RequestTimeout {
		t.Fatalf("file timeout %s must exceed request timeout %s", cfg.FileTransferTimeout, cfg.RequestTimeout)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
}
