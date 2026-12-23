package outbox_worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	eventcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/events"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/backoff"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"
	"github.com/google/uuid"
)

type Config struct {
	Interval    time.Duration `mapstructure:"interval"`
	BatchSize   int           `mapstructure:"batch_size"`
	MaxAttempts int           `mapstructure:"max_attempts"`
}

func DefaultConfig() Config {
	return Config{Interval: time.Second, BatchSize: 100, MaxAttempts: 360}
}

func (c Config) Validate() error {
	var errs []error
	if c.Interval <= 0 {
		errs = append(errs, fmt.Errorf("outbox worker: interval must be positive, got %s", c.Interval))
	}
	if c.BatchSize <= 0 {
		errs = append(errs, fmt.Errorf("outbox worker: batch_size must be positive, got %d", c.BatchSize))
	}
	if c.MaxAttempts <= 0 {
		errs = append(errs, fmt.Errorf("outbox worker: max_attempts must be positive, got %d", c.MaxAttempts))
	}
	return errors.Join(errs...)
}

type EventRepository interface {
	ListPending(ctx context.Context, limit int) ([]PendingEvent, error)
	MarkPublished(ctx context.Context, eventID uuid.UUID) error
	ScheduleRetry(ctx context.Context, eventID uuid.UUID, delay time.Duration, cause error) error
	MarkFailed(ctx context.Context, eventID uuid.UUID, cause error) error
}

type PendingEvent struct {
	EventID      uuid.UUID
	Type         string
	OccurredAt   time.Time
	Payload      json.RawMessage
	AttemptCount int
}

type Publisher interface {
	Publish(ctx context.Context, req messaging.PublishRequest) error
}

type PublishWorker struct {
	repo      EventRepository
	source    string
	publisher Publisher
	config    Config
	logger    *slog.Logger
}

func NewPublishWorker(repo EventRepository, source string, publisher Publisher, cfg Config, logger *slog.Logger) *PublishWorker {
	if logger == nil {
		logger = slog.Default()
	}

	return &PublishWorker{
		repo:      repo,
		source:    source,
		publisher: publisher,
		config:    cfg,
		logger:    logger,
	}
}

func (w *PublishWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.config.Interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		count, err := w.publishBatch(ctx)
		if err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "outbox publish failed", "error", err)
		}

		if err == nil && count == w.config.BatchSize {
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *PublishWorker) publishBatch(ctx context.Context) (int, error) {
	events, err := w.repo.ListPending(ctx, w.config.BatchSize)
	if err != nil {
		return 0, err
	}

	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return 0, err
		}

		if err := w.publishEvent(ctx, event); err != nil {
			return 0, err
		}
	}

	return len(events), nil
}

const eventTimeout = 10 * time.Second

func (w *PublishWorker) publishEvent(intakeCtx context.Context, event PendingEvent) error {
	if err := intakeCtx.Err(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(intakeCtx), eventTimeout)
	defer cancel()

	body, err := json.Marshal(eventcontract.Message{
		EventID:    event.EventID,
		Source:     w.source,
		Type:       event.Type,
		OccurredAt: event.OccurredAt.UTC(),
		Payload:    event.Payload,
	})
	permanent := false
	if err != nil {
		permanent = true
	} else {
		err = w.publisher.Publish(ctx, messaging.PublishRequest{Key: w.source + "." + event.Type, ID: event.EventID.String(), Body: body})
	}

	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if permanent || event.AttemptCount+1 >= w.config.MaxAttempts {
			if failErr := w.repo.MarkFailed(ctx, event.EventID, err); failErr != nil {
				return failErr
			}
			w.logger.ErrorContext(ctx, "outbox event marked failed", "eventID", event.EventID, "error", err)
		} else {
			delay := backoff.Exponential(event.AttemptCount, time.Second, time.Minute)
			if retryErr := w.repo.ScheduleRetry(ctx, event.EventID, delay, err); retryErr != nil {
				return retryErr
			}
		}

		return fmt.Errorf("publish %s: %w", event.EventID, err)
	}

	if err := w.repo.MarkPublished(ctx, event.EventID); err != nil {
		return err
	}
	return nil
}
