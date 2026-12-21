package outbox_worker

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type publishFunc func(context.Context, string, string, []byte) error

func (f publishFunc) Publish(ctx context.Context, key, id string, body []byte) error {
	return f(ctx, key, id, body)
}

type testEventRepository struct {
	event      PendingEvent
	retried    []uuid.UUID
	retryDelay time.Duration
	published  []uuid.UUID
}

func (r *testEventRepository) ListPending(context.Context, int) ([]PendingEvent, error) {
	return []PendingEvent{r.event}, nil
}

func (r *testEventRepository) MarkPublished(_ context.Context, eventID uuid.UUID) error {
	r.published = append(r.published, eventID)

	return nil
}

func (r *testEventRepository) ScheduleRetry(_ context.Context, eventID uuid.UUID, delay time.Duration) error {
	r.retried = append(r.retried, eventID)
	r.retryDelay = delay

	return nil
}

func TestPublishBatchRetry(t *testing.T) {
	eventID := uuid.New()
	attempts := 0

	repo := &testEventRepository{
		event: PendingEvent{
			EventID:    eventID,
			Type:       "comment_created",
			OccurredAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.FixedZone("MSK", 3*3600)),
			Payload:    json.RawMessage(`{"test":true}`),
		},
	}

	publish := publishFunc(func(_ context.Context, key, id string, body []byte) error {
		require.Equal(t, "content.comment_created", key)
		require.Equal(t, eventID.String(), id)
		require.JSONEq(t, fmt.Sprintf(`{"event_id":"%s","source":"content","type":"comment_created","occurred_at":"2026-12-15T09:00:00Z","payload":{"test":true}}`, id), string(body))

		attempts++
		if attempts == 1 {
			return context.DeadlineExceeded
		}

		return nil
	})

	worker := NewPublishWorker(repo, "content", publish, DefaultConfig(), nil)

	_, err := worker.publishBatch(t.Context())
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, []uuid.UUID{eventID}, repo.retried)
	require.Equal(t, 10*time.Second, repo.retryDelay)
	require.Empty(t, repo.published)

	count, err := worker.publishBatch(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.Equal(t, []uuid.UUID{eventID}, repo.published)
	require.Equal(t, []uuid.UUID{eventID}, repo.retried)
	require.Equal(t, 2, attempts)
}
