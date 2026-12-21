package handlers_test

import (
	"net/http"
	"testing"

	handlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestPostHandler_Comments_RootThreadRepliesCount(t *testing.T) {
	t.Parallel()

	router, uc := newRouter(t)
	threadCount := int64(3)
	total := int64(7)
	item := dto.CommentItem{
		ID:                 uuid.New(),
		PostID:             postID,
		RepliesCount:       1,
		ThreadRepliesCount: &threadCount,
	}

	uc.EXPECT().GetNewComments(mock.Anything, mock.MatchedBy(func(p dto.CommentListParams) bool {
		return p.PostID == postID && p.ParentID == nil && p.Sort == "new" &&
			p.Limit == defaultLimit && p.ViewerID == nil
	}), (*dto.TimedCommentsCursor)(nil)).Return(&dto.CommentPage[dto.TimedCommentsCursor]{
		Page:       feed.Page[dto.CommentItem, dto.TimedCommentsCursor]{Items: []dto.CommentItem{item}},
		TotalCount: &total,
	}, nil)

	rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String()+"/comments?sort=new", "", anonymous))

	require.Equal(t, http.StatusOK, rec.Code)
	got := testutils.DecodeJSON[dto.RootCommentsPageResponse](t, rec)
	require.Equal(t, total, got.TotalCount)
	require.Len(t, got.Items, 1)
	require.NotNil(t, got.Items[0].ThreadRepliesCount)
	require.Equal(t, threadCount, *got.Items[0].ThreadRepliesCount)
}

func TestPostHandler_CommentReplies_BranchCursor(t *testing.T) {
	t.Parallel()

	rootID := uuid.New()
	next := &dto.CommentBranchCursor{
		PostID: postID,
		RootID: rootID,
		Sort:   "new",
		Path:   "token-a,token-b,",
	}
	encodedNext, err := handlers.CommentBranchCursor.Encode(next)
	require.NoError(t, err)
	require.NotNil(t, encodedNext)

	item := dto.CommentItem{ID: uuid.New(), PostID: postID, ParentID: &rootID}
	paramsMatch := mock.MatchedBy(func(p dto.CommentListParams) bool {
		return p.PostID == postID && p.ParentID != nil && *p.ParentID == rootID &&
			p.Sort == "new" && p.Limit == 50 && p.ViewerID == nil
	})

	t.Run("first page", func(t *testing.T) {
		t.Parallel()

		router, uc := newRouter(t)
		uc.EXPECT().GetNewCommentReplies(mock.Anything, paramsMatch, (*dto.CommentBranchCursor)(nil)).
			Return(&dto.CommentPage[dto.CommentBranchCursor]{
				Page: feed.Page[dto.CommentItem, dto.CommentBranchCursor]{Items: []dto.CommentItem{item}, Next: next},
			}, nil)

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=new&limit=50", "", anonymous))

		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentsPageResponse](t, rec)
		require.Len(t, got.Items, 1)
		require.NotNil(t, got.NextCursor)
		require.Equal(t, *encodedNext, *got.NextCursor)
	})

	t.Run("next page", func(t *testing.T) {
		t.Parallel()

		router, uc := newRouter(t)
		uc.EXPECT().GetNewCommentReplies(mock.Anything, paramsMatch, mock.MatchedBy(func(c *dto.CommentBranchCursor) bool {
			return c != nil && *c == *next
		})).Return(&dto.CommentPage[dto.CommentBranchCursor]{
			Page: feed.Page[dto.CommentItem, dto.CommentBranchCursor]{Items: []dto.CommentItem{}},
		}, nil)

		rec := serve(router, newRequest(http.MethodGet,
			"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=new&limit=50&cursor="+*encodedNext,
			"", anonymous))

		require.Equal(t, http.StatusOK, rec.Code)
		got := testutils.DecodeJSON[dto.CommentsPageResponse](t, rec)
		require.Empty(t, got.Items)
		require.Nil(t, got.NextCursor)
	})
}

func TestPostHandler_CommentReplies_RejectsForeignCursor(t *testing.T) {
	t.Parallel()

	rootID := uuid.New()
	cursors := []*dto.CommentBranchCursor{
		{PostID: postID, RootID: uuid.New(), Sort: "new", Path: "token,"},
		{PostID: postID, RootID: rootID, Sort: "old", Path: "token,"},
	}
	for _, cur := range cursors {
		t.Run(cur.Sort+"/"+cur.RootID.String(), func(t *testing.T) {
			t.Parallel()

			raw, err := handlers.CommentBranchCursor.Encode(cur)
			require.NoError(t, err)
			require.NotNil(t, raw)

			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodGet,
				"/posts/"+postID.String()+"/comments/"+rootID.String()+"/replies?sort=new&limit=50&cursor="+*raw,
				"", anonymous))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}
