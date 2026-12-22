package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/backoff"
	"github.com/google/uuid"
)

const publicationCleanupBatchSize = 32

type PublicationCleanupRepository interface {
	PendingPublicationCleanup(context.Context, int) ([]models.PublicationCleanup, error)
	CompletePublicationCleanup(context.Context, uuid.UUID) error
	RetryPublicationCleanup(context.Context, uuid.UUID, time.Duration) error
}

type PublicationCleanupClient interface {
	CompletePublicationAudience(context.Context, uuid.UUID) error
}

type PublicationCleanup struct {
	repo   PublicationCleanupRepository
	client PublicationCleanupClient
	logger *slog.Logger
}

func NewPublicationCleanup(repo PublicationCleanupRepository, client PublicationCleanupClient, logger *slog.Logger) *PublicationCleanup {
	return &PublicationCleanup{repo: repo, client: client, logger: logger}
}

func (w *PublicationCleanup) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for ctx.Err() == nil {
		w.process(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (w *PublicationCleanup) process(ctx context.Context) {
	ids, err := w.repo.PendingPublicationCleanup(ctx, publicationCleanupBatchSize)
	if err != nil {
		if ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "list publication cleanups", "error", err)
		}
		return
	}

	for _, cleanup := range ids {
		id := cleanup.EventID
		if ctx.Err() != nil {
			return
		}

		err := w.client.CompletePublicationAudience(ctx, id)
		if err == nil {
			err = w.repo.CompletePublicationCleanup(ctx, id)
		}

		if err != nil && ctx.Err() == nil {
			err = errors.Join(err, w.repo.RetryPublicationCleanup(ctx, id, backoff.Exponential(cleanup.FailureCount, 10*time.Second, 10*time.Minute)))
			w.logger.ErrorContext(ctx, "complete publication cleanup", "eventID", id, "error", err)
		}
	}
}
