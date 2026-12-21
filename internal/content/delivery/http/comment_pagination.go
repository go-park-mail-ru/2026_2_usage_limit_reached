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

type commentCursorScope struct {
	PostID   uuid.UUID
	ParentID *uuid.UUID
	Sort     string
}

func loadCommentPage[C any](
	ctx context.Context,
	params dto.CommentListParams,
	rawCursor string,
	codec cursor.Codec[C],
	fetch func(context.Context, dto.CommentListParams, *C) (*dto.CommentPage[C], error),
	scope func(*C) commentCursorScope,
) (*dto.CommentPage[string], error) {
	cur, err := codec.Decode(rawCursor)
	if err != nil {
		return nil, fmt.Errorf("decode comment cursor: %w: %w", validator.ErrValidation, err)
	}

	if cur != nil && !matchesCommentCursor(scope(cur), params) {
		return nil, fmt.Errorf("cursor does not match comment list: %w", validator.ErrValidation)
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

func timedCursorScope(c *dto.TimedCommentsCursor) commentCursorScope {
	return commentCursorScope{PostID: c.PostID, ParentID: c.ParentID, Sort: c.Sort}
}

func popularCursorScope(c *dto.PopularCommentsCursor) commentCursorScope {
	return commentCursorScope{PostID: c.PostID, ParentID: c.ParentID, Sort: c.Sort}
}

func branchCursorScope(c *dto.CommentBranchCursor) commentCursorScope {
	rootID := c.RootID
	return commentCursorScope{PostID: c.PostID, ParentID: &rootID, Sort: c.Sort}
}

func matchesCommentCursor(cursor commentCursorScope, params dto.CommentListParams) bool {
	if cursor.PostID != params.PostID || cursor.Sort != params.Sort {
		return false
	}

	if params.ParentID == nil {
		return cursor.ParentID == nil
	}

	return cursor.ParentID != nil && *cursor.ParentID == *params.ParentID
}
