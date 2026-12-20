package usecase_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase/mock_content_usecase"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestContentUsecase_GetNotificationPosts_BatchesAccessCheck(t *testing.T) {
	t.Parallel()

	viewerID := uuid.New()
	authorID := uuid.New()
	tierID := uuid.New()
	otherTierID := uuid.New()

	ownPostID := uuid.New()
	publicPostID := uuid.New()
	allowedPostID := uuid.New()
	lockedPostID := uuid.New()
	lockedWithoutNamePostID := uuid.New()
	draftPostID := uuid.New()
	expiredPostID := uuid.New()
	missingPostID := uuid.New()

	candidates := []*models.NotificationPostCandidate{
		{
			ID:             ownPostID,
			Title:          "Own",
			AuthorID:       viewerID,
			Status:         "published",
			Live:           true,
			RequiredTierID: &tierID,
		},
		{
			ID:       publicPostID,
			Title:    "Public",
			AuthorID: authorID,
			Status:   "published",
			Live:     true,
		},
		{
			ID:             allowedPostID,
			Title:          "Allowed",
			AuthorID:       authorID,
			Status:         "published",
			Live:           true,
			RequiredTierID: &tierID,
		},
		{
			ID:             lockedPostID,
			Title:          "Locked",
			AuthorID:       authorID,
			Status:         "published",
			Live:           true,
			RequiredTierID: &tierID,
		},
		{
			ID:             lockedWithoutNamePostID,
			Title:          "Locked without name",
			AuthorID:       authorID,
			Status:         "published",
			Live:           true,
			RequiredTierID: &otherTierID,
		},
		{
			ID:             draftPostID,
			Title:          "Draft",
			AuthorID:       authorID,
			Status:         "draft",
			Live:           true,
			RequiredTierID: &tierID,
		},
		{
			ID:             expiredPostID,
			Title:          "Expired",
			AuthorID:       authorID,
			Status:         "published",
			Live:           false,
			RequiredTierID: &tierID,
		},
	}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		GetNotificationPostCandidates(mock.Anything, []uuid.UUID{
			ownPostID, publicPostID, allowedPostID, lockedPostID,
			lockedWithoutNamePostID, draftPostID, expiredPostID, missingPostID,
		}).
		Return(candidates, nil).
		Once()

	expectedQueries := []monetizationcontracts.AccessQuery{
		{
			PostID:         allowedPostID,
			AuthorID:       authorID,
			RequiredTierID: tierID,
		},
		{
			PostID:         lockedPostID,
			AuthorID:       authorID,
			RequiredTierID: tierID,
		},
		{
			PostID:         lockedWithoutNamePostID,
			AuthorID:       authorID,
			RequiredTierID: otherTierID,
		},
	}

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		CheckAccess(
			mock.Anything,
			&viewerID,
			mock.MatchedBy(func(queries []monetizationcontracts.AccessQuery) bool {
				return slices.Equal(expectedQueries, queries)
			}),
			true,
		).
		Return(map[uuid.UUID]monetizationcontracts.AccessDecision{
			allowedPostID: {
				Allowed: true,
				Restriction: &monetizationcontracts.AccessRestriction{
					RequiredTier: monetizationcontracts.SubscriptionTierReference{Name: "Ignored"},
				},
			},
			lockedPostID: {
				Allowed: false,
				Restriction: &monetizationcontracts.AccessRestriction{
					RequiredTier: monetizationcontracts.SubscriptionTierReference{
						ID:   tierID,
						Name: "Silver",
					},
				},
			},
			lockedWithoutNamePostID: {Allowed: false},
		}, nil).
		Once()

	identity := mock_content_usecase.NewMockIdentityClient(t)
	uc := newTestContentUsecaseWithDeps(repo, identity, monetization)

	got, err := uc.GetNotificationPosts(context.Background(), viewerID, []uuid.UUID{
		ownPostID, publicPostID, allowedPostID, lockedPostID,
		lockedWithoutNamePostID, draftPostID, expiredPostID, missingPostID, lockedPostID,
	})

	require.NoError(t, err)
	require.Len(t, got, 5)

	require.Equal(t, &dto.NotificationPost{ID: ownPostID, Title: "Own"}, got[0])
	require.Equal(t, &dto.NotificationPost{ID: publicPostID, Title: "Public"}, got[1])
	require.Equal(t, &dto.NotificationPost{ID: allowedPostID, Title: "Allowed"}, got[2])

	require.Equal(t, lockedPostID, got[3].ID)
	require.Equal(t, "Locked", got[3].Title)
	require.True(t, got[3].Locked)
	require.NotNil(t, got[3].RequiredTierName)
	require.Equal(t, "Silver", *got[3].RequiredTierName)

	require.Equal(t, lockedWithoutNamePostID, got[4].ID)
	require.True(t, got[4].Locked)
	require.Nil(t, got[4].RequiredTierName)
}

func TestContentUsecase_GetNotificationPosts_CheckAccessError(t *testing.T) {
	t.Parallel()

	viewerID := uuid.New()
	authorID := uuid.New()
	tierID := uuid.New()
	postID := uuid.New()

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		GetNotificationPostCandidates(mock.Anything, []uuid.UUID{postID}).
		Return([]*models.NotificationPostCandidate{{
			ID:             postID,
			Title:          "Locked",
			AuthorID:       authorID,
			Status:         "published",
			Live:           true,
			RequiredTierID: &tierID,
		}}, nil).
		Once()

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		CheckAccess(mock.Anything, &viewerID, mock.Anything, true).
		Return(nil, errors.New("monetization unavailable")).
		Once()

	uc := newTestContentUsecaseWithDeps(repo, mock_content_usecase.NewMockIdentityClient(t), monetization)

	got, err := uc.GetNotificationPosts(context.Background(), viewerID, []uuid.UUID{postID})

	require.Nil(t, got)
	require.Error(t, err)
}

func TestContentUsecase_GetNotificationPosts_MissingDecision(t *testing.T) {
	t.Parallel()

	viewerID := uuid.New()
	authorID := uuid.New()
	tierID := uuid.New()
	postID := uuid.New()

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		GetNotificationPostCandidates(mock.Anything, []uuid.UUID{postID}).
		Return([]*models.NotificationPostCandidate{{
			ID:             postID,
			Title:          "Locked",
			AuthorID:       authorID,
			Status:         "published",
			Live:           true,
			RequiredTierID: &tierID,
		}}, nil).
		Once()

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		CheckAccess(mock.Anything, &viewerID, mock.Anything, true).
		Return(map[uuid.UUID]monetizationcontracts.AccessDecision{}, nil).
		Once()

	uc := newTestContentUsecaseWithDeps(repo, mock_content_usecase.NewMockIdentityClient(t), monetization)

	got, err := uc.GetNotificationPosts(context.Background(), viewerID, []uuid.UUID{postID})

	require.Nil(t, got)
	require.Error(t, err)
}

func TestContentUsecase_GetNotificationPosts_EmptyIDsSkipsRepository(t *testing.T) {
	t.Parallel()

	uc := newTestContentUsecaseWithDeps(
		mock_content_usecase.NewMockRepository(t),
		mock_content_usecase.NewMockIdentityClient(t),
		mock_content_usecase.NewMockMonetizationClient(t),
	)

	got, err := uc.GetNotificationPosts(context.Background(), uuid.New(), nil)

	require.NoError(t, err)
	require.Empty(t, got)
}
