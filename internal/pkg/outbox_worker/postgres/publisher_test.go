package outbox_worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/outbox_worker/postgres/mock_outbox_worker_postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPublishBatchRetry(t *testing.T) {
	eventID := uuid.New()
	event := PendingEvent{
		EventID: eventID, Type: "comment_created",
		OccurredAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.FixedZone("MSK", 3*3600)),
		Payload:    json.RawMessage(`{"test":true}`),
	}
	cfg := DefaultConfig()
	repo := NewMockEventRepository(t)
	publisher := mock_outbox_worker_postgres.NewMockPublisher(t)
	repo.EXPECT().ListPending(mock.Anything, cfg.BatchSize).Return([]PendingEvent{event}, nil).Twice()
	validate := func(req messaging.PublishRequest) bool {
		require.Equal(t, "content.comment_created", req.Key)
		require.Equal(t, eventID.String(), req.ID)
		require.Empty(t, req.Headers)
		require.JSONEq(t, fmt.Sprintf(`{"event_id":"%s","source":"content","type":"comment_created","occurred_at":"2026-12-15T09:00:00Z","payload":{"test":true}}`, req.ID), string(req.Body))
		return true
	}
	publisher.EXPECT().Publish(mock.Anything, mock.MatchedBy(validate)).Return(context.DeadlineExceeded).Once()
	repo.EXPECT().ScheduleRetry(mock.Anything, eventID, time.Second, context.DeadlineExceeded).Return(nil).Once()
	publisher.EXPECT().Publish(mock.Anything, mock.MatchedBy(validate)).Return(nil).Once()
	repo.EXPECT().MarkPublished(mock.Anything, eventID).Return(nil).Once()

	worker := NewPublishWorker(repo, "content", publisher, cfg, slog.Default())
	_, err := worker.publishBatch(t.Context())
	require.ErrorIs(t, err, context.DeadlineExceeded)
	repo.AssertNotCalled(t, "MarkPublished", mock.Anything, mock.Anything)
	count, err := worker.publishBatch(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestPublishBatchAttemptLimit(t *testing.T) {
	id := uuid.New()
	cfg := DefaultConfig()
	cfg.MaxAttempts = 2
	repo := NewMockEventRepository(t)
	publisher := mock_outbox_worker_postgres.NewMockPublisher(t)
	failure := errors.New("broker unavailable")
	repo.EXPECT().ListPending(mock.Anything, cfg.BatchSize).Return([]PendingEvent{{EventID: id, Payload: json.RawMessage(`{}`), AttemptCount: 1}}, nil).Once()
	publisher.EXPECT().Publish(mock.Anything, mock.Anything).Return(failure).Once()
	repo.EXPECT().MarkFailed(mock.Anything, id, failure).Return(nil).Once()
	worker := NewPublishWorker(repo, "content", publisher, cfg, slog.Default())
	_, err := worker.publishBatch(t.Context())
	require.ErrorIs(t, err, failure)
	repo.AssertNotCalled(t, "ScheduleRetry", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestPublishBatchInvalidPayloadFailsImmediately(t *testing.T) {
	id := uuid.New()
	cfg := DefaultConfig()
	repo := NewMockEventRepository(t)
	publisher := mock_outbox_worker_postgres.NewMockPublisher(t)
	repo.EXPECT().ListPending(mock.Anything, cfg.BatchSize).Return([]PendingEvent{{EventID: id, Payload: json.RawMessage(`invalid`)}}, nil).Once()
	repo.EXPECT().MarkFailed(mock.Anything, id, mock.Anything).Return(nil).Once()
	worker := NewPublishWorker(repo, "content", publisher, cfg, slog.Default())
	_, err := worker.publishBatch(t.Context())
	require.Error(t, err)
	publisher.AssertNotCalled(t, "Publish", mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "ScheduleRetry", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func TestPublishBatchDrainsCurrentEventOnShutdown(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	id := uuid.New()
	next := uuid.New()
	cfg := DefaultConfig()
	repo := NewMockEventRepository(t)
	publisher := mock_outbox_worker_postgres.NewMockPublisher(t)

	repo.EXPECT().ListPending(mock.Anything, cfg.BatchSize).
		Return([]PendingEvent{
			{EventID: id, Payload: json.RawMessage("{}")},
			{EventID: next, Payload: json.RawMessage("{}")},
		}, nil).Once()

	publisher.EXPECT().Publish(mock.Anything, mock.MatchedBy(func(req messaging.PublishRequest) bool {
		return req.ID == id.String()
	})).RunAndReturn(func(workCtx context.Context, _ messaging.PublishRequest) error {
		stop() // SIGTERM received while the current Publish is in progress
		require.NoError(t, workCtx.Err())
		_, bounded := workCtx.Deadline()
		require.True(t, bounded)
		return nil // broker confirmed
	}).Once()

	repo.EXPECT().MarkPublished(mock.Anything, id).
		RunAndReturn(func(workCtx context.Context, _ uuid.UUID) error {
			require.NoError(t, workCtx.Err())
			return nil
		}).Once()

	w := NewPublishWorker(repo, "content", publisher, cfg, slog.Default())
	_, err := w.publishBatch(ctx)
	require.ErrorIs(t, err, context.Canceled)
	repo.AssertNotCalled(t, "MarkPublished", mock.Anything, next)
	repo.AssertNotCalled(t, "ScheduleRetry", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}
