package usecase_test

import (
	"errors"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase/mock_content_usecase"
	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func ptrInt64(v int64) *int64 { return &v }

func commentRow(userID uuid.UUID, createdAt time.Time, deleted bool) *models.CommentListItem {
	return &models.CommentListItem{
		Comment: models.Comment{
			ID:        uuid.New(),
			PostID:    postID,
			UserID:    userID,
			Text:      "Текст комментария",
			CreatedAt: createdAt,
			UpdatedAt: createdAt,
		},
		LikesCount:         3,
		LikedByMe:          true,
		RepliesCount:       1,
		ThreadRepliesCount: ptrInt64(2),
		Deleted:            deleted,
	}
}

func TestContentUsecase_CreateComment_ValidationAndAccess(t *testing.T) {
	t.Parallel()

	nilUUID := uuid.Nil
	otherUserID := uuid.New()
	tierID := uuid.New()

	tests := []struct {
		name       string
		userID     *uuid.UUID
		postID     uuid.UUID
		req        dto.CreateCommentRequest
		access     *models.CommentPostAccess
		accessErr  error
		tiers      []uuid.UUID
		tiersErr   error
		useTiers   bool
		wantErrIs  error
		wantErrSub string
		expectRepo bool
	}{
		{
			name: "nil user", userID: nil, postID: postID,
			req: dto.CreateCommentRequest{Text: "Текст"}, wantErrIs: usecase.ErrUnauthorized,
		},
		{
			name: "nil uuid user", userID: &nilUUID, postID: postID,
			req: dto.CreateCommentRequest{Text: "Текст"}, wantErrIs: usecase.ErrUnauthorized,
		},
		{
			name: "nil post id", userID: &postUserID, postID: uuid.Nil,
			req: dto.CreateCommentRequest{Text: "Текст"}, wantErrIs: usecase.ErrValidation,
		},
		{
			name: "nil parent id", userID: &postUserID, postID: postID,
			req: dto.CreateCommentRequest{Text: "Текст", ParentID: &nilUUID}, wantErrIs: usecase.ErrValidation,
		},
		{
			name: "invalid text", userID: &postUserID, postID: postID,
			req: dto.CreateCommentRequest{Text: "   "}, wantErrIs: usecase.ErrValidation,
		},
		{
			name: "access repo error", userID: &postUserID, postID: postID,
			req: dto.CreateCommentRequest{Text: "Текст"}, accessErr: models.ErrPostNotFound,
			wantErrIs: usecase.ErrNotFound,
		},
		{
			name: "author bypasses tier", userID: &postAuthorID, postID: postID,
			req:        dto.CreateCommentRequest{Text: "Текст"},
			access:     &models.CommentPostAccess{AuthorID: postAuthorID, RequiredTierID: &tierID},
			expectRepo: true,
		},
		{
			name: "tier granted", userID: &otherUserID, postID: postID,
			req:      dto.CreateCommentRequest{Text: "Текст"},
			access:   &models.CommentPostAccess{AuthorID: postAuthorID, RequiredTierID: &tierID},
			useTiers: true, tiers: []uuid.UUID{tierID}, expectRepo: true,
		},
		{
			name: "tier insufficient", userID: &otherUserID, postID: postID,
			req:      dto.CreateCommentRequest{Text: "Текст"},
			access:   &models.CommentPostAccess{AuthorID: postAuthorID, RequiredTierID: &tierID},
			useTiers: true, tiers: []uuid.UUID{uuid.New()},
			wantErrIs: usecase.ErrForbidden,
		},
		{
			name: "monetization unavailable", userID: &otherUserID, postID: postID,
			req:      dto.CreateCommentRequest{Text: "Текст"},
			access:   &models.CommentPostAccess{AuthorID: postAuthorID, RequiredTierID: &tierID},
			useTiers: true, tiersErr: monetizationcontracts.ErrUnavailable,
			wantErrIs: usecase.ErrCommentAccessUnavailable,
		},
		{
			name: "monetization error", userID: &otherUserID, postID: postID,
			req:      dto.CreateCommentRequest{Text: "Текст"},
			access:   &models.CommentPostAccess{AuthorID: postAuthorID, RequiredTierID: &tierID},
			useTiers: true, tiersErr: errors.New("monetization down"),
			wantErrSub: "list accessible tiers",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			if tt.accessErr != nil || tt.access != nil {
				repo.EXPECT().GetCommentPostAccess(mock.Anything, tt.postID).Return(tt.access, tt.accessErr).Once()
			}

			var monet *mock_content_usecase.MockMonetizationClient
			if tt.useTiers {
				monet = mock_content_usecase.NewMockMonetizationClient(t)
				monet.EXPECT().ListAccessibleTiers(mock.Anything, tt.userID).Return(tt.tiers, tt.tiersErr).Once()
			} else {
				monet = newMonetizationMock(t)
			}

			if tt.expectRepo {
				created := &models.Comment{
					ID: uuid.New(), PostID: postID, UserID: *tt.userID,
					Text: tt.req.Text, CreatedAt: postTime, UpdatedAt: postTime,
				}
				repo.EXPECT().
					CreateComment(mock.Anything, mock.MatchedBy(func(c models.Comment) bool {
						return c.PostID == postID && c.UserID == *tt.userID && c.Text == tt.req.Text
					}), mock.Anything).
					Return(created, nil).Once()
			}

			uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, monet)
			got, err := uc.CreateComment(t.Context(), tt.userID, tt.postID, tt.req)

			if tt.wantErrIs != nil {
				require.ErrorIs(t, err, tt.wantErrIs)
				require.Nil(t, got)
				return
			}
			if tt.wantErrSub != "" {
				require.ErrorContains(t, err, tt.wantErrSub)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, got)
			require.Equal(t, tt.req.Text, got.Text)
		})
	}
}

func TestContentUsecase_CommentPostAccess_AnonymousRestricted(t *testing.T) {
	t.Parallel()

	tierID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID, RequiredTierID: &tierID}
	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()

	uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, newMonetizationMock(t))
	got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{
		PostID: postID, Sort: "new", Limit: 10,
	}, nil)

	require.ErrorIs(t, err, usecase.ErrForbidden)
	require.Nil(t, got)
}

func TestContentUsecase_ListComments(t *testing.T) {
	t.Parallel()

	total := int64(5)
	created := []time.Time{
		postTime.Add(-time.Hour),
		postTime.Add(-2 * time.Hour),
		postTime.Add(-3 * time.Hour),
	}

	t.Run("GetNewComments paginates and prepares items", func(t *testing.T) {
		t.Parallel()

		access := models.CommentPostAccess{AuthorID: postAuthorID}
		rows := []*models.CommentListItem{
			commentRow(postUserID, created[0], false),
			commentRow(postAuthorID, created[1], false),
			commentRow(postUserID, created[2], false),
		}
		rows[1].RepliesCount = 4

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().
			GetNewComments(mock.Anything, dto.CommentListParams{
				ViewerID: &postUserID, PostID: postID, Sort: "new", Limit: 2,
			}, (*dto.TimedCommentsCursor)(nil), access).
			Return(&models.CommentList{Items: rows, TotalCount: &total}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{
			ViewerID: &postUserID, PostID: postID, Sort: "new", Limit: 2,
		}, nil)

		require.NoError(t, err)
		require.NotNil(t, got)
		require.Len(t, got.Items, 2)
		require.NotNil(t, got.Next)
		require.Equal(t, rows[1].ID, got.Next.ID)
		require.Equal(t, postID, got.Next.PostID)
		require.Equal(t, "new", got.Next.Sort)
		require.Equal(t, rows[1].CreatedAt, got.Next.CreatedAt)
		require.NotNil(t, got.TotalCount)
		require.Equal(t, total, *got.TotalCount)
		require.True(t, got.Items[0].CanEdit)
		require.True(t, got.Items[0].CanDelete)
		require.Equal(t, postUserID, got.Items[0].Author.ID)
		require.False(t, got.Items[1].CanEdit)
		require.False(t, got.Items[1].CanDelete)
		require.Equal(t, int64(4), got.Items[1].RepliesCount)
		require.True(t, got.Items[1].HasReplies)
		require.NotNil(t, got.Items[0].ThreadRepliesCount)
	})

	t.Run("GetOldComments with cursor", func(t *testing.T) {
		t.Parallel()

		access := models.CommentPostAccess{AuthorID: postAuthorID}
		cursor := &dto.TimedCommentsCursor{CreatedAt: postTime, ID: uuid.New()}
		rows := []*models.CommentListItem{commentRow(postAuthorID, created[0], false)}

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().
			GetOldComments(mock.Anything, mock.Anything, cursor, access).
			Return(&models.CommentList{Items: rows, TotalCount: &total}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetOldComments(t.Context(), dto.CommentListParams{
			PostID: postID, Sort: "old", Limit: 10,
		}, cursor)

		require.NoError(t, err)
		require.Len(t, got.Items, 1)
		require.Nil(t, got.Next)
		require.False(t, got.Items[0].CanEdit)
	})

	t.Run("deleted items have no author and no edit rights", func(t *testing.T) {
		t.Parallel()

		access := models.CommentPostAccess{AuthorID: postAuthorID}
		deletedRow := commentRow(postUserID, created[0], true)
		aliveRow := commentRow(postUserID, created[1], false)
		rows := []*models.CommentListItem{deletedRow, aliveRow}

		identity := mock_content_usecase.NewMockIdentityClient(t)
		identity.EXPECT().
			GetUsers(mock.Anything, []uuid.UUID{postUserID}).
			Return(map[uuid.UUID]*identitycontracts.UserInfo{
				postUserID: {ID: postUserID, Username: "u", Nickname: "n"},
			}, nil).
			Once()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().
			GetNewComments(mock.Anything, mock.Anything, (*dto.TimedCommentsCursor)(nil), access).
			Return(&models.CommentList{Items: rows, TotalCount: &total}, nil).Once()

		uc := newTestContentUsecase(t, repo, identity)
		got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{
			ViewerID: &postUserID, PostID: postID, Sort: "new", Limit: 10,
		}, nil)

		require.NoError(t, err)
		require.Len(t, got.Items, 2)
		require.Nil(t, got.Items[0].Author)
		require.False(t, got.Items[0].CanEdit)
		require.False(t, got.Items[0].CanDelete)
		require.True(t, got.Items[0].Deleted)
		require.NotNil(t, got.Items[1].Author)
		require.True(t, got.Items[1].CanEdit)
	})

	t.Run("invalid limit", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 0}, nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
		got, err = uc.GetOldComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: -1}, nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
		_, err = uc.GetPopularComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 0}, nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
		_, err = uc.GetNewCommentReplies(t.Context(), dto.CommentListParams{PostID: postID, Limit: 0}, nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("access error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10}, nil)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("fetch error mapped", func(t *testing.T) {
		t.Parallel()

		access := models.CommentPostAccess{AuthorID: postAuthorID}
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetNewComments(mock.Anything, mock.Anything, (*dto.TimedCommentsCursor)(nil), access).
			Return(nil, models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10}, nil)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("authors error", func(t *testing.T) {
		t.Parallel()

		access := models.CommentPostAccess{AuthorID: postAuthorID}
		rows := []*models.CommentListItem{commentRow(postUserID, created[0], false)}

		identity := mock_content_usecase.NewMockIdentityClient(t)
		identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{postUserID}).Return(nil, errors.New("identity down")).Once()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetNewComments(mock.Anything, mock.Anything, (*dto.TimedCommentsCursor)(nil), access).
			Return(&models.CommentList{Items: rows}, nil).Once()

		uc := newTestContentUsecaseWithDeps(repo, identity, newMonetizationMock(t))
		got, err := uc.GetNewComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10}, nil)
		require.ErrorContains(t, err, "get post authors user info")
		require.Nil(t, got)
	})
}

func TestContentUsecase_GetPopularComments(t *testing.T) {
	t.Parallel()

	access := models.CommentPostAccess{AuthorID: postAuthorID}
	likes := ptrInt64(7)
	cursor := &dto.PopularCommentsCursor{
		PostID: postID, Sort: "popular", CreatedAt: postTime, ID: uuid.New(), LikesCount: likes,
	}
	total := int64(1)
	row := commentRow(postUserID, postTime, false)
	row.LikesCount = 7

	t.Run("success with cursor", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetPopularComments(mock.Anything, mock.Anything, cursor, access).
			Return(&models.CommentList{Items: []*models.CommentListItem{row}, TotalCount: &total}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetPopularComments(t.Context(), dto.CommentListParams{
			ViewerID: &postUserID, PostID: postID, Sort: "popular", Limit: 10,
		}, cursor)

		require.NoError(t, err)
		require.Len(t, got.Items, 1)
		require.NotNil(t, got.TotalCount)
		require.Equal(t, total, *got.TotalCount)
		require.True(t, got.Items[0].CanEdit)
	})

	t.Run("nil likes in cursor", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetPopularComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10},
			&dto.PopularCommentsCursor{PostID: postID})
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("negative likes in cursor", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		negative := ptrInt64(-1)
		got, err := uc.GetPopularComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10},
			&dto.PopularCommentsCursor{PostID: postID, LikesCount: negative})
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("access error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetPopularComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10}, nil)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("fetch error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetPopularComments(mock.Anything, mock.Anything, (*dto.PopularCommentsCursor)(nil), access).
			Return(nil, models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetPopularComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10}, nil)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("authors error", func(t *testing.T) {
		t.Parallel()

		identity := mock_content_usecase.NewMockIdentityClient(t)
		identity.EXPECT().GetUsers(mock.Anything, mock.Anything).Return(nil, errors.New("identity down")).Once()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetPopularComments(mock.Anything, mock.Anything, (*dto.PopularCommentsCursor)(nil), access).
			Return(&models.CommentList{Items: []*models.CommentListItem{row}}, nil).Once()

		uc := newTestContentUsecaseWithDeps(repo, identity, newMonetizationMock(t))
		got, err := uc.GetPopularComments(t.Context(), dto.CommentListParams{PostID: postID, Limit: 10}, nil)
		require.ErrorContains(t, err, "get post authors user info")
		require.Nil(t, got)
	})
}

func TestContentUsecase_CommentReplies(t *testing.T) {
	t.Parallel()

	rootID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}
	params := dto.CommentListParams{
		ViewerID: &postUserID, PostID: postID, ParentID: &rootID, Sort: "old", Limit: 2,
	}
	branchRows := func() []*models.CommentListItem {
		rows := []*models.CommentListItem{
			commentRow(postUserID, postTime.Add(-time.Hour), false),
			commentRow(postAuthorID, postTime.Add(-2*time.Hour), false),
			commentRow(postAuthorID, postTime.Add(-3*time.Hour), false),
		}
		for i, r := range rows {
			r.BranchPath = "path-" + string(rune('a'+i))
		}
		return rows
	}

	t.Run("old replies success and pagination", func(t *testing.T) {
		t.Parallel()

		rows := branchRows()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetOldCommentReplies(mock.Anything, params, (*dto.CommentBranchCursor)(nil), access).
			Return(&models.CommentList{Items: rows}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetOldCommentReplies(t.Context(), params, nil)

		require.NoError(t, err)
		require.Len(t, got.Items, 2)
		require.NotNil(t, got.Next)
		require.Equal(t, postID, got.Next.PostID)
		require.Equal(t, rootID, got.Next.RootID)
		require.Equal(t, "old", got.Next.Sort)
		require.Equal(t, rows[1].BranchPath, got.Next.Path)
		require.True(t, got.Items[0].CanEdit)
	})

	t.Run("new replies with cursor", func(t *testing.T) {
		t.Parallel()

		cursor := &dto.CommentBranchCursor{PostID: postID, RootID: rootID, Sort: "new", Path: "path-a"}
		rows := branchRows()[:1]
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetNewCommentReplies(mock.Anything, mock.Anything, cursor, access).
			Return(&models.CommentList{Items: rows}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewCommentReplies(t.Context(), params, cursor)
		require.NoError(t, err)
		require.Len(t, got.Items, 1)
		require.Nil(t, got.Next)
	})

	t.Run("popular replies success", func(t *testing.T) {
		t.Parallel()

		rows := branchRows()[:1]
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetPopularCommentReplies(mock.Anything, params, (*dto.CommentBranchCursor)(nil), access).
			Return(&models.CommentList{Items: rows}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetPopularCommentReplies(t.Context(), params, nil)
		require.NoError(t, err)
		require.Len(t, got.Items, 1)
	})

	t.Run("missing parent id", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewCommentReplies(t.Context(), dto.CommentListParams{
			PostID: postID, Limit: 10,
		}, nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)

		nilUUID := uuid.Nil
		got, err = uc.GetOldCommentReplies(t.Context(), dto.CommentListParams{
			PostID: postID, ParentID: &nilUUID, Limit: 10,
		}, nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("access error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetNewCommentReplies(t.Context(), params, nil)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("fetch error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetPopularCommentReplies(mock.Anything, params, (*dto.CommentBranchCursor)(nil), access).
			Return(nil, models.ErrCommentParentMissing).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetPopularCommentReplies(t.Context(), params, nil)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("authors error", func(t *testing.T) {
		t.Parallel()

		identity := mock_content_usecase.NewMockIdentityClient(t)
		identity.EXPECT().GetUsers(mock.Anything, mock.Anything).Return(nil, errors.New("identity down")).Once()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetNewCommentReplies(mock.Anything, params, (*dto.CommentBranchCursor)(nil), access).
			Return(&models.CommentList{Items: branchRows()[:1]}, nil).Once()

		uc := newTestContentUsecaseWithDeps(repo, identity, newMonetizationMock(t))
		got, err := uc.GetNewCommentReplies(t.Context(), params, nil)
		require.ErrorContains(t, err, "get post authors user info")
		require.Nil(t, got)
	})
}

func TestContentUsecase_UpdateComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.UpdateComment(t.Context(), nil, commentID, dto.UpdateCommentRequest{Text: "Текст", LastUpdatedAt: postTime})
		require.ErrorIs(t, err, usecase.ErrUnauthorized)
		require.Nil(t, got)
	})

	t.Run("invalid id or timestamp", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.UpdateComment(t.Context(), &postUserID, uuid.Nil, dto.UpdateCommentRequest{Text: "Текст", LastUpdatedAt: postTime})
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)

		got, err = uc.UpdateComment(t.Context(), &postUserID, commentID, dto.UpdateCommentRequest{Text: "Текст"})
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("invalid text", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.UpdateComment(t.Context(), &postUserID, commentID, dto.UpdateCommentRequest{Text: "  ", LastUpdatedAt: postTime})
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("editable lookup error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetEditableCommentPostID(mock.Anything, commentID, postUserID).
			Return(uuid.Nil, models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.UpdateComment(t.Context(), &postUserID, commentID, dto.UpdateCommentRequest{Text: "Текст", LastUpdatedAt: postTime})
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("access error", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetEditableCommentPostID(mock.Anything, commentID, postUserID).Return(postID, nil).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.UpdateComment(t.Context(), &postUserID, commentID, dto.UpdateCommentRequest{Text: "Текст", LastUpdatedAt: postTime})
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		updatedAt := postTime.Add(time.Minute)
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetEditableCommentPostID(mock.Anything, commentID, postUserID).Return(postID, nil).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().
			UpdateComment(mock.Anything, models.Comment{
				ID: commentID, PostID: postID, UserID: postUserID, Text: "Новый текст",
			}, postTime, access).
			Return(&models.Comment{
				ID: commentID, PostID: postID, UserID: postUserID, Text: "Новый текст",
				CreatedAt: postTime, UpdatedAt: updatedAt,
			}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.UpdateComment(t.Context(), &postUserID, commentID, dto.UpdateCommentRequest{
			Text: "Новый текст", LastUpdatedAt: postTime,
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, "Новый текст", got.Text)
		require.Equal(t, updatedAt, got.UpdatedAt)
	})
}

func TestContentUsecase_DeleteComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		require.ErrorIs(t, uc.DeleteComment(t.Context(), nil, commentID), usecase.ErrUnauthorized)
		nilUUID := uuid.Nil
		require.ErrorIs(t, uc.DeleteComment(t.Context(), &nilUUID, commentID), usecase.ErrUnauthorized)
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		require.ErrorIs(t, uc.DeleteComment(t.Context(), &postUserID, uuid.Nil), usecase.ErrValidation)
	})

	t.Run("repo error mapped", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().DeleteComment(mock.Anything, commentID, postUserID).Return(models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		require.ErrorIs(t, uc.DeleteComment(t.Context(), &postUserID, commentID), usecase.ErrNotFound)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().DeleteComment(mock.Anything, commentID, postUserID).Return(nil).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		require.NoError(t, uc.DeleteComment(t.Context(), &postUserID, commentID))
	})
}

func TestContentUsecase_LikeComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.LikeComment(t.Context(), nil, commentID)
		require.ErrorIs(t, err, usecase.ErrUnauthorized)
		require.Zero(t, got)
		nilUUID := uuid.Nil
		got, err = uc.LikeComment(t.Context(), &nilUUID, commentID)
		require.ErrorIs(t, err, usecase.ErrUnauthorized)
		require.Zero(t, got)
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.LikeComment(t.Context(), &postUserID, uuid.Nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Zero(t, got)
	})

	t.Run("post id lookup error", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostID(mock.Anything, commentID).Return(uuid.Nil, models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.LikeComment(t.Context(), &postUserID, commentID)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Zero(t, got)
	})

	t.Run("access error", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostID(mock.Anything, commentID).Return(postID, nil).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.LikeComment(t.Context(), &postUserID, commentID)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Zero(t, got)
	})

	t.Run("like repo error", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostID(mock.Anything, commentID).Return(postID, nil).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().LikeComment(mock.Anything, commentID, postID, postUserID, access).
			Return(int64(0), models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.LikeComment(t.Context(), &postUserID, commentID)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Zero(t, got)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostID(mock.Anything, commentID).Return(postID, nil).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().LikeComment(mock.Anything, commentID, postID, postUserID, access).Return(int64(4), nil).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.LikeComment(t.Context(), &postUserID, commentID)
		require.NoError(t, err)
		require.Equal(t, int64(4), got)
	})
}

func TestContentUsecase_DeleteCommentLike(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.DeleteCommentLike(t.Context(), nil, commentID)
		require.ErrorIs(t, err, usecase.ErrUnauthorized)
		require.Zero(t, got)
		nilUUID := uuid.Nil
		got, err = uc.DeleteCommentLike(t.Context(), &nilUUID, commentID)
		require.ErrorIs(t, err, usecase.ErrUnauthorized)
		require.Zero(t, got)
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.DeleteCommentLike(t.Context(), &postUserID, uuid.Nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Zero(t, got)
	})

	t.Run("repo error", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().DeleteCommentLike(mock.Anything, commentID, postUserID).
			Return(int64(0), models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.DeleteCommentLike(t.Context(), &postUserID, commentID)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Zero(t, got)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().DeleteCommentLike(mock.Anything, commentID, postUserID).Return(int64(1), nil).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.DeleteCommentLike(t.Context(), &postUserID, commentID)
		require.NoError(t, err)
		require.Equal(t, int64(1), got)
	})
}

func TestContentUsecase_GetCommentContext(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}

	t.Run("invalid target", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetCommentContext(t.Context(), &postUserID, uuid.Nil, commentID)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
		got, err = uc.GetCommentContext(t.Context(), &postUserID, postID, uuid.Nil)
		require.ErrorIs(t, err, usecase.ErrValidation)
		require.Nil(t, got)
	})

	t.Run("access error", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetCommentContext(t.Context(), &postUserID, postID, commentID)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("repo error", func(t *testing.T) {
		t.Parallel()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetCommentContext(mock.Anything, mock.Anything, access).
			Return(nil, models.ErrCommentNotFound).Once()
		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetCommentContext(t.Context(), &postUserID, postID, commentID)
		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})

	t.Run("authors error", func(t *testing.T) {
		t.Parallel()
		identity := mock_content_usecase.NewMockIdentityClient(t)
		identity.EXPECT().GetUsers(mock.Anything, mock.Anything).Return(nil, errors.New("identity down")).Once()
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetCommentContext(mock.Anything, mock.Anything, access).
			Return(&models.CommentContext{Items: []*models.CommentListItem{commentRow(postUserID, postTime, false)}}, nil).Once()

		uc := newTestContentUsecaseWithDeps(repo, identity, newMonetizationMock(t))
		got, err := uc.GetCommentContext(t.Context(), &postUserID, postID, commentID)
		require.ErrorContains(t, err, "get post authors user info")
		require.Nil(t, got)
	})

	t.Run("root comment depth zero", func(t *testing.T) {
		t.Parallel()
		root := commentRow(postUserID, postTime, false)
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetCommentContext(mock.Anything, mock.Anything, access).
			Return(&models.CommentContext{Items: []*models.CommentListItem{root}, Depth: 0}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetCommentContext(t.Context(), &postUserID, postID, commentID)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, root.ID, got.Root.ID)
		require.Equal(t, root.ID, got.Comment.ID)
		require.Equal(t, 0, got.Depth)
		require.Nil(t, got.ReplyTo)
		require.Empty(t, got.Ancestors)
		require.False(t, got.AncestorsTruncated)
	})

	t.Run("nested comment with ancestors", func(t *testing.T) {
		t.Parallel()
		root := commentRow(postAuthorID, postTime.Add(-2*time.Hour), false)
		parent := commentRow(postUserID, postTime.Add(-time.Hour), false)
		target := commentRow(postUserID, postTime, false)
		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
		repo.EXPECT().GetCommentContext(mock.Anything, mock.Anything, access).
			Return(&models.CommentContext{
				Items: []*models.CommentListItem{root, parent, target},
				Depth: 2,
			}, nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.GetCommentContext(t.Context(), &postUserID, postID, commentID)
		require.NoError(t, err)
		require.NotNil(t, got)
		require.Equal(t, root.ID, got.Root.ID)
		require.Equal(t, target.ID, got.Comment.ID)
		require.Equal(t, 2, got.Depth)
		require.NotNil(t, got.ReplyTo)
		require.Equal(t, parent.ID, got.ReplyTo.ID)
		require.Len(t, got.Ancestors, 1)
		require.Equal(t, parent.ID, got.Ancestors[0].ID)
		require.False(t, got.AncestorsTruncated)
		require.True(t, got.Comment.CanEdit)
	})
}
