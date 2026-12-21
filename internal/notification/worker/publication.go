package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

type PublicationCleanupRepository interface {
	PendingPublicationCleanup(context.Context, int) ([]uuid.UUID, error)
	CompletePublicationCleanup(context.Context, uuid.UUID) error
	RetryPublicationCleanup(context.Context, uuid.UUID) error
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
	ids, err := w.repo.PendingPublicationCleanup(ctx, 32)
	if err != nil {
		if ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "list publication cleanups", "error", err)
		}
		return
	}

	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}

		err := w.client.CompletePublicationAudience(ctx, id)
		if err == nil {
			err = w.repo.CompletePublicationCleanup(ctx, id)
		}

		if err != nil && ctx.Err() == nil {
			err = errors.Join(err, w.repo.RetryPublicationCleanup(ctx, id))
			w.logger.ErrorContext(ctx, "complete publication cleanup", "eventID", id, "error", err)
		}
	}
}
