package usecase

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/google/uuid"
)

var ErrCommentAccessUnavailable = errors.New("comment access check unavailable")

func (uc *ContentUsecase) CreateComment(ctx context.Context, userID *uuid.UUID, postID uuid.UUID, req dto.CreateCommentRequest) (*dto.CommentResponse, error) {
	if userID == nil || *userID == uuid.Nil {
		return nil, ErrUnauthorized
	}

	if postID == uuid.Nil || (req.ParentID != nil && *req.ParentID == uuid.Nil) {
		return nil, fmt.Errorf("invalid comment target: %w", ErrValidation)
	}

	if !uc.validator.IsValidCommentText(req.Text) {
		return nil, fmt.Errorf("invalid comment text: %w", ErrValidation)
	}

	access, err := uc.commentPostAccess(ctx, userID, postID)
	if err != nil {
		return nil, err
	}

	comment := models.Comment{PostID: postID, UserID: *userID, ParentID: req.ParentID, Text: req.Text}

	created, err := uc.repo.CreateComment(ctx, comment, *access)
	if err != nil {
		return nil, mapRepoError("create comment", err)
	}

	return dto.ToCommentResponse(created), nil
}

func (uc *ContentUsecase) commentPostAccess(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*models.CommentPostAccess, error) {
	access, err := uc.repo.GetCommentPostAccess(ctx, postID)
	if err != nil {
		return access, mapRepoError("get comment post access", err)
	}

	if access.RequiredTierID == nil || (userID != nil && *userID == access.AuthorID) {
		return access, nil
	}

	if userID == nil {
		return access, ErrForbidden
	}

	tiers, err := uc.accessibleTiers(ctx, userID)
	if errors.Is(err, monetizationcontracts.ErrUnavailable) {
		return access, fmt.Errorf("%w: %w", ErrCommentAccessUnavailable, err)
	}

	if err != nil {
		return access, err
	}

	if !slices.Contains(tiers, *access.RequiredTierID) {
		return access, fmt.Errorf("insufficient subscription tier: %w", ErrForbidden)
	}

	return access, nil
}

func (uc *ContentUsecase) GetComments(ctx context.Context, userID *uuid.UUID, postID uuid.UUID, parentID *uuid.UUID, cursor *dto.CommentCursor, limit int) (*feed.Page[dto.CommentItem, dto.CommentCursor], error) {
	access, err := uc.commentPostAccess(ctx, userID, postID)
	if err != nil {
		return nil, err
	}

	query := dto.CommentListQuery{ViewerID: userID, PostID: postID, ParentID: parentID, Limit: limit + 1}
	if cursor != nil {
		query.AfterCreatedAt = &cursor.CreatedAt
		query.AfterID = cursor.ID
	}

	items, err := uc.repo.GetComments(ctx, query, *access)
	if err != nil {
		return nil, mapRepoError("list comments", err)
	}

	page := feed.Paginate(items, limit, func(row *models.CommentListItem) dto.CommentCursor {
		return dto.CommentCursor{PostID: postID, ParentID: parentID, CreatedAt: row.CreatedAt, ID: row.ID}
	})

	ids := make([]uuid.UUID, 0, len(page.Items))
	for _, row := range page.Items {
		if !row.Deleted {
			ids = append(ids, row.UserID)
		}
	}

	authors, err := uc.getPostAuthorsInfo(ctx, ids...)
	if err != nil {
		return nil, err
	}

	out := make([]dto.CommentItem, 0, len(page.Items))
	for _, row := range page.Items {
		item := dto.CommentItem{
			ID:         row.ID,
			PostID:     row.PostID,
			ParentID:   row.ParentID,
			Text:       row.Text,
			CreatedAt:  row.CreatedAt,
			UpdatedAt:  row.UpdatedAt,
			LikesCount: row.LikesCount,
			LikedByMe:  row.LikedByMe,
			HasReplies: row.HasReplies,
			Deleted:    row.Deleted,
		}

		if !row.Deleted {
			item.Author = authors[row.UserID]
		}

		out = append(out, item)
	}

	return &feed.Page[dto.CommentItem, dto.CommentCursor]{Items: out, Next: page.Next}, nil
}

func (uc *ContentUsecase) UpdateComment(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID, req dto.UpdateCommentRequest) (*dto.CommentResponse, error) {
	if userID == nil || *userID == uuid.Nil {
		return nil, ErrUnauthorized
	}

	if commentID == uuid.Nil || req.LastUpdatedAt.IsZero() {
		return nil, fmt.Errorf("invalid comment id or last_updated_at: %w", ErrValidation)
	}

	if !uc.validator.IsValidCommentText(req.Text) {
		return nil, fmt.Errorf("invalid comment text: %w", ErrValidation)
	}

	postID, err := uc.repo.GetEditableCommentPostID(ctx, commentID, *userID)
	if err != nil {
		return nil, mapRepoError("get editable comment", err)
	}

	access, err := uc.commentPostAccess(ctx, userID, postID)
	if err != nil {
		return nil, err
	}

	comment := models.Comment{ID: commentID, PostID: postID, UserID: *userID, Text: req.Text}
	updated, err := uc.repo.UpdateComment(ctx, comment, req.LastUpdatedAt, *access)
	if err != nil {
		return nil, mapRepoError("update comment", err)
	}

	return dto.ToCommentResponse(updated), nil
}

func (uc *ContentUsecase) DeleteComment(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID) error {
	if userID == nil || *userID == uuid.Nil {
		return ErrUnauthorized
	}

	if commentID == uuid.Nil {
		return fmt.Errorf("invalid comment id: %w", ErrValidation)
	}

	if err := uc.repo.DeleteComment(ctx, commentID, *userID); err != nil {
		return mapRepoError("delete comment", err)
	}

	return nil
}

func (uc *ContentUsecase) LikeComment(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID) (int64, error) {
	if userID == nil || *userID == uuid.Nil {
		return 0, ErrUnauthorized
	}

	if commentID == uuid.Nil {
		return 0, ErrValidation
	}

	postID, err := uc.repo.GetCommentPostID(ctx, commentID)
	if err != nil {
		return 0, mapRepoError("like comment", err)
	}

	access, err := uc.commentPostAccess(ctx, userID, postID)
	if err != nil {
		return 0, err
	}

	count, err := uc.repo.LikeComment(ctx, commentID, postID, *userID, *access)
	if err != nil {
		return 0, mapRepoError("like comment", err)
	}

	return count, nil
}

func (uc *ContentUsecase) DeleteCommentLike(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID) (int64, error) {
	if userID == nil || *userID == uuid.Nil {
		return 0, ErrUnauthorized
	}

	if commentID == uuid.Nil {
		return 0, ErrValidation
	}

	count, err := uc.repo.DeleteCommentLike(ctx, commentID, *userID)
	if err != nil {
		return 0, mapRepoError("unlike comment", err)
	}

	return count, nil
}
