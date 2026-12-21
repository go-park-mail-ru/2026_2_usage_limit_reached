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

type timedCommentsFetcher func(context.Context, dto.CommentListParams, *dto.TimedCommentsCursor, models.CommentPostAccess) (*models.CommentList, error)

func (uc *ContentUsecase) GetNewComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor) (*dto.CommentPage[dto.TimedCommentsCursor], error) {
	return uc.getTimedComments(ctx, params, cursor, uc.repo.GetNewComments)
}

func (uc *ContentUsecase) GetOldComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor) (*dto.CommentPage[dto.TimedCommentsCursor], error) {
	return uc.getTimedComments(ctx, params, cursor, uc.repo.GetOldComments)
}

func (uc *ContentUsecase) getTimedComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, getComments timedCommentsFetcher) (*dto.CommentPage[dto.TimedCommentsCursor], error) {
	if params.Limit <= 0 {
		return nil, fmt.Errorf("invalid comment limit: %w", ErrValidation)
	}

	access, err := uc.commentPostAccess(ctx, params.ViewerID, params.PostID)
	if err != nil {
		return nil, err
	}

	list, err := getComments(ctx, params, cursor, *access)
	if err != nil {
		return nil, mapRepoError("list comments", err)
	}

	page := feed.Paginate(list.Items, params.Limit, func(row *models.CommentListItem) dto.TimedCommentsCursor {
		return dto.TimedCommentsCursor{PostID: params.PostID, ParentID: params.ParentID, Sort: params.Sort, CreatedAt: row.CreatedAt, ID: row.ID}
	})

	items, err := uc.prepareCommentItems(ctx, page.Items, params.ViewerID)
	if err != nil {
		return nil, err
	}

	return &dto.CommentPage[dto.TimedCommentsCursor]{
		Page:       feed.Page[dto.CommentItem, dto.TimedCommentsCursor]{Items: items, Next: page.Next},
		TotalCount: list.TotalCount,
	}, nil
}

func (uc *ContentUsecase) GetPopularComments(ctx context.Context, params dto.CommentListParams, cursor *dto.PopularCommentsCursor) (*dto.CommentPage[dto.PopularCommentsCursor], error) {
	if params.Limit <= 0 {
		return nil, fmt.Errorf("invalid comment limit: %w", ErrValidation)
	}

	if cursor != nil && (cursor.LikesCount == nil || *cursor.LikesCount < 0) {
		return nil, fmt.Errorf("invalid popular comment cursor: %w", ErrValidation)
	}

	access, err := uc.commentPostAccess(ctx, params.ViewerID, params.PostID)
	if err != nil {
		return nil, err
	}

	list, err := uc.repo.GetPopularComments(ctx, params, cursor, *access)
	if err != nil {
		return nil, mapRepoError("list comments", err)
	}

	page := feed.Paginate(list.Items, params.Limit, func(row *models.CommentListItem) dto.PopularCommentsCursor {
		return dto.PopularCommentsCursor{PostID: params.PostID, ParentID: params.ParentID, Sort: params.Sort, CreatedAt: row.CreatedAt, ID: row.ID, LikesCount: &row.LikesCount}
	})

	items, err := uc.prepareCommentItems(ctx, page.Items, params.ViewerID)
	if err != nil {
		return nil, err
	}

	return &dto.CommentPage[dto.PopularCommentsCursor]{
		Page:       feed.Page[dto.CommentItem, dto.PopularCommentsCursor]{Items: items, Next: page.Next},
		TotalCount: list.TotalCount,
	}, nil
}

type commentRepliesFetcher func(context.Context, dto.CommentListParams, *dto.CommentBranchCursor, models.CommentPostAccess) (*models.CommentList, error)

func (uc *ContentUsecase) GetNewCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor) (*dto.CommentPage[dto.CommentBranchCursor], error) {
	return uc.getCommentReplies(ctx, params, cursor, uc.repo.GetNewCommentReplies)
}

func (uc *ContentUsecase) GetOldCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor) (*dto.CommentPage[dto.CommentBranchCursor], error) {
	return uc.getCommentReplies(ctx, params, cursor, uc.repo.GetOldCommentReplies)
}

func (uc *ContentUsecase) GetPopularCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor) (*dto.CommentPage[dto.CommentBranchCursor], error) {
	return uc.getCommentReplies(ctx, params, cursor, uc.repo.GetPopularCommentReplies)
}

func (uc *ContentUsecase) getCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, fetch commentRepliesFetcher) (*dto.CommentPage[dto.CommentBranchCursor], error) {
	if params.Limit <= 0 {
		return nil, fmt.Errorf("invalid comment limit: %w", ErrValidation)
	}

	if params.ParentID == nil || *params.ParentID == uuid.Nil {
		return nil, fmt.Errorf("invalid comment branch root: %w", ErrValidation)
	}

	access, err := uc.commentPostAccess(ctx, params.ViewerID, params.PostID)
	if err != nil {
		return nil, err
	}

	list, err := fetch(ctx, params, cursor, *access)
	if err != nil {
		return nil, mapRepoError("list comment replies", err)
	}

	page := feed.Paginate(list.Items, params.Limit, func(row *models.CommentListItem) dto.CommentBranchCursor {
		return dto.CommentBranchCursor{
			PostID: params.PostID,
			RootID: *params.ParentID,
			Sort:   params.Sort,
			Path:   row.BranchPath,
		}
	})

	items, err := uc.prepareCommentItems(ctx, page.Items, params.ViewerID)
	if err != nil {
		return nil, err
	}

	return &dto.CommentPage[dto.CommentBranchCursor]{
		Page: feed.Page[dto.CommentItem, dto.CommentBranchCursor]{Items: items, Next: page.Next},
	}, nil
}

func (uc *ContentUsecase) prepareCommentItems(ctx context.Context, items []*models.CommentListItem, viewerID *uuid.UUID) ([]dto.CommentItem, error) {
	ids := make([]uuid.UUID, 0, len(items))
	for _, row := range items {
		if !row.Deleted {
			ids = append(ids, row.UserID)
		}
	}

	authors, err := uc.getAuthorsInfo(ctx, ids...)
	if err != nil {
		return nil, err
	}

	out := make([]dto.CommentItem, 0, len(items))
	for _, row := range items {
		var author *dto.AuthorResponse
		if !row.Deleted {
			author = authors[row.UserID]
		}

		item := dto.ToCommentItem(row, author)

		ownsComment := !row.Deleted && viewerID != nil && *viewerID == row.UserID
		item.CanEdit = ownsComment
		item.CanDelete = ownsComment
		out = append(out, item)
	}

	return out, nil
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

const commentAncestorsLimit = 50

func (uc *ContentUsecase) GetCommentContext(ctx context.Context, userID *uuid.UUID, postID, commentID uuid.UUID) (*dto.CommentContextResponse, error) {
	if postID == uuid.Nil || commentID == uuid.Nil {
		return nil, fmt.Errorf("invalid comment target: %w", ErrValidation)
	}

	access, err := uc.commentPostAccess(ctx, userID, postID)
	if err != nil {
		return nil, err
	}

	params := dto.CommentContextParams{
		PostID:         postID,
		CommentID:      commentID,
		ViewerID:       userID,
		AncestorsLimit: commentAncestorsLimit,
	}

	result, err := uc.repo.GetCommentContext(ctx, params, *access)
	if err != nil {
		return nil, mapRepoError("get comment context", err)
	}

	items, err := uc.prepareCommentItems(ctx, result.Items, userID)
	if err != nil {
		return nil, err
	}

	response := &dto.CommentContextResponse{
		Root:               items[0],
		Ancestors:          make([]dto.CommentItem, 0),
		Comment:            items[len(items)-1],
		Depth:              result.Depth,
		AncestorsTruncated: result.Depth > commentAncestorsLimit+1,
	}

	if result.Depth > 0 {
		response.ReplyTo = &items[len(items)-2]
		response.Ancestors = items[1 : len(items)-1]
	}

	return response, nil
}
