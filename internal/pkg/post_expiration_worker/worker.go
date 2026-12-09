package postexpirationworker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

type ExpiredPostRepository interface {
	DraftExpiredPosts(ctx context.Context, limit int) (int, error)
}

type Config struct {
	Interval         time.Duration `mapstructure:"interval"`
	BatchSize        int           `mapstructure:"batch_size"`
	IterationTimeout time.Duration `mapstructure:"iteration_timeout"`
}

func DefaultConfig() Config {
	return Config{
		Interval:         30 * time.Second,
		BatchSize:        100,
		IterationTimeout: 3 * time.Second,
	}
}

func (c Config) Validate() error {
	var errs []error

	if c.Interval <= 0 {
		errs = append(errs, fmt.Errorf("post expiration worker: interval must be positive, got %s", c.Interval))
	}
	if c.BatchSize <= 0 {
		errs = append(errs, fmt.Errorf("post expiration worker: batch_size must be positive, got %d", c.BatchSize))
	}
	if c.IterationTimeout <= 0 {
		errs = append(errs, fmt.Errorf("post expiration worker: iteration_timeout must be positive, got %s", c.IterationTimeout))
	}

	return errors.Join(errs...)
}

func RunExpirationWorker(ctx context.Context, repo ExpiredPostRepository, cfg Config, logger *slog.Logger) {
	runExpirationWorker(ctx, repo, logger, cfg)
}

func runExpirationWorker(ctx context.Context, repo ExpiredPostRepository, logger *slog.Logger, cfg Config) {
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	process := func() {
		total := 0

		for ctx.Err() == nil {
			iterationCtx, cancel := context.WithTimeout(ctx, cfg.IterationTimeout)
			count, err := repo.DraftExpiredPosts(iterationCtx, cfg.BatchSize)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					logger.ErrorContext(ctx, "failed to draft expired posts", "error", err)
				}
				return
			}

			total += count

			if count < cfg.BatchSize {
				break
			}
		}

		if total > 0 {
			logger.InfoContext(ctx, "expired posts moved to drafts", "count", total)
		}
	}

	process()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			process()
		}
	}
}
