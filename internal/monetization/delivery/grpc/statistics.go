package grpc

import (
	"context"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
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
