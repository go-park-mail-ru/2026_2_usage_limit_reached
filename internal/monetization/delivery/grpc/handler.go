package grpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type MonetizationUsecase interface {
	ResolvePublicationAudience(context.Context, uuid.UUID, time.Time, *uuid.UUID, func([]publication.AudienceRecipient) error) error
	UpdateSubscriberNickname(ctx context.Context, userID uuid.UUID, nickname string) error
	RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error
	GetPostStatisticsByDonations(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error)
	GetPostStatisticsBySubscribers(ctx context.Context, req dto.PostStatisticsRequest) (*dto.PostStatisticsPage, error)
	GetPostStatisticsByIDs(ctx context.Context, req dto.PostStatisticsRequest) ([]dto.PostStatistics, error)
	CheckAccess(ctx context.Context, viewerID *uuid.UUID, queries []dto.AccessQuery, includeRestriction bool) ([]dto.AccessDecision, error)
	ValidateTiers(ctx context.Context, authorID uuid.UUID, tierIDs []uuid.UUID) ([]dto.TierValidation, error)
	ListAccessibleTiers(ctx context.Context, viewerID *uuid.UUID) ([]uuid.UUID, error)
}

type Handler struct {
	monetizationpb.UnimplementedMonetizationServiceServer

	monetization MonetizationUsecase
	logger       *slog.Logger
}

func NewHandler(monetization MonetizationUsecase, logger *slog.Logger) *Handler {
	return &Handler{monetization: monetization, logger: logger}
}

func (h *Handler) CheckAccess(ctx context.Context, req *monetizationpb.CheckAccessRequest) (*monetizationpb.CheckAccessResponse, error) {
	var viewerID *uuid.UUID
	if req.ViewerId != nil {
		id, err := uuid.Parse(req.GetViewerId())
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid viewer_id")
		}
		viewerID = &id
	}

	queries := make([]dto.AccessQuery, 0, len(req.GetQueries()))
	seen := make(map[uuid.UUID]struct{}, len(req.GetQueries()))
	for _, q := range req.GetQueries() {
		query, err := parseAccessQuery(q)
		if err != nil {
			h.logError(ctx, "check access: skip invalid query", fmt.Errorf("post_id=%q: %w", q.GetPostId(), err))
			continue
		}
		if _, dup := seen[query.PostID]; dup {
			continue
		}
		seen[query.PostID] = struct{}{}

		queries = append(queries, query)
	}

	if len(queries) == 0 {
		return &monetizationpb.CheckAccessResponse{}, nil
	}

	decisions, err := h.monetization.CheckAccess(ctx, viewerID, queries, req.GetIncludeRestriction())
	if err != nil {
		return nil, h.toStatus(ctx, "check access", err)
	}

	return newCheckAccessResponse(decisions), nil
}

func parseAccessQuery(q *monetizationpb.AccessQuery) (dto.AccessQuery, error) {
	postID, err := uuid.Parse(q.GetPostId())
	if err != nil {
		return dto.AccessQuery{}, errors.New("invalid post_id")
	}
	authorID, err := uuid.Parse(q.GetAuthorId())
	if err != nil {
		return dto.AccessQuery{}, errors.New("invalid author_id")
	}
	tierID, err := uuid.Parse(q.GetRequiredTierId())
	if err != nil {
		return dto.AccessQuery{}, errors.New("invalid required_tier_id")
	}

	return dto.AccessQuery{PostID: postID, AuthorID: authorID, RequiredTierID: tierID}, nil
}

func (h *Handler) ValidateTiers(ctx context.Context, req *monetizationpb.ValidateTiersRequest) (*monetizationpb.ValidateTiersResponse, error) {
	authorID, err := uuid.Parse(req.GetAuthorId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid author_id")
	}

	tierIDs := make([]uuid.UUID, 0, len(req.GetTierIds()))
	seen := make(map[uuid.UUID]struct{}, len(req.GetTierIds()))
	for _, raw := range req.GetTierIds() {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid tier_id")
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		tierIDs = append(tierIDs, id)
	}

	tiers, err := h.monetization.ValidateTiers(ctx, authorID, tierIDs)
	if err != nil {
		return nil, h.toStatus(ctx, "validate tiers", err)
	}

	return newValidateTiersResponse(tiers), nil
}

func (h *Handler) ListAccessibleTiers(ctx context.Context, req *monetizationpb.ListAccessibleTiersRequest) (*monetizationpb.ListAccessibleTiersResponse, error) {
	var viewerID *uuid.UUID
	if raw := req.GetViewerId(); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid viewer_id")
		}
		viewerID = &id
	}

	tierIDs, err := h.monetization.ListAccessibleTiers(ctx, viewerID)
	if err != nil {
		return nil, h.toStatus(ctx, "list accessible tiers", err)
	}

	return newListAccessibleTiersResponse(tierIDs), nil
}

func (h *Handler) toStatus(ctx context.Context, action string, err error) error {
	switch {
	case errors.Is(err, monetizationuc.ErrValidation):
		return status.Error(codes.InvalidArgument, "invalid argument")
	case errors.Is(err, monetizationuc.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	}

	h.logError(ctx, action, err)
	return status.Error(codes.Internal, "internal error")
}

func (h *Handler) logError(ctx context.Context, action string, err error) {
	if h.logger == nil {
		return
	}

	h.logger.ErrorContext(ctx, "monetization grpc error",
		slog.String("handler", action),
		slog.String("error", fmt.Sprint(err)),
	)
}
