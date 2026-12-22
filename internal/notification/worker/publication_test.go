package worker

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/worker/mock_notification_worker"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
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
