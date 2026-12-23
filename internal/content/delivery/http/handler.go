package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
)

type ContentUsecase interface {
	CreatePost(ctx context.Context, userID *uuid.UUID, p dto.PostRequest) (uuid.UUID, error)
	GetPost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (*dto.PostInfo, error)
	GetMyNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error)
	GetMyOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error)
	GetMyPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int) (*dto.PopularPostsPage, error)
	GetMyNewDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error)
	GetMyOldDrafts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error)
	GetNewPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) (*dto.TimedPostsPage, error)
	GetOldPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.TimedPostsCursor, limit int, filters dto.FeedFilters) (*dto.TimedPostsPage, error)
	GetPopularPosts(ctx context.Context, userID *uuid.UUID, cursor *dto.PopularPostsCursor, limit int, filters dto.FeedFilters) (*dto.PopularPostsPage, error)
	GetUserNewPosts(ctx context.Context, userID *uuid.UUID, authorUsername string, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error)
	GetUserOldPosts(ctx context.Context, userID *uuid.UUID, authorUsername string, cursor *dto.TimedPostsCursor, limit int) (*dto.TimedPostsPage, error)
	GetUserPopularPosts(ctx context.Context, userID *uuid.UUID, authorUsername string, cursor *dto.PopularPostsCursor, limit int) (*dto.PopularPostsPage, error)
	UpdatePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID, p dto.PostRequest, lastUpdatedAt time.Time) error
	DeletePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) error

	UploadAttachment(ctx context.Context, userID *uuid.UUID, upload dto.AttachmentUpload) (*dto.Attachment, error)
	OpenAttachment(ctx context.Context, userID *uuid.UUID, id uuid.UUID, rng *dto.AttachmentRange) (*dto.AttachmentStream, error)

	ListLikes(context.Context, *uuid.UUID, dto.LikeTarget, *dto.LikeCursor) (*dto.LikesPage, error)
	LikePost(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error)
	DeletePostLike(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) (int64, error)

	GetNewComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor) (*dto.CommentPage[dto.TimedCommentsCursor], error)
	GetOldComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor) (*dto.CommentPage[dto.TimedCommentsCursor], error)
	GetPopularComments(ctx context.Context, params dto.CommentListParams, cursor *dto.PopularCommentsCursor) (*dto.CommentPage[dto.PopularCommentsCursor], error)
	GetNewCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor) (*dto.CommentPage[dto.CommentBranchCursor], error)
	GetOldCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor) (*dto.CommentPage[dto.CommentBranchCursor], error)
	GetPopularCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor) (*dto.CommentPage[dto.CommentBranchCursor], error)
	LikeComment(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID) (int64, error)
	DeleteCommentLike(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID) (int64, error)
	UpdateComment(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID, req dto.UpdateCommentRequest) (*dto.CommentResponse, error)
	DeleteComment(ctx context.Context, userID *uuid.UUID, commentID uuid.UUID) error
	GetCommentContext(ctx context.Context, userID *uuid.UUID, postID, commentID uuid.UUID) (*dto.CommentContextResponse, error)
	CreateComment(ctx context.Context, userID *uuid.UUID, postID uuid.UUID, req dto.CreateCommentRequest) (*dto.CommentResponse, error)

	GetPostStatistics(ctx context.Context, userID *uuid.UUID, params dto.PostStatisticsParams) (*dto.PostStatisticsPage, error)
	CreatePostView(ctx context.Context, userID *uuid.UUID, postID uuid.UUID) error
}

func attachmentURL(base string, id uuid.UUID) string {
	return strings.TrimRight(base, "/") + "/" + id.String()
}

func applyAttachmentURLs(base string, attachments []*dto.Attachment) {
	for _, attachment := range attachments {
		attachment.URL = attachmentURL(base, attachment.ID)
	}
}

func applyCoverURL(base string, post *dto.PostInfo) {
	if post.CoverMediaID == nil {
		return
	}

	url := attachmentURL(base, *post.CoverMediaID)
	post.CoverURL = &url
}

func applyPreviewCoverURLs(base string, posts []*dto.PostPreview) {
	for _, post := range posts {
		if post == nil || post.CoverMediaID == nil {
			continue
		}

		url := attachmentURL(base, *post.CoverMediaID)
		post.CoverURL = &url
	}
}

func handleError(ctx context.Context, logger *slog.Logger, w http.ResponseWriter, action string, err error) {
	logError(ctx, logger, action, err)
	switch {
	case errors.Is(err, contentusecase.ErrInvalidCursor):
		response.WriteJSON(w, http.StatusBadRequest, response.ErrorResponse{Error: "invalid_cursor"})
	case errors.Is(err, contentusecase.ErrCommentParentDeleted):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "parent_deleted"})
	case errors.Is(err, contentusecase.ErrCommentVersionConflict):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "version_conflict"})
	case errors.Is(err, contentusecase.ErrCommentAccessChanged):
		response.WriteJSON(w, http.StatusConflict, response.ErrorResponse{Error: "access_changed"})
	case errors.Is(err, contentusecase.ErrConflict):
		response.ErrorConflict(w)
	case errors.Is(err, contentusecase.ErrForbidden):
		response.ErrorForbidden(w)
	case errors.Is(err, contentusecase.ErrUnauthorized):
		response.ErrorUnauthorized(w)
	case errors.Is(err, contentusecase.ErrNotFound):
		response.ErrorNotFound(w)
	case errors.Is(err, contentusecase.ErrMediaTooLarge):
		response.ErrorPayloadTooLarge(w)
	case errors.Is(err, contentusecase.ErrUnsupportedMediaType):
		response.ErrorUnsupportedMediaType(w)
	case errors.Is(err, contentusecase.ErrRangeNotSatisfiable):
		response.ErrorRequestedRangeNotSatisfiable(w)
	case errors.Is(err, contentusecase.ErrTooManyPendingMedia):
		response.ErrorTooManyRequests(w)
	case errors.Is(err, contentusecase.ErrCommentAccessUnavailable), errors.Is(err, contentusecase.ErrPublicationAudienceUnavailable):
		response.ErrorServiceUnavailable(w)
	case errors.Is(err, validator.ErrValidation), errors.Is(err, contentusecase.ErrValidation):
		response.ErrorBadRequest(w)
	default:
		response.ErrorInternal(w)
	}
}

func logError(ctx context.Context, logger *slog.Logger, action string, err error) {
	if logger == nil {
		return
	}

	logger.ErrorContext(ctx, "content http error",
		slog.String("handler", action),
		slog.String("error", err.Error()),
	)
}
