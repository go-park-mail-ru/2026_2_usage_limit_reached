package usecase_test

import (
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	postusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase/mock_content_usecase"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestContentUsecase_CreateComment_MapsParentDeleted(t *testing.T) {
	t.Parallel()

	parentID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}
	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().
		CreateComment(mock.Anything, models.Comment{
			PostID:   postID,
			UserID:   postUserID,
			ParentID: &parentID,
			Text:     "Ответ",
		}, access).
		Return(nil, models.ErrCommentParentDeleted).
		Once()

	uc := newTestContentUsecase(t, repo)
	got, err := uc.CreateComment(t.Context(), &postUserID, postID, dto.CreateCommentRequest{
		Text:     "Ответ",
		ParentID: &parentID,
	})

	require.Nil(t, got)
	require.ErrorIs(t, err, postusecase.ErrCommentParentDeleted)
}

func TestContentUsecase_UpdateComment_MapsVersionConflict(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}
	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetEditableCommentPostID(mock.Anything, commentID, postUserID).Return(postID, nil).Once()
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().
		UpdateComment(mock.Anything, models.Comment{
			ID:     commentID,
			PostID: postID,
			UserID: postUserID,
			Text:   "Исправленный",
		}, postTime, access).
		Return(nil, models.ErrCommentConflict).
		Once()

	uc := newTestContentUsecase(t, repo)
	got, err := uc.UpdateComment(t.Context(), &postUserID, commentID, dto.UpdateCommentRequest{
		Text:          "Исправленный",
		LastUpdatedAt: postTime,
	})

	require.Nil(t, got)
	require.ErrorIs(t, err, postusecase.ErrCommentVersionConflict)
}

func TestContentUsecase_GetCommentContext_MapsAccessChanged(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	access := models.CommentPostAccess{AuthorID: postAuthorID}
	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().GetCommentPostAccess(mock.Anything, postID).Return(&access, nil).Once()
	repo.EXPECT().
		GetCommentContext(mock.Anything, dto.CommentContextParams{
			PostID:         postID,
			CommentID:      commentID,
			ViewerID:       &postUserID,
			AncestorsLimit: 50,
		}, access).
		Return(nil, models.ErrCommentAccessChanged).
		Once()

	uc := newTestContentUsecase(t, repo)
	got, err := uc.GetCommentContext(t.Context(), &postUserID, postID, commentID)

	require.Nil(t, got)
	require.ErrorIs(t, err, postusecase.ErrCommentAccessChanged)
}
