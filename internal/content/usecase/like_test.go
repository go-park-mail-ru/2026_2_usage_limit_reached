package usecase_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase/mock_content_usecase"
	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestContentUsecase_ListLikes_InvalidCursorTarget(t *testing.T) {
	t.Parallel()

	repo := mock_content_usecase.NewMockRepository(t)
	uc := newTestContentUsecase(t, repo, stubIdentityClient{})

	target := dto.LikeTarget{PostID: postID}
	cur := &dto.LikeCursor{Target: dto.LikeTarget{PostID: postID, CommentID: uuid.New()}}

	got, err := uc.ListLikes(t.Context(), &postUserID, target, cur)
	require.ErrorIs(t, err, usecase.ErrInvalidCursor)
	require.Nil(t, got)
}

func TestContentUsecase_ListLikes_AccessError(t *testing.T) {
	t.Parallel()

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()
	uc := newTestContentUsecase(t, repo, stubIdentityClient{})

	got, err := uc.ListLikes(t.Context(), &postUserID, dto.LikeTarget{PostID: postID}, nil)
	require.ErrorIs(t, err, usecase.ErrNotFound)
	require.Nil(t, got)
}

func TestContentUsecase_ListLikes_EmptyPageWithCursor(t *testing.T) {
	t.Parallel()

	access := models.CommentPostAccess{AuthorID: postAuthorID}
	target := dto.LikeTarget{PostID: postID, CommentID: uuid.New()}
	cur := &dto.LikeCursor{
		Target:    target,
		CreatedAt: postTime.Add(-time.Hour),
		ID:        uuid.New(),
	}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().ListLikes(mock.Anything, target, access, cur, 21).
		Return(([]dto.LikeRow)(nil), nil).Once()

	uc := newTestContentUsecase(t, repo, stubIdentityClient{})
	got, err := uc.ListLikes(t.Context(), nil, target, cur)

	require.NoError(t, err)
	require.NotNil(t, got)
	require.Empty(t, got.Items)
	require.NotNil(t, got.Items)
	require.Nil(t, got.Next)
}

func TestContentUsecase_ListLikes_RepoError(t *testing.T) {
	t.Parallel()

	access := models.CommentPostAccess{AuthorID: postAuthorID}
	target := dto.LikeTarget{PostID: postID}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().ListLikes(mock.Anything, target, access, (*dto.LikeCursor)(nil), 21).
		Return(nil, models.ErrCommentNotFound).Once()

	uc := newTestContentUsecase(t, repo, stubIdentityClient{})
	got, err := uc.ListLikes(t.Context(), &postUserID, target, nil)

	require.ErrorIs(t, err, usecase.ErrNotFound)
	require.Nil(t, got)
}

func TestContentUsecase_ListLikes_RetriesOnAccessChanged(t *testing.T) {
	t.Parallel()

	target := dto.LikeTarget{PostID: postID}
	first := models.CommentPostAccess{AuthorID: postAuthorID}
	second := models.CommentPostAccess{AuthorID: uuid.New()}

	t.Run("retry succeeds", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&first, nil).Once()
		repo.EXPECT().ListLikes(mock.Anything, target, first, (*dto.LikeCursor)(nil), 21).
			Return(nil, models.ErrCommentAccessChanged).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&second, nil).Once()
		repo.EXPECT().ListLikes(mock.Anything, target, second, (*dto.LikeCursor)(nil), 21).
			Return(([]dto.LikeRow)(nil), nil).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.ListLikes(t.Context(), &postUserID, target, nil)

		require.NoError(t, err)
		require.NotNil(t, got)
		require.Empty(t, got.Items)
	})

	t.Run("recheck access fails", func(t *testing.T) {
		t.Parallel()

		repo := mock_content_usecase.NewMockRepository(t)
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&first, nil).Once()
		repo.EXPECT().ListLikes(mock.Anything, target, first, (*dto.LikeCursor)(nil), 21).
			Return(nil, models.ErrCommentAccessChanged).Once()
		repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(nil, models.ErrPostNotFound).Once()

		uc := newTestContentUsecase(t, repo, stubIdentityClient{})
		got, err := uc.ListLikes(t.Context(), &postUserID, target, nil)

		require.ErrorIs(t, err, usecase.ErrNotFound)
		require.Nil(t, got)
	})
}

func TestContentUsecase_ListLikes_IdentityError(t *testing.T) {
	t.Parallel()

	access := models.CommentPostAccess{AuthorID: postAuthorID}
	target := dto.LikeTarget{PostID: postID}
	userID := uuid.New()
	rows := []dto.LikeRow{{ID: uuid.New(), UserID: userID, CreatedAt: postTime}}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().ListLikes(mock.Anything, target, access, (*dto.LikeCursor)(nil), 21).
		Return(rows, nil).Once()

	identity := mock_content_usecase.NewMockIdentityClient(t)
	identity.EXPECT().GetUsers(mock.Anything, []uuid.UUID{userID}).
		Return(nil, errors.New("identity down")).Once()

	uc := newTestContentUsecase(t, repo, identity)
	got, err := uc.ListLikes(t.Context(), &postUserID, target, nil)

	require.ErrorContains(t, err, "get liker profiles")
	require.Nil(t, got)
}

func TestContentUsecase_ListLikes_PaginationAndProfiles(t *testing.T) {
	t.Parallel()

	access := models.CommentPostAccess{AuthorID: postAuthorID}
	target := dto.LikeTarget{PostID: postID}

	rows := make([]dto.LikeRow, 0, 21)
	for i := 0; i < 21; i++ {
		rows = append(rows, dto.LikeRow{
			ID:        uuid.New(),
			UserID:    uuid.New(),
			CreatedAt: postTime.Add(-time.Duration(i) * time.Minute),
		})
	}

	ids := make([]uuid.UUID, 0, 20)
	profiles := make(map[uuid.UUID]*identitycontracts.UserInfo, 20)
	for i, row := range rows[:20] {
		ids = append(ids, row.UserID)
		if i == 3 {
			// Profile missing from identity response must skip the item.
			continue
		}
		user := &identitycontracts.UserInfo{
			ID:       row.UserID,
			Username: fmt.Sprintf("user_%d", i),
			Nickname: fmt.Sprintf("nick_%d", i),
		}
		if i == 0 {
			user.AvatarURL = "/avatars/0.png"
		}
		profiles[row.UserID] = user
	}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().ListLikes(mock.Anything, target, access, (*dto.LikeCursor)(nil), 21).
		Return(rows, nil).Once()

	identity := mock_content_usecase.NewMockIdentityClient(t)
	identity.EXPECT().GetUsers(mock.Anything, ids).Return(profiles, nil).Once()

	uc := newTestContentUsecase(t, repo, identity)
	got, err := uc.ListLikes(t.Context(), nil, target, nil)

	require.NoError(t, err)
	require.NotNil(t, got)
	require.Len(t, got.Items, 19)
	require.NotNil(t, got.Next)
	require.Equal(t, target, got.Next.Target)
	require.Equal(t, rows[19].CreatedAt, got.Next.CreatedAt)
	require.Equal(t, rows[19].ID, got.Next.ID)

	require.Equal(t, rows[0].UserID, got.Items[0].ID)
	require.Equal(t, "user_0", got.Items[0].Username)
	require.Equal(t, "nick_0", got.Items[0].Nickname)
	require.NotNil(t, got.Items[0].AvatarURL)
	require.Equal(t, "/avatars/0.png", *got.Items[0].AvatarURL)

	require.Equal(t, rows[1].UserID, got.Items[1].ID)
	require.Nil(t, got.Items[1].AvatarURL)
}
