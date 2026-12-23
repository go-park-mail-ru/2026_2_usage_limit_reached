package handlers

import (
	"net/url"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestParseFeedRequest(t *testing.T) {
	user := uuid.New()
	encoded, err := NotificationCursor.Encode(&dto.FeedCursor{
		RecipientID: user,
		Status:      "all",
		Category:    "comments",
		CreatedAt:   time.Now(),
		ID:          uuid.New(),
	})
	require.NoError(t, err)

	tests := []struct {
		name    string
		query   url.Values
		user    uuid.UUID
		wantErr error
	}{
		{name: "default status", query: url.Values{"category": {"comments"}, "cursor": {*encoded}}, user: user},
		{name: "different account", query: url.Values{"category": {"comments"}, "cursor": {*encoded}}, user: uuid.New(), wantErr: usecase.ErrInvalidCursor},
		{name: "different filter", query: url.Values{"category": {"likes"}, "cursor": {*encoded}}, user: user, wantErr: usecase.ErrInvalidCursor},
		{name: "repeated status", query: url.Values{"status": {"all", "all"}}, user: user, wantErr: usecase.ErrInvalidFilter},
		{name: "unknown category", query: url.Values{"category": {"other"}}, user: user, wantErr: usecase.ErrInvalidFilter},
		{name: "invalid cursor", query: url.Values{"cursor": {"invalid"}}, user: user, wantErr: usecase.ErrInvalidCursor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseFeedRequest(tt.query, tt.user)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}
