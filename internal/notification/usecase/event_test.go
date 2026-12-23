package usecase

import (
	"context"
	"testing"
	"time"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type testTx struct {
	inserted           bool
	settings           models.Settings
	settingsReads      int
	notificationWrites int
}

func (tx *testTx) SavePublicationPage(context.Context, models.NotificationEvent, string, string, []publication.AudienceRecipient) ([]uuid.UUID, bool, error) {
	panic("unexpected publication")
}

func (tx *testTx) InsertEventIfNew(context.Context, models.NotificationEvent) (bool, error) {
	return tx.inserted, nil
}

func (tx *testTx) GetSettings(context.Context, uuid.UUID) (*models.Settings, error) {
	tx.settingsReads++
	return &tx.settings, nil
}

func (tx *testTx) LockFeed(context.Context, uuid.UUID) error { return nil }

func (tx *testTx) ApplyLike(context.Context, models.NotificationEvent, models.LikeContribution, bool) (bool, error) {
	panic("unexpected grouped like")
}

func (tx *testTx) RemoveLike(context.Context, models.LikeContribution) (bool, error) {
	panic("unexpected unlike")
}

func (tx *testTx) InsertNotification(context.Context, models.NotificationEvent) error {
	tx.notificationWrites++
	return nil
}

type testTransactor struct{ tx *testTx }

func (t testTransactor) WithinTx(ctx context.Context, fn func(EventTx) error) error {
	return fn(t.tx)
}

func TestProcessEventNotificationDecision(t *testing.T) {
	actor := uuid.New()
	owner := uuid.New()
	post := uuid.New()
	comment := uuid.New()
	input := &dto.EventInput{
		ID: uuid.New(), Source: "content", OccurredAt: time.Now(),
	}

	tests := []struct {
		name       string
		inserted   bool
		self       bool
		settings   models.Settings
		wantReads  int
		wantWrites int
	}{
		{name: "new event", inserted: true, settings: models.Settings{CommentsEnabled: true, CommentsOnMyPosts: true}, wantReads: 1, wantWrites: 1},
		{name: "disabled setting", inserted: true, settings: models.Settings{CommentsEnabled: false, CommentsOnMyPosts: true}, wantReads: 1},
		{name: "own comment", inserted: true, self: true},
		{name: "duplicate event", inserted: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := &testTx{inserted: tt.inserted, settings: tt.settings}
			copyInput := *input
			payload := &contentcontract.CommentCreated{
				PostID: post, CommentID: comment, PostAuthorID: owner, CommentAuthorID: actor,
			}
			if tt.self {
				payload.CommentAuthorID = owner
			}
			copyInput.Payload = payload
			err := New(testTransactor{tx}, nil, nil, nil, nil, nil, nil).ProcessEvent(t.Context(), &copyInput)
			require.NoError(t, err)
			require.Equal(t, tt.wantReads, tx.settingsReads)
			require.Equal(t, tt.wantWrites, tx.notificationWrites)
		})
	}
}
