package main

import (
	"context"
	"flag"
	"log"
	"log/slog"
	"os/signal"
	"syscall"

	contentbackfill "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/backfill"
	contentconfig "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/config"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
)

func main() {
	var (
		configPath string
		batchSize  int
	)

	flag.StringVar(&configPath, "config-file", contentconfig.DefaultConfigPath, "path to yaml config")
	flag.IntVar(&batchSize, "batch-size", contentbackfill.DefaultBatchSize, "posts per batch")
	flag.Parse()

	if err := run(configPath, batchSize); err != nil {
		log.Fatal(err)
	}
}

func run(configPath string, batchSize int) error {
	cfg, err := contentconfig.Load(configPath)
	if err != nil {
		return err
	}
	cfg.Postgres.MaxConns = 2
	cfg.Postgres.ApplicationName = "post-search-backfill"

	appLogger := logger.New(cfg.Log)

	db, err := postgres.NewClient(cfg.Postgres)
	if err != nil {
		return err
	}
	defer db.Close()

	postSanitizer, err := sanitizer.NewSanitizer(cfg.Sanitizer)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	stats, err := contentbackfill.NewRunner(db.Pool, postSanitizer, batchSize, appLogger).Run(ctx)
	if err != nil {
		return err
	}

	appLogger.Info("backfill finished",
		slog.Int64("fetched", stats.Fetched),
		slog.Int64("updated", stats.Updated),
	)

	return nil
}
