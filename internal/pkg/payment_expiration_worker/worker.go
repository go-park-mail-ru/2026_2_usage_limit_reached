package paymentexpirationworker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

type PaymentWorker interface {
	ReconcileProcessingAttempts(ctx context.Context, limit int) (int, error)
	CancelExpiredOrders(ctx context.Context, limit int, processingAttemptTimeout time.Duration) (int, error)
}

type Config struct {
	Interval                 time.Duration `mapstructure:"interval"`
	BatchSize                int           `mapstructure:"batch_size"`
	ProcessingAttemptTimeout time.Duration `mapstructure:"processing_attempt_timeout"`
	IterationTimeout         time.Duration `mapstructure:"iteration_timeout"`
}

func DefaultConfig() Config {
	return Config{
		Interval:                 30 * time.Second,
		BatchSize:                100,
		ProcessingAttemptTimeout: 10 * time.Minute,
		IterationTimeout:         3 * time.Second,
	}
}

func (c Config) Validate() error {
	var errs []error

	if c.Interval <= 0 {
		errs = append(errs, fmt.Errorf("payment expiration worker: interval must be positive, got %s", c.Interval))
	}
	if c.BatchSize <= 0 {
		errs = append(errs, fmt.Errorf("payment expiration worker: batch_size must be positive, got %d", c.BatchSize))
	}
	if c.ProcessingAttemptTimeout <= 0 {
		errs = append(errs, fmt.Errorf(
			"payment expiration worker: processing_attempt_timeout must be positive, got %s",
			c.ProcessingAttemptTimeout,
		))
	}
	if c.IterationTimeout <= 0 {
		errs = append(errs, fmt.Errorf("payment expiration worker: iteration_timeout must be positive, got %s", c.IterationTimeout))
	}

	return errors.Join(errs...)
}

func RunExpirationWorker(ctx context.Context, worker PaymentWorker, cfg Config, logger *slog.Logger) {
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	process := func() {
		iterationCtx, cancel := context.WithTimeout(ctx, cfg.IterationTimeout)
		reconciled, err := worker.ReconcileProcessingAttempts(iterationCtx, cfg.BatchSize)
		cancel()
		if err != nil {
			logger.ErrorContext(ctx, "failed to reconcile processing payment attempts", "error", err)
		} else if reconciled > 0 {
			logger.InfoContext(ctx, "processing payment attempts reconciled", "count", reconciled)
		}

		iterationCtx, cancel = context.WithTimeout(ctx, cfg.IterationTimeout)
		count, err := worker.CancelExpiredOrders(iterationCtx, cfg.BatchSize, cfg.ProcessingAttemptTimeout)
		cancel()
		if err != nil {
			logger.ErrorContext(ctx, "failed to cancel expired payment orders", "error", err)
			return
		}

		if count > 0 {
			logger.InfoContext(ctx, "expired payment orders canceled", "count", count)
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
