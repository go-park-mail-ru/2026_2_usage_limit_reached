package outbox_worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	eventcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/events"
	"github.com/google/uuid"
)

const (
	retryDelay = 10 * time.Second
)

type Config struct {
	Interval  time.Duration `mapstructure:"interval"`
	BatchSize int           `mapstructure:"batch_size"`
}

func DefaultConfig() Config {
	return Config{Interval: time.Second, BatchSize: 100}
}

func (c Config) Validate() error {
	var errs []error
	if c.Interval <= 0 {
		errs = append(errs, fmt.Errorf("outbox worker: interval must be positive, got %s", c.Interval))
	}
	if c.BatchSize <= 0 {
		errs = append(errs, fmt.Errorf("outbox worker: batch_size must be positive, got %d", c.BatchSize))
	}
	return errors.Join(errs...)
}

type EventRepository interface {
	ListPending(ctx context.Context, limit int) ([]PendingEvent, error)
	MarkPublished(ctx context.Context, eventID uuid.UUID) error
	ScheduleRetry(ctx context.Context, eventID uuid.UUID, delay time.Duration) error
}

type PendingEvent struct {
	EventID    uuid.UUID
	Type       string
	OccurredAt time.Time
	Payload    json.RawMessage
}

type Publisher interface {
	Publish(ctx context.Context, key, id string, body []byte) error
}

type PublishWorker struct {
	repo      EventRepository
	source    string
	publisher Publisher
	config    Config
	logger    *slog.Logger
}

func NewPublishWorker(repo EventRepository, source string, publisher Publisher, cfg Config, logger *slog.Logger) *PublishWorker {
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

		body, err := json.Marshal(eventcontract.Message{
			EventID:    event.EventID,
			Source:     w.source,
			Type:       event.Type,
			OccurredAt: event.OccurredAt.UTC(),
			Payload:    event.Payload,
		})
		if err == nil {
			err = w.publisher.Publish(ctx, w.source+"."+event.Type, event.EventID.String(), body)
		}

		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}

			if retryErr := w.repo.ScheduleRetry(ctx, event.EventID, retryDelay); retryErr != nil {
				return 0, retryErr
			}

			return 0, fmt.Errorf("publish %s: %w", event.EventID, err)
		}

		if err := w.repo.MarkPublished(ctx, event.EventID); err != nil {
			return 0, err
		}
	}

	return len(events), nil
}
