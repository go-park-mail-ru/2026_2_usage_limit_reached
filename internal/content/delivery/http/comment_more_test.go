package handlers_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	handlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPostHandler_NewComment(t *testing.T) {
	t.Parallel()

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/comments", `{"text":"x"}`, nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPost, "/posts/bad/comments", `{"text":"x"}`, &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/comments", `{`, &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().
			CreateComment(mock.Anything, &postUserID, postID, dto.CreateCommentRequest{Text: "Текст"}).
			Return(nil, wrapped(contentusecase.ErrForbidden)).Once()
		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/comments", `{"text":"Текст"}`, &postUserID))
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		commentID := uuid.New()
		uc.EXPECT().
			CreateComment(mock.Anything, &postUserID, postID, dto.CreateCommentRequest{Text: "Текст"}).
			Return(&dto.CommentResponse{
				ID: commentID, PostID: postID, UserID: postUserID, Text: "Текст",
				CreatedAt: postTime, UpdatedAt: postTime,
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/comments", `{"text":"Текст"}`, &postUserID))
		require.Equal(t, http.StatusCreated, rec.Code)
		got := testutils.DecodeJSON[dto.CommentResponse](t, rec)
		require.Equal(t, commentID, got.ID)
		require.Equal(t, "Текст", got.Text)
	})
}

func TestPostHandler_EditComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPut, "/comments/"+commentID.String(), `{"text":"x"}`, nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPut, "/comments/bad", `{"text":"x"}`, &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid body", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPut, "/comments/"+commentID.String(), `{`, &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().
			UpdateComment(mock.Anything, &postUserID, commentID, dto.UpdateCommentRequest{
				Text: "Новый", LastUpdatedAt: postTime,
			}).
			Return(nil, wrapped(contentusecase.ErrNotFound)).Once()
		rec := serve(router, newRequest(http.MethodPut, "/comments/"+commentID.String(),
			`{"text":"Новый","last_updated_at":"2026-09-01T12:00:00Z"}`, &postUserID))
		require.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().
			UpdateComment(mock.Anything, &postUserID, commentID, dto.UpdateCommentRequest{
				Text: "Новый", LastUpdatedAt: postTime,
			}).
			Return(&dto.CommentResponse{
				ID: commentID, PostID: postID, UserID: postUserID, Text: "Новый",
				CreatedAt: postTime, UpdatedAt: postTime,
			}, nil).Once()
		rec := serve(router, newRequest(http.MethodPut, "/comments/"+commentID.String(),
			`{"text":"Новый","last_updated_at":"2026-09-01T12:00:00Z"}`, &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentResponse](t, rec)
		require.Equal(t, "Новый", got.Text)
	})
}

func TestPostHandler_Comments_AllSorts(t *testing.T) {
	t.Parallel()

	total := int64(4)
	item := dto.CommentItem{ID: uuid.New(), PostID: postID, Text: "Комментарий"}
	nextCursor := &dto.TimedCommentsCursor{
		PostID: postID, Sort: "new", CreatedAt: postTime, ID: item.ID,
	}

	t.Run("invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet, "/posts/bad/comments", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid sort", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/comments?sort=bad", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("default new page without total count", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().
			GetNewComments(mock.Anything, dto.CommentListParams{
				PostID: postID, Sort: "new", Limit: defaultLimit,
			}, (*dto.TimedCommentsCursor)(nil)).
			Return(&dto.CommentPage[dto.TimedCommentsCursor]{
				Page: feed.Page[dto.CommentItem, dto.TimedCommentsCursor]{Items: []dto.CommentItem{item}, Next: nextCursor},
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/comments", "", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentsPageResponse](t, rec)
		require.Len(t, got.Items, 1)
		require.NotNil(t, got.NextCursor)
		require.Equal(t, *encodeTimed(t, nextCursor), *got.NextCursor)
		require.NotContains(t, rec.Body.String(), "total_count")
	})

	t.Run("old sort with total count", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		oldCursor := &dto.TimedCommentsCursor{PostID: postID, Sort: "old", CreatedAt: postTime, ID: uuid.New()}
		uc.EXPECT().
			GetOldComments(mock.Anything, dto.CommentListParams{
				PostID: postID, Sort: "old", Limit: defaultLimit,
			}, (*dto.TimedCommentsCursor)(nil)).
			Return(&dto.CommentPage[dto.TimedCommentsCursor]{
				Page:       feed.Page[dto.CommentItem, dto.TimedCommentsCursor]{Items: []dto.CommentItem{item}, Next: oldCursor},
				TotalCount: &total,
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/comments?sort=old", "", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.RootCommentsPageResponse](t, rec)
		require.Equal(t, total, got.TotalCount)
		require.NotNil(t, got.NextCursor)
		require.Equal(t, *encodeTimed(t, oldCursor), *got.NextCursor)
	})

	t.Run("popular sort with total count and cursor", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		likes := int64(7)
		next := &dto.PopularCommentsCursor{
			PostID: postID, Sort: "popular", CreatedAt: postTime, ID: uuid.New(), LikesCount: &likes,
		}
		uc.EXPECT().
			GetPopularComments(mock.Anything, dto.CommentListParams{
				PostID: postID, Sort: "popular", Limit: defaultLimit,
			}, (*dto.PopularCommentsCursor)(nil)).
			Return(&dto.CommentPage[dto.PopularCommentsCursor]{
				Page:       feed.Page[dto.CommentItem, dto.PopularCommentsCursor]{Items: []dto.CommentItem{item}},
				TotalCount: &total,
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/comments?sort=popular", "", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.RootCommentsPageResponse](t, rec)
		require.Equal(t, total, got.TotalCount)
		require.Nil(t, got.NextCursor)

		encoded, err := handlers.PopularCommentsCursor.Encode(next)
		require.NoError(t, err)
		router2, uc2 := newRouter(t)
		uc2.EXPECT().
			GetPopularComments(mock.Anything, dto.CommentListParams{
				PostID: postID, Sort: "popular", Limit: defaultLimit,
			}, mock.MatchedBy(func(c *dto.PopularCommentsCursor) bool {
				return c != nil && c.PostID == next.PostID && c.Sort == next.Sort &&
					c.ID == next.ID && c.CreatedAt.Equal(next.CreatedAt) &&
					c.LikesCount != nil && *c.LikesCount == likes
			})).
			Return(&dto.CommentPage[dto.PopularCommentsCursor]{
				Page: feed.Page[dto.CommentItem, dto.PopularCommentsCursor]{Items: []dto.CommentItem{}},
			}, nil).Once()

		rec2 := serve(router2, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments?sort=popular&cursor="+*encoded, "", nil))
		require.Equal(t, http.StatusOK, rec2.Code)
	})

	t.Run("invalid cursor", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments?sort=new&cursor=not-valid", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("foreign timed cursor", func(t *testing.T) {
		t.Parallel()
		foreign := &dto.TimedCommentsCursor{
			PostID: uuid.New(), Sort: "new", CreatedAt: postTime, ID: uuid.New(),
		}
		encoded, err := handlers.TimedCommentsCursor.Encode(foreign)
		require.NoError(t, err)
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments?sort=new&cursor="+*encoded, "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("next timed page matches cursor", func(t *testing.T) {
		t.Parallel()
		encoded, err := handlers.TimedCommentsCursor.Encode(nextCursor)
		require.NoError(t, err)
		router, uc := newRouter(t)
		uc.EXPECT().
			GetNewComments(mock.Anything, dto.CommentListParams{
				ViewerID: &postUserID, PostID: postID, Sort: "new", Limit: 10,
			}, mock.MatchedBy(func(c *dto.TimedCommentsCursor) bool {
				return c != nil && *c == *nextCursor
			})).
			Return(&dto.CommentPage[dto.TimedCommentsCursor]{
				Page:       feed.Page[dto.CommentItem, dto.TimedCommentsCursor]{Items: []dto.CommentItem{item}},
				TotalCount: &total,
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments?sort=new&limit=10&cursor="+*encoded, "", &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.RootCommentsPageResponse](t, rec)
		require.Equal(t, total, got.TotalCount)
		require.Nil(t, got.NextCursor)
	})
}

func encodeTimed(t *testing.T, cur *dto.TimedCommentsCursor) *string {
	t.Helper()
	encoded, err := handlers.TimedCommentsCursor.Encode(cur)
	require.NoError(t, err)
	return encoded
}

func TestPostHandler_CommentReplies_AllSorts(t *testing.T) {
	t.Parallel()

	rootID := uuid.New()

	t.Run("invalid comment id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/bad/replies", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/bad/comments/"+rootID.String()+"/replies", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid sort", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=bad", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid cursor", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=new&cursor=bad", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	item := dto.CommentItem{ID: uuid.New(), PostID: postID}
	paramsFor := func(sort string) dto.CommentListParams {
		return dto.CommentListParams{PostID: postID, ParentID: &rootID, Sort: sort, Limit: defaultLimit}
	}

	t.Run("old replies with next cursor", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		next := &dto.CommentBranchCursor{PostID: postID, RootID: rootID, Sort: "old", Path: "token,"}
		uc.EXPECT().
			GetOldCommentReplies(mock.Anything, paramsFor("old"), (*dto.CommentBranchCursor)(nil)).
			Return(&dto.CommentPage[dto.CommentBranchCursor]{
				Page: feed.Page[dto.CommentItem, dto.CommentBranchCursor]{
					Items: []dto.CommentItem{item}, Next: next,
				},
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=old", "", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentsPageResponse](t, rec)
		require.Len(t, got.Items, 1)
		require.NotNil(t, got.NextCursor)
		encoded, err := handlers.CommentBranchCursor.Encode(next)
		require.NoError(t, err)
		require.Equal(t, *encoded, *got.NextCursor)
	})

	t.Run("popular replies", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().
			GetPopularCommentReplies(mock.Anything, paramsFor("popular"), (*dto.CommentBranchCursor)(nil)).
			Return(&dto.CommentPage[dto.CommentBranchCursor]{
				Page: feed.Page[dto.CommentItem, dto.CommentBranchCursor]{Items: []dto.CommentItem{item}},
			}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=popular", "", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentsPageResponse](t, rec)
		require.Len(t, got.Items, 1)
		require.Nil(t, got.NextCursor)
	})

	t.Run("new replies error from usecase", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().
			GetNewCommentReplies(mock.Anything, paramsFor("new"), (*dto.CommentBranchCursor)(nil)).
			Return(nil, wrapped(contentusecase.ErrForbidden)).Once()

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=new", "", nil))
		require.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestPostHandler_DeleteComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	nilUUID := uuid.Nil

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		for _, userID := range []*uuid.UUID{nil, &nilUUID} {
			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodDelete, "/comments/"+commentID.String(), "", userID))
			require.Equal(t, http.StatusUnauthorized, rec.Code)
		}
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodDelete, "/comments/bad", "", &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().DeleteComment(mock.Anything, &postUserID, commentID).
			Return(wrapped(contentusecase.ErrNotFound)).Once()
		rec := serve(router, newRequest(http.MethodDelete, "/comments/"+commentID.String(), "", &postUserID))
		require.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().DeleteComment(mock.Anything, &postUserID, commentID).Return(nil).Once()
		rec := serve(router, newRequest(http.MethodDelete, "/comments/"+commentID.String(), "", &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
	})
}

func TestPostHandler_LikeComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	nilUUID := uuid.Nil

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		for _, userID := range []*uuid.UUID{nil, &nilUUID} {
			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodPost, "/comments/"+commentID.String()+"/like", "", userID))
			require.Equal(t, http.StatusUnauthorized, rec.Code)
		}
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPost, "/comments/bad/like", "", &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().LikeComment(mock.Anything, &postUserID, commentID).
			Return(int64(0), wrapped(contentusecase.ErrCommentAccessChanged)).Once()
		rec := serve(router, newRequest(http.MethodPost, "/comments/"+commentID.String()+"/like", "", &postUserID))
		require.Equal(t, http.StatusConflict, rec.Code)
		got := testutils.DecodeJSON[response.ErrorResponse](t, rec)
		require.Equal(t, "access_changed", got.Error)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().LikeComment(mock.Anything, &postUserID, commentID).Return(int64(5), nil).Once()
		rec := serve(router, newRequest(http.MethodPost, "/comments/"+commentID.String()+"/like", "", &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentLikeResponse](t, rec)
		require.Equal(t, int64(5), got.LikesCount)
		require.True(t, got.LikedByMe)
	})
}

func TestPostHandler_UnlikeComment(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()
	nilUUID := uuid.Nil

	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		for _, userID := range []*uuid.UUID{nil, &nilUUID} {
			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodDelete, "/comments/"+commentID.String()+"/like", "", userID))
			require.Equal(t, http.StatusUnauthorized, rec.Code)
		}
	})

	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodDelete, "/comments/bad/like", "", &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().DeleteCommentLike(mock.Anything, &postUserID, commentID).
			Return(int64(0), wrapped(contentusecase.ErrNotFound)).Once()
		rec := serve(router, newRequest(http.MethodDelete, "/comments/"+commentID.String()+"/like", "", &postUserID))
		require.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().DeleteCommentLike(mock.Anything, &postUserID, commentID).Return(int64(4), nil).Once()
		rec := serve(router, newRequest(http.MethodDelete, "/comments/"+commentID.String()+"/like", "", &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentLikeResponse](t, rec)
		require.Equal(t, int64(4), got.LikesCount)
		require.False(t, got.LikedByMe)
	})
}

func TestPostHandler_CommentContext(t *testing.T) {
	t.Parallel()

	commentID := uuid.New()

	t.Run("invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/bad/comments/"+commentID.String()+"/context", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("invalid comment id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/bad/context", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().GetCommentContext(mock.Anything, &postUserID, postID, commentID).
			Return(nil, wrapped(contentusecase.ErrNotFound)).Once()
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+commentID.String()+"/context", "", &postUserID))
		require.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		result := &dto.CommentContextResponse{
			Root:      dto.CommentItem{ID: uuid.New(), PostID: postID, Text: "root"},
			Comment:   dto.CommentItem{ID: commentID, PostID: postID, Text: "target"},
			Ancestors: []dto.CommentItem{},
			Depth:     1,
		}
		uc.EXPECT().GetCommentContext(mock.Anything, &postUserID, postID, commentID).
			Return(result, nil).Once()

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+commentID.String()+"/context", "", &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentContextResponse](t, rec)
		require.Equal(t, commentID, got.Comment.ID)
		require.Equal(t, 1, got.Depth)
	})
}

func TestPostHandler_Likes(t *testing.T) {
	t.Parallel()

	postTarget := dto.LikeTarget{PostID: postID}
	commentID := uuid.New()
	commentTarget := dto.LikeTarget{PostID: postID, CommentID: commentID}
	liker := dto.Liker{ID: uuid.New(), Username: "liker", Nickname: "Лайкер"}

	t.Run("post likes invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet, "/posts/bad/likes", "", &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("post likes invalid cursor", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/likes?cursor=not-valid", "", &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("post likes usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().ListLikes(mock.Anything, &postUserID, postTarget, (*dto.LikeCursor)(nil)).
			Return(nil, wrapped(contentusecase.ErrForbidden)).Once()
		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/likes", "", &postUserID))
		require.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("post likes success with next cursor", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		next := &dto.LikeCursor{Target: postTarget, CreatedAt: postTime, ID: uuid.New()}
		uc.EXPECT().ListLikes(mock.Anything, &postUserID, postTarget, (*dto.LikeCursor)(nil)).
			Return(&dto.LikesPage{Items: []dto.Liker{liker}, Next: next}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/likes", "", &postUserID))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.LikesResponse](t, rec)
		require.Len(t, got.Items, 1)
		require.Equal(t, liker.ID, got.Items[0].ID)
		require.NotNil(t, got.NextCursor)
		raw, err := handlers.PopularCommentsCursor.Encode(nil)
		require.NoError(t, err)
		require.Nil(t, raw)
		decoded, err := decodeLikesCursor(*got.NextCursor)
		require.NoError(t, err)
		require.NotNil(t, decoded)
		require.Equal(t, next.Target, decoded.Target)
		require.Equal(t, next.ID, decoded.ID)
		require.True(t, decoded.CreatedAt.Equal(next.CreatedAt))
	})

	t.Run("post likes encode error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().ListLikes(mock.Anything, &postUserID, postTarget, (*dto.LikeCursor)(nil)).
			Return(&dto.LikesPage{Items: []dto.Liker{}, Next: &dto.LikeCursor{}}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/likes", "", &postUserID))
		require.Equal(t, http.StatusInternalServerError, rec.Code)
	})

	t.Run("comment likes invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/bad/comments/"+commentID.String()+"/likes", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("comment likes invalid comment id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/bad/likes", "", nil))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("comment likes success anonymous", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().ListLikes(mock.Anything, (*uuid.UUID)(nil), commentTarget, (*dto.LikeCursor)(nil)).
			Return(&dto.LikesPage{Items: []dto.Liker{}}, nil).Once()

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+commentID.String()+"/likes", "", nil))
		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.LikesResponse](t, rec)
		require.Empty(t, got.Items)
		require.Nil(t, got.NextCursor)
	})
}

func decodeLikesCursor(raw string) (*dto.LikeCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Kind    string          `json:"kind"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(decoded, &envelope); err != nil {
		return nil, err
	}
	if envelope.Kind != "likes" {
		return nil, fmt.Errorf("unexpected cursor kind %q", envelope.Kind)
	}
	var cur dto.LikeCursor
	if err := json.Unmarshal(envelope.Payload, &cur); err != nil {
		return nil, err
	}
	return &cur, nil
}

func TestStatisticsHandler_AddPostView(t *testing.T) {
	t.Parallel()

	t.Run("invalid post id", func(t *testing.T) {
		t.Parallel()
		router, _ := newRouter(t)
		rec := serve(router, newRequest(http.MethodPost, "/posts/bad/views", "", &postUserID))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("usecase error", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().CreatePostView(mock.Anything, &postUserID, postID).
			Return(wrapped(contentusecase.ErrNotFound)).Once()
		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/views", "", &postUserID))
		require.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("success with user", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().CreatePostView(mock.Anything, &postUserID, postID).Return(nil).Once()
		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/views", "", &postUserID))
		require.Equal(t, http.StatusNoContent, rec.Code)
	})

	t.Run("success anonymous", func(t *testing.T) {
		t.Parallel()
		router, uc := newRouter(t)
		uc.EXPECT().CreatePostView(mock.Anything, (*uuid.UUID)(nil), postID).Return(nil).Once()
		rec := serve(router, newRequest(http.MethodPost, "/posts/"+postID.String()+"/views", "", nil))
		require.Equal(t, http.StatusNoContent, rec.Code)
	})
}
