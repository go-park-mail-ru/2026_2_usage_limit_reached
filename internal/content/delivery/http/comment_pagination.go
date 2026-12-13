package handlers

import (
	"context"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

func loadCommentPage[C any](
	ctx context.Context,
	params dto.CommentListParams,
	rawCursor string,
	codec cursor.Codec[C],
	fetch func(context.Context, dto.CommentListParams, *C) (*dto.CommentPage[C], error),
	scope func(*C) (uuid.UUID, *uuid.UUID),
) (*dto.CommentPage[string], error) {
	cur, err := codec.Decode(rawCursor)
	if err != nil {
		return nil, fmt.Errorf("decode comment cursor: %w: %w", validator.ErrValidation, err)
	}

	if cur != nil {
		postID, parentID := scope(cur)
		if !matchesCommentCursor(postID, parentID, params.PostID, params.ParentID) {
			return nil, fmt.Errorf("cursor does not match comment list: %w", validator.ErrValidation)
		}
	}

	page, err := fetch(ctx, params, cur)
	if err != nil {
		return nil, err
	}

	next, err := codec.Encode(page.Next)
	if err != nil {
		return nil, fmt.Errorf("encode comment cursor: %w", err)
	}

	return &dto.CommentPage[string]{
		Page:       feed.Page[dto.CommentItem, string]{Items: page.Items, Next: next},
		TotalCount: page.TotalCount,
	}, nil
}

func timedCursorScope(c *dto.TimedCommentsCursor) (uuid.UUID, *uuid.UUID) {
	return c.PostID, c.ParentID
}

func popularCursorScope(c *dto.PopularCommentsCursor) (uuid.UUID, *uuid.UUID) {
	return c.PostID, c.ParentID
}

func matchesCommentCursor(cursorPostID uuid.UUID, cursorParentID *uuid.UUID, postID uuid.UUID, parentID *uuid.UUID) bool {
	if cursorPostID != postID {
		return false
	}

	if parentID == nil {
		return cursorParentID == nil
	}

	return cursorParentID != nil && *cursorParentID == *parentID
}
