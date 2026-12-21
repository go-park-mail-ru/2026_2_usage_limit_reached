package handlers

import (
	"github.com/google/uuid"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
)

const (
	typeTimedPosts   cursor.CursorType = "timed_posts"
	typePopularPosts cursor.CursorType = "popular_posts"
)

var (
	TimedPostsCursor = cursor.Codec[dto.TimedPostsCursor]{
		Kind: typeTimedPosts,
		Valid: func(c *dto.TimedPostsCursor) bool {
			return !c.PublishedOrUpdatedAt.IsZero() && c.PostID != uuid.Nil
		},
	}

	PopularPostsCursor = cursor.Codec[dto.PopularPostsCursor]{
		Kind: typePopularPosts,
		Valid: func(c *dto.PopularPostsCursor) bool {
			return c.Likes >= 0 && !c.PublishedAt.IsZero() && c.PostID != uuid.Nil
		},
	}

	TimedCommentsCursor = cursor.Codec[dto.TimedCommentsCursor]{
		Kind: "comments",
		Valid: func(c *dto.TimedCommentsCursor) bool {
			return c.PostID != uuid.Nil && c.ID != uuid.Nil && !c.CreatedAt.IsZero() &&
				(c.ParentID == nil || *c.ParentID != uuid.Nil) &&
				(c.Sort == "new" || c.Sort == "old")
		},
	}

	likesCursorCodec = cursor.Codec[dto.LikeCursor]{
		Kind: "likes",
		Valid: func(c *dto.LikeCursor) bool {
			return c.Target.PostID != uuid.Nil && c.ID != uuid.Nil && !c.CreatedAt.IsZero()
		},
	}

	PopularCommentsCursor = cursor.Codec[dto.PopularCommentsCursor]{
		Kind: "popular_comments",
		Valid: func(c *dto.PopularCommentsCursor) bool {
			return c.PostID != uuid.Nil && c.ID != uuid.Nil && !c.CreatedAt.IsZero() &&
				(c.ParentID == nil || *c.ParentID != uuid.Nil) && c.LikesCount != nil && *c.LikesCount >= 0 &&
				c.Sort == "popular"
		},
	}

	CommentBranchCursor = cursor.Codec[dto.CommentBranchCursor]{
		Kind: "comment_branch",
		Valid: func(c *dto.CommentBranchCursor) bool {
			return c.PostID != uuid.Nil && c.RootID != uuid.Nil && c.Path != "" &&
				(c.Sort == "new" || c.Sort == "old" || c.Sort == "popular")
		},
	}
)
