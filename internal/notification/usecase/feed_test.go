package usecase

import (
	"context"
	"testing"
	"time"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	identitycontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type testFeedRepository struct {
	items []*dto.FeedItem
	types []string
	limit int
	calls int
}

type testFeedClients struct{}

func (testFeedClients) GetUsers(context.Context, []uuid.UUID) (map[uuid.UUID]*identitycontract.UserInfo, error) {
	return nil, nil
}

type contextClients struct {
	users map[uuid.UUID]*identitycontract.UserInfo
	posts map[uuid.UUID]*contentcontract.NotificationPost
}

func (c contextClients) GetUsers(context.Context, []uuid.UUID) (map[uuid.UUID]*identitycontract.UserInfo, error) {
	return c.users, nil
}

func (c contextClients) GetNotificationPosts(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]*contentcontract.NotificationPost, error) {
	return c.posts, nil
}

func (testFeedClients) GetPublicationAudience(context.Context, uuid.UUID, string) ([]publication.AudienceRecipient, string, error) {
	panic("unexpected publication audience request")
}

func (contextClients) GetPublicationAudience(context.Context, uuid.UUID, string) ([]publication.AudienceRecipient, string, error) {
	panic("unexpected publication audience request")
}

func TestListNotificationsEnrichesComment(t *testing.T) {
	actorID := uuid.New()
	postID := uuid.New()
	commentID := uuid.New()
	store := &testFeedRepository{items: []*dto.FeedItem{{
		ID: uuid.New(), Type: "comment_created", CreatedAt: time.Now(),
		ActorID: &actorID, PostID: &postID, CommentID: &commentID,
	}}}
	clients := contextClients{
		users: map[uuid.UUID]*identitycontract.UserInfo{actorID: {ID: actorID, Status: "active", Username: "anna"}},
		posts: map[uuid.UUID]*contentcontract.NotificationPost{postID: {ID: postID, Title: "Post"}},
	}
	uc := New(nil, nil, store, clients, clients, nil, nil)
	page, err := uc.ListNotifications(t.Context(), dto.FeedRequest{RecipientID: uuid.New(), Status: "all"})
	require.NoError(t, err)
	require.Equal(t, "anna", page.Items[0].Actor.Username)
	data, ok := page.Items[0].Data.(dto.CommentData)
	require.True(t, ok)
	require.Equal(t, "Post", *data.PostTitle)
	require.Equal(t, commentID, data.CommentID)

	clients.users[actorID].Status = "blocked"
	delete(clients.posts, postID)
	page, err = uc.ListNotifications(t.Context(), dto.FeedRequest{RecipientID: uuid.New(), Status: "all"})
	require.NoError(t, err)
	require.Nil(t, page.Items[0].Actor)
	data = page.Items[0].Data.(dto.CommentData)
	require.Nil(t, data.PostTitle)
}

func TestListNotificationsEnrichesPostPublished(t *testing.T) {
	postID := uuid.New()
	missingPostID := uuid.New()
	tierName := "Silver"
	store := &testFeedRepository{items: []*dto.FeedItem{
		{ID: uuid.New(), Type: "post_published", CreatedAt: time.Now(), PostID: &postID},
		{ID: uuid.New(), Type: "post_published", CreatedAt: time.Now(), PostID: &missingPostID},
	}}
	clients := contextClients{
		posts: map[uuid.UUID]*contentcontract.NotificationPost{
			postID: {ID: postID, Title: "Post", Locked: true, RequiredTierName: &tierName},
		},
	}
	uc := New(nil, nil, store, clients, clients, nil, nil)
	page, err := uc.ListNotifications(t.Context(), dto.FeedRequest{RecipientID: uuid.New(), Status: "all"})
	require.NoError(t, err)

	data, ok := page.Items[0].Data.(dto.PostPublishedData)
	require.True(t, ok)
	require.Equal(t, postID, data.PostID)
	require.NotNil(t, data.PostTitle)
	require.Equal(t, "Post", *data.PostTitle)
	require.True(t, data.Locked)
	require.NotNil(t, data.RequiredTierName)
	require.Equal(t, tierName, *data.RequiredTierName)

	data, ok = page.Items[1].Data.(dto.PostPublishedData)
	require.True(t, ok)
	require.Equal(t, missingPostID, data.PostID)
	require.Nil(t, data.PostTitle)
	require.False(t, data.Locked)
	require.Nil(t, data.RequiredTierName)
}

func TestListNotificationsEnrichesContractTypes(t *testing.T) {
	postID := uuid.New()
	commentID := uuid.New()
	tierName := "Gold"
	amountMinor := int64(15000)
	currency := "RUB"
	store := &testFeedRepository{items: []*dto.FeedItem{
		{ID: uuid.New(), LikesCount: 1, Type: "post_liked", CreatedAt: time.Now(), PostID: &postID},
		{ID: uuid.New(), LikesCount: 1, Type: "comment_liked", CreatedAt: time.Now(), PostID: &postID, CommentID: &commentID},
		{ID: uuid.New(), Type: "subscriber_joined", CreatedAt: time.Now(), TierName: &tierName},
		{
			ID: uuid.New(), Type: "donation_received", CreatedAt: time.Now(),
			AmountMinor: &amountMinor, Currency: &currency, IsAnonymous: true,
		},
	}}
	clients := contextClients{
		posts: map[uuid.UUID]*contentcontract.NotificationPost{postID: {ID: postID, Title: "Post"}},
	}
	uc := New(nil, nil, store, clients, clients, nil, nil)
	page, err := uc.ListNotifications(t.Context(), dto.FeedRequest{RecipientID: uuid.New(), Status: "all"})
	require.NoError(t, err)

	postLiked, ok := page.Items[0].Data.(dto.PostLikedData)
	require.True(t, ok)
	require.Equal(t, 1, postLiked.LikesCount)
	require.Equal(t, "Post", *postLiked.PostTitle)

	commentLiked, ok := page.Items[1].Data.(dto.CommentLikedData)
	require.True(t, ok)
	require.Equal(t, commentID, commentLiked.CommentID)
	require.Equal(t, 1, commentLiked.LikesCount)

	subscriberJoined, ok := page.Items[2].Data.(dto.SubscriberJoinedData)
	require.True(t, ok)
	require.Equal(t, tierName, subscriberJoined.TierName)

	donation, ok := page.Items[3].Data.(dto.DonationReceivedData)
	require.True(t, ok)
	require.Equal(t, amountMinor, donation.AmountMinor)
	require.Equal(t, currency, donation.Currency)
	require.True(t, donation.IsAnonymous)
}

func TestListNotificationsRejectsIncompleteTypeData(t *testing.T) {
	tests := []struct {
		name string
		item *dto.FeedItem
	}{
		{
			name: "post_published without post id",
			item: &dto.FeedItem{ID: uuid.New(), Type: "post_published", CreatedAt: time.Now()},
		},
		{
			name: "comment_liked without comment id",
			item: &dto.FeedItem{ID: uuid.New(), LikesCount: 1, Type: "comment_liked", CreatedAt: time.Now(), PostID: new(uuid.UUID)},
		},
		{
			name: "subscriber_joined without tier name",
			item: &dto.FeedItem{ID: uuid.New(), Type: "subscriber_joined", CreatedAt: time.Now()},
		},
		{
			name: "donation_received without amount",
			item: &dto.FeedItem{ID: uuid.New(), Type: "donation_received", CreatedAt: time.Now(), Currency: new(string)},
		},
		{
			name: "unknown type",
			item: &dto.FeedItem{ID: uuid.New(), Type: "unknown", CreatedAt: time.Now()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &testFeedRepository{items: []*dto.FeedItem{tt.item}}
			uc := New(nil, nil, store, testFeedClients{}, testFeedClients{}, nil, nil)
			_, err := uc.ListNotifications(t.Context(), dto.FeedRequest{RecipientID: uuid.New(), Status: "all"})
			require.Error(t, err)
		})
	}
}

func (testFeedClients) GetNotificationPosts(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]*contentcontract.NotificationPost, error) {
	return nil, nil
}

func (r *testFeedRepository) ListNotifications(_ context.Context, _ dto.FeedRequest, types []string, limit int) ([]*dto.FeedItem, int64, error) {
	r.calls++
	r.types = types
	r.limit = limit
	return r.items, 8, nil
}

func (r *testFeedRepository) CountUnread(context.Context, uuid.UUID, []string) (int64, error) {
	return 8, nil
}

func (r *testFeedRepository) MarkRead(context.Context, uuid.UUID, uuid.UUID, []string) (*models.MarkReadResult, error) {
	return &models.MarkReadResult{}, nil
}

func (r *testFeedRepository) MarkAllRead(context.Context, uuid.UUID, []string) (*models.MarkAllReadResult, error) {
	return &models.MarkAllReadResult{}, nil
}

func TestListNotificationsPaginationAndFilters(t *testing.T) {
	store := &testFeedRepository{}
	postID := uuid.New()
	commentID := uuid.New()
	for i := 0; i < 21; i++ {
		store.items = append(store.items, &dto.FeedItem{ID: uuid.New(), Type: "comment_created", PostID: &postID, CommentID: &commentID, CreatedAt: time.Now()})
	}
	uc := New(nil, nil, store, testFeedClients{}, testFeedClients{}, nil, nil)
	req := dto.FeedRequest{RecipientID: uuid.New(), Status: "unread", Category: "comments"}
	page, err := uc.ListNotifications(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, page.Items, 20)
	require.Equal(t, []string{"comment_created", "comment_replied"}, store.types)
	require.Equal(t, 21, store.limit)
	require.EqualValues(t, 8, page.UnreadCount)
	require.Equal(t, store.items[19].ID, page.Next.ID)
	require.Equal(t, req.RecipientID, page.Next.RecipientID)
	require.Equal(t, req.Status, page.Next.Status)
	require.Equal(t, req.Category, page.Next.Category)
}

func TestListNotificationsRejectsDifferentCursorScope(t *testing.T) {
	store := &testFeedRepository{}
	uc := New(nil, nil, store, nil, nil, nil, nil)
	req := dto.FeedRequest{
		RecipientID: uuid.New(),
		Status:      "all",
		Category:    "comments",
		Cursor: &dto.FeedCursor{
			RecipientID: uuid.New(),
			Status:      "all",
			Category:    "comments",
			CreatedAt:   time.Now(),
			ID:          uuid.New(),
		},
	}
	_, err := uc.ListNotifications(t.Context(), req)
	require.ErrorIs(t, err, ErrInvalidCursor)
	require.Zero(t, store.calls)
}

func TestListNotificationsEmpty(t *testing.T) {
	uc := New(nil, nil, &testFeedRepository{}, nil, nil, nil, nil)
	page, err := uc.ListNotifications(t.Context(), dto.FeedRequest{RecipientID: uuid.New(), Status: "all"})
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	require.Empty(t, page.Items)
	require.Nil(t, page.Next)
}
