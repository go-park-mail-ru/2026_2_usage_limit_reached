package postgres

import (
	"net/url"
	"testing"
)

func TestDSNIncludesApplicationName(t *testing.T) {
	cfg := DefaultConfig()
	cfg.User = "app"
	cfg.Password = "password"
	cfg.DB = "test"
	cfg.ApplicationName = "content"

	dsn, err := url.Parse(cfg.DSN())
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	if got := dsn.Query().Get("application_name"); got != "content" {
		t.Fatalf("application_name = %q, want content", got)
	}
}
