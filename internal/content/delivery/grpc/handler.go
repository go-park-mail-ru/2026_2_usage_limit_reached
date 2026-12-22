package grpc

import (
	"context"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type ContentUsecase interface {
	GetPublicationAudience(context.Context, uuid.UUID, *uuid.UUID, int) ([]publication.AudienceRecipient, *uuid.UUID, error)
	CompletePublicationAudience(context.Context, uuid.UUID) error
	GetNotificationPosts(context.Context, uuid.UUID, []uuid.UUID) ([]*dto.NotificationPost, error)
}

type Handler struct {
	contentpb.UnimplementedContentServiceServer

	content ContentUsecase
	logger  *slog.Logger
}

func NewHandler(content ContentUsecase, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}

	return &Handler{content: content, logger: logger}
}

func (h *Handler) GetNotificationPosts(ctx context.Context, req *contentpb.GetNotificationPostsRequest) (*contentpb.GetNotificationPostsResponse, error) {
	viewer, err := uuid.Parse(req.GetViewerId())
	if err != nil || viewer == uuid.Nil || len(req.GetPostIds()) > 20 {
		return nil, status.Error(codes.InvalidArgument, "invalid viewer or post ids")
	}

	ids := make([]uuid.UUID, 0, len(req.GetPostIds()))
	for _, raw := range req.GetPostIds() {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			return nil, status.Error(codes.InvalidArgument, "invalid post id")
		}
		ids = append(ids, id)
	}

	posts, err := h.content.GetNotificationPosts(ctx, viewer, ids)
	if err != nil {
		h.logError(ctx, "get notification posts", err)
		return nil, status.Error(codes.Internal, "get notification posts failed")
	}

	return newGetNotificationPostsResponse(posts), nil
}

func (h *Handler) logError(ctx context.Context, action string, err error) {
	h.logger.ErrorContext(ctx, "content grpc error",
		slog.String("handler", action),
		slog.String("error", err.Error()),
	)
}
