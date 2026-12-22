package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase/mock_notification_usecase"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type publicationTestTransactor struct {
	tx EventTx
}

func (t publicationTestTransactor) WithinTx(ctx context.Context, fn func(EventTx) error) error {
	return fn(t.tx)
}

func TestPublicationResumesAfterPageError(t *testing.T) {
	repo := mock_notification_usecase.NewMockPublicationRepository(t)
	tx := mock_notification_usecase.NewMockEventTx(t)
	content := mock_notification_usecase.NewMockContentClient(t)
	notifier := mock_notification_usecase.NewMockFeedNotifier(t)
	event := models.NotificationEvent{ID: uuid.New(), Type: "post_published", OccurredAt: time.Now()}
	first, second := uuid.New(), uuid.New()
	cursor := first.String()
	page1 := []publication.AudienceRecipient{{RecipientID: first}}
	page2 := []publication.AudienceRecipient{{RecipientID: second}}
	failure := errors.New("page unavailable")

	repo.EXPECT().PublicationProgress(mock.Anything, event.ID).Return("", false, nil).Once()
	content.EXPECT().GetPublicationAudience(mock.Anything, event.ID, "").Return(page1, cursor, nil).Once()
	tx.EXPECT().SavePublicationPage(mock.Anything, event, "", cursor, page1).Return([]uuid.UUID{first}, true, nil).Once()
	notifier.EXPECT().Notify(first).Once()
	repo.EXPECT().PublicationProgress(mock.Anything, event.ID).Return(cursor, false, nil).Twice()
	content.EXPECT().GetPublicationAudience(mock.Anything, event.ID, cursor).Return(nil, "", failure).Once()
	content.EXPECT().GetPublicationAudience(mock.Anything, event.ID, cursor).Return(page2, "", nil).Once()
	tx.EXPECT().SavePublicationPage(mock.Anything, event, cursor, "", page2).Return([]uuid.UUID{second}, true, nil).Once()
	notifier.EXPECT().Notify(second).Once()
	repo.EXPECT().PublicationProgress(mock.Anything, event.ID).Return("", true, nil).Once()

	u := New(publicationTestTransactor{tx}, nil, nil, nil, content, repo, notifier)
	require.ErrorIs(t, u.processPublication(t.Context(), event), failure)
	require.NoError(t, u.processPublication(t.Context(), event))
}

func TestPublicationSkipsStalePage(t *testing.T) {
	repo := mock_notification_usecase.NewMockPublicationRepository(t)
	tx := mock_notification_usecase.NewMockEventTx(t)
	content := mock_notification_usecase.NewMockContentClient(t)
	notifier := mock_notification_usecase.NewMockFeedNotifier(t)
	event := models.NotificationEvent{ID: uuid.New()}
	repo.EXPECT().PublicationProgress(mock.Anything, event.ID).Return("", false, nil).Once()
	content.EXPECT().GetPublicationAudience(mock.Anything, event.ID, "").Return(nil, "", nil).Once()
	tx.EXPECT().SavePublicationPage(mock.Anything, event, "", "", []publication.AudienceRecipient(nil)).Return(nil, false, nil).Once()
	repo.EXPECT().PublicationProgress(mock.Anything, event.ID).Return("", true, nil).Once()

	u := New(publicationTestTransactor{tx}, nil, nil, nil, content, repo, notifier)
	require.NoError(t, u.processPublication(t.Context(), event))
	notifier.AssertNotCalled(t, "Notify", mock.Anything)
}
