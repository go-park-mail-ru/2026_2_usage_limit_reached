package worker

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/backoff"
	"github.com/google/uuid"
)

const (
	publicationCleanupBatchSize       = 32
	publicationCleanupWorkers         = 4
	publicationCleanupShutdownTimeout = 30 * time.Second
)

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
	if logger == nil {
		logger = slog.Default()
	}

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

	workCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()

	jobs := make(chan models.PublicationCleanup, len(ids))
	for _, cleanup := range ids {
		jobs <- cleanup
	}
	close(jobs)

	var workers sync.WaitGroup
	for range publicationCleanupWorkers {
		workers.Go(func() {
			w.runWorker(ctx, workCtx, jobs)
		})
	}

	done := make(chan struct{})
	go func() {
		workers.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		timer := time.NewTimer(publicationCleanupShutdownTimeout)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			cancel()
			<-done
		}
	}
}

func (w *PublicationCleanup) runWorker(ctx, workCtx context.Context, jobs <-chan models.PublicationCleanup) {
	for {
		select {
		case <-ctx.Done():
			return
		case cleanup, ok := <-jobs:
			if !ok || ctx.Err() != nil {
				return
			}
			w.cleanup(workCtx, cleanup)
		}
	}
}

func (w *PublicationCleanup) cleanup(ctx context.Context, cleanup models.PublicationCleanup) {
	id := cleanup.EventID
	err := w.client.CompletePublicationAudience(ctx, id)
	if err == nil {
		err = w.repo.CompletePublicationCleanup(ctx, id)
	}

	if err != nil && ctx.Err() == nil {
		err = errors.Join(err, w.repo.RetryPublicationCleanup(ctx, id, backoff.Exponential(cleanup.FailureCount, 10*time.Second, 10*time.Minute)))
		w.logger.ErrorContext(ctx, "complete publication cleanup", "eventID", id, "error", err)
	}
}
