package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/worker/mock_notification_worker"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPublicationCleanupRetryAndSuccess(t *testing.T) {
	id := uuid.New()
	repo := mock_notification_worker.NewMockPublicationCleanupRepository(t)
	client := mock_notification_worker.NewMockPublicationCleanupClient(t)
	repo.EXPECT().PendingPublicationCleanup(mock.Anything, publicationCleanupBatchSize).
		Return([]models.PublicationCleanup{{EventID: id, FailureCount: 2}}, nil).Twice()
	client.EXPECT().CompletePublicationAudience(mock.Anything, id).Return(errors.New("unavailable")).Once()
	repo.EXPECT().RetryPublicationCleanup(mock.Anything, id, 40*time.Second).Return(nil).Once()
	client.EXPECT().CompletePublicationAudience(mock.Anything, id).Return(nil).Once()
	repo.EXPECT().CompletePublicationCleanup(mock.Anything, id).Return(nil).Once()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := NewPublicationCleanup(repo, client, logger)
	worker.process(t.Context())
	repo.AssertNotCalled(t, "CompletePublicationCleanup", mock.Anything, mock.Anything)
	worker.process(t.Context())
}

func TestPublicationCleanupDrainsActiveWorkers(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	repo := mock_notification_worker.NewMockPublicationCleanupRepository(t)
	client := mock_notification_worker.NewMockPublicationCleanupClient(t)
	items := make([]models.PublicationCleanup, publicationCleanupWorkers+1)
	for i := range items {
		items[i].EventID = uuid.New()
	}
	repo.EXPECT().PendingPublicationCleanup(mock.Anything, publicationCleanupBatchSize).Return(items, nil).Once()

	started := make(chan struct{}, publicationCleanupWorkers)
	release := make(chan struct{})
	client.EXPECT().CompletePublicationAudience(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, id uuid.UUID) error {
			started <- struct{}{}
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}).Times(publicationCleanupWorkers)
	repo.EXPECT().CompletePublicationCleanup(mock.Anything, mock.Anything).Return(nil).Times(publicationCleanupWorkers)

	worker := NewPublicationCleanup(repo, client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan struct{})
	go func() {
		worker.process(ctx)
		close(done)
	}()
	for range publicationCleanupWorkers {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("expected four active cleanups")
		}
	}
	stop()
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cleanup did not finish")
	}
	repo.AssertNotCalled(t, "RetryPublicationCleanup", mock.Anything, mock.Anything, mock.Anything)
	require.Equal(t, context.Canceled, ctx.Err())
}
