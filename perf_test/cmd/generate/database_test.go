package main

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Для каждого теста создаём отдельную БД.
func newTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}

	dsn := os.Getenv("PERF_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PERF_TEST_DATABASE_URL or run make test-integration")
	}

	u, err := url.Parse(dsn)
	if err != nil || u.Scheme != "postgres" || u.User == nil ||
		u.User.Username() != "perf" || u.Path != "/ulr_perf" ||
		net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() {
		t.Fatal("expected postgres://perf@loopback:port/ulr_perf")
	}
	// Другие параметры DSN могут переопределить адрес или имя БД.
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		t.Fatal(err)
	}

	for k := range q {
		if k != "sslmode" {
			t.Fatalf("unsupported integration database option %q", k)
		}
	}

	admin, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(admin.Close)

	name := "ulr_perf_it_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE DATABASE "+identifier+" TEMPLATE template0"); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+identifier); err != nil {
			t.Errorf("drop temporary database %s: %v", name, err)
		}
	})

	u.Path = "/" + name
	u.RawPath = ""
	migrateURL := *u
	migrateURL.Scheme = "pgx5"
	dir, err := filepath.Abs("../../../database/migrations")
	if err != nil {
		t.Fatal(err)
	}

	source := (&url.URL{Scheme: "file", Path: filepath.ToSlash(dir)}).String()
	m, err := migrate.New(source, migrateURL.String())
	if err != nil {
		t.Fatal(err)
	}

	upErr := m.Up()
	sourceErr, dbErr := m.Close()
	if err := errors.Join(upErr, sourceErr, dbErr); err != nil {
		t.Fatal(err)
	}

	pool, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	t.Logf("temporary database: %s", name)
	return pool
}
