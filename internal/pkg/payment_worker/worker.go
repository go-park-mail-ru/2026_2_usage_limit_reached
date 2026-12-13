package paymentworker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

type PaymentWorker interface {
	ProcessAuthorPayouts(ctx context.Context, limit int) (int, error)
	ProcessRefunds(ctx context.Context, limit int) (int, error)
	RenewSubscriptions(ctx context.Context, limit int) (int, error)
	ReconcileProcessingOrders(ctx context.Context, limit int) (int, error)
	CancelExpiredOrders(ctx context.Context, limit int, processingTimeout time.Duration) (int, error)
}

type Config struct {
	Interval          time.Duration `mapstructure:"interval"`
	BatchSize         int           `mapstructure:"batch_size"`
	ProcessingTimeout time.Duration `mapstructure:"processing_timeout"`
}

func DefaultConfig() Config {
	return Config{
		Interval:          30 * time.Second,
		BatchSize:         100,
		ProcessingTimeout: 10 * time.Minute,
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
	if c.ProcessingTimeout <= 0 {
		errs = append(errs, fmt.Errorf(
			"payment expiration worker: processing_timeout must be positive, got %s",
			c.ProcessingTimeout,
		))
	}

	return errors.Join(errs...)
}

func RunPaymentWorker(ctx context.Context, worker PaymentWorker, cfg Config, logger *slog.Logger) {
	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	process := func() {
		reconciled, err := worker.ReconcileProcessingOrders(ctx, cfg.BatchSize)
		if err != nil {
			logger.ErrorContext(ctx, "failed to reconcile processing payment orders", "error", err)
		} else if reconciled > 0 {
			logger.InfoContext(ctx, "processing payment orders reconciled", "count", reconciled)
		}

		renewed, err := worker.RenewSubscriptions(ctx, cfg.BatchSize)
		if err != nil {
			logger.ErrorContext(ctx, "failed to renew subscriptions", "error", err)
		} else if renewed > 0 {
			logger.InfoContext(ctx, "subscriptions renewed", "count", renewed)
		}

		refunded, err := worker.ProcessRefunds(ctx, cfg.BatchSize)
		if err != nil {
			logger.ErrorContext(ctx, "failed to process refunds", "error", err)
		} else if refunded > 0 {
			logger.InfoContext(ctx, "refunds processed", "count", refunded)
		}

		paidOut, err := worker.ProcessAuthorPayouts(ctx, cfg.BatchSize)
		if err != nil {
			logger.ErrorContext(ctx, "failed to process author payouts", "error", err)
		} else if paidOut > 0 {
			logger.InfoContext(ctx, "author payouts processed", "count", paidOut)
		}

		count, err := worker.CancelExpiredOrders(ctx, cfg.BatchSize, cfg.ProcessingTimeout)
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
