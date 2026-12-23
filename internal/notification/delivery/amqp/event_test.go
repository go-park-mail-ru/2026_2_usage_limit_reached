package amqp

import (
	"testing"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDecodeEvent(t *testing.T) {
	const comment = `{"event_id":"00000000-0000-4000-8000-000000000001","source":"content","type":"comment_created","occurred_at":"2026-12-15T09:00:00Z","payload":{"post_id":"00000000-0000-4000-8000-000000000002","comment_id":"00000000-0000-4000-8000-000000000003","post_author_id":"00000000-0000-4000-8000-000000000004","comment_author_id":"00000000-0000-4000-8000-000000000005"}}`

	event, err := decodeEvent([]byte(comment))
	require.NoError(t, err)
	payload, ok := event.Payload.(*contentcontract.CommentCreated)
	require.True(t, ok)
	require.Equal(t, "comment_created", payload.EventType())
	require.Equal(t, uuid.MustParse("00000000-0000-4000-8000-000000000003"), payload.CommentID)
	require.Equal(t, uuid.MustParse("00000000-0000-4000-8000-000000000004"), payload.PostAuthorID)
	require.Equal(t, uuid.MustParse("00000000-0000-4000-8000-000000000005"), payload.CommentAuthorID)

	_, err = decodeEvent([]byte(`{"type":"unsupported","payload":{}}`))
	require.Error(t, err)
}
