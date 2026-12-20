package grpc

import (
	"context"
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func (h *Handler) GetAuthorIncome(ctx context.Context, req *monetizationpb.GetAuthorIncomeRequest) (*monetizationpb.GetAuthorIncomeResponse, error) {
	authorID, err := uuid.Parse(req.GetAuthorId())
	if err != nil || authorID == uuid.Nil {
		return nil, status.Error(codes.InvalidArgument, "invalid author_id")
	}

	if req.GetFrom().CheckValid() != nil || req.GetTo().CheckValid() != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid income interval")
	}
	if req.GetAuthorCreatedAt().CheckValid() != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid author_created_at")
	}

	result, err := h.monetization.GetAuthorIncome(ctx, dto.AuthorIncomeRequest{
		AuthorCreatedAt: req.GetAuthorCreatedAt().AsTime(),
		AuthorID:        authorID,
		From:            req.GetFrom().AsTime(),
		To:              req.GetTo().AsTime(),
		Timezone:        req.GetTimezone(),
	})
	if err != nil {
		return nil, h.toStatus(ctx, "get author income", err)
	}

	return newAuthorIncomeResponse(result), nil
}

func (h *Handler) GetPostStatistics(ctx context.Context, req *monetizationpb.GetPostStatisticsRequest) (*monetizationpb.GetPostStatisticsResponse, error) {
	params, financial, err := h.parsePostStatisticsRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	if !financial && len(params.PostIDs) == 0 {
		return newPostStatisticsResponse(&dto.PostStatisticsPage{}), nil
	}

	result := &dto.PostStatisticsPage{}
	switch params.Sort {
	case dto.PostStatisticsSortDonationsDesc, dto.PostStatisticsSortDonationsAsc:
		result, err = h.monetization.GetPostStatisticsByDonations(ctx, params)
	case dto.PostStatisticsSortSubscribersDesc, dto.PostStatisticsSortSubscribersAsc:
		result, err = h.monetization.GetPostStatisticsBySubscribers(ctx, params)
	default:
		result.Items, err = h.monetization.GetPostStatisticsByIDs(ctx, params)
	}

	if err != nil {
		return nil, h.toStatus(ctx, "get post statistics", err)
	}
	return newPostStatisticsResponse(result), nil
}

func (h *Handler) parsePostStatisticsRequest(ctx context.Context, req *monetizationpb.GetPostStatisticsRequest) (dto.PostStatisticsRequest, bool, error) {
	var params dto.PostStatisticsRequest

	authorID, err := uuid.Parse(req.GetAuthorId())
	if err != nil || authorID == uuid.Nil {
		return params, false, status.Error(codes.InvalidArgument, "invalid author_id")
	}
	if req.GetFrom().CheckValid() != nil || req.GetTo().CheckValid() != nil || !req.GetFrom().AsTime().Before(req.GetTo().AsTime()) {
		return params, false, status.Error(codes.InvalidArgument, "invalid statistics interval")
	}

	params = dto.PostStatisticsRequest{
		AuthorID: authorID,
		From:     req.GetFrom().AsTime(),
		To:       req.GetTo().AsTime(),
		Sort:     req.GetSortBy(),
		PostIDs:  make([]uuid.UUID, 0, len(req.GetPostIds())),
	}
	if params.Sort == "" {
		params.Sort = dto.PostStatisticsSortDonationsDesc
	}

	financial := false
	switch params.Sort {
	case dto.PostStatisticsSortDonationsDesc, dto.PostStatisticsSortDonationsAsc,
		dto.PostStatisticsSortSubscribersDesc, dto.PostStatisticsSortSubscribersAsc:
		financial = true
	case dto.PostStatisticsSortNew, dto.PostStatisticsSortOld,
		dto.PostStatisticsSortViewsDesc, dto.PostStatisticsSortViewsAsc,
		dto.PostStatisticsSortLikesDesc, dto.PostStatisticsSortLikesAsc:
	default:
		return params, false, status.Error(codes.InvalidArgument, "invalid sort")
	}

	if after := req.GetAfter(); financial && after != nil {
		postID, err := uuid.Parse(after.PostId)
		if err != nil || postID == uuid.Nil || after.Value < 0 {
			return params, false, status.Error(codes.InvalidArgument, "invalid post statistics cursor")
		}
		params.After = &dto.PostStatisticsCursor{PostID: postID, Value: after.Value}
	}

	seen := make(map[uuid.UUID]struct{}, len(req.GetPostIds()))
	for _, raw := range req.GetPostIds() {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			h.logger.WarnContext(ctx, "monetization grpc warn: get post statistics: invalid post_id",
				slog.String("author_id", req.AuthorId),
				slog.String("raw_post_id", raw),
			)
			continue
		}
		if _, exists := seen[id]; !exists {
			params.PostIDs = append(params.PostIDs, id)
			seen[id] = struct{}{}
		}
	}
	return params, financial, nil
}

func (h *Handler) RegisterAuthorPost(ctx context.Context, req *monetizationpb.RegisterAuthorPostRequest) (*emptypb.Empty, error) {
	authorID, err := uuid.Parse(req.GetAuthorId())
	if err != nil || authorID == uuid.Nil {
		return nil, status.Error(codes.InvalidArgument, "invalid author_id")
	}
	postID, err := uuid.Parse(req.GetPostId())
	if err != nil || postID == uuid.Nil {
		return nil, status.Error(codes.InvalidArgument, "invalid post_id")
	}
	if err := h.monetization.RegisterAuthorPost(ctx, authorID, postID); err != nil {
		return nil, h.toStatus(ctx, "register author post", err)
	}
	return &emptypb.Empty{}, nil
}
