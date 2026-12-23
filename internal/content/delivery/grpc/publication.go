package grpc

import (
	"context"
	"errors"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"

	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

func (h *Handler) GetPublicationAudience(ctx context.Context, req *contentpb.GetPublicationAudienceRequest) (*contentpb.GetPublicationAudienceResponse, error) {
	eventID, err := uuid.Parse(req.GetEventId())
	limit := int(req.GetLimit())
	if err != nil || eventID == uuid.Nil || limit < 1 || limit > contentcontract.PublicationAudiencePageSize {
		return nil, status.Error(codes.InvalidArgument, "invalid event or page size")
	}

	var after *uuid.UUID
	if raw := req.GetCursor(); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			return nil, status.Error(codes.InvalidArgument, "invalid publication cursor")
		}
		after = &id
	}

	rows, next, err := h.content.GetPublicationAudience(ctx, eventID, after, limit)
	if err != nil {
		return nil, h.publicationError(ctx, "get publication audience", err)
	}

	response := &contentpb.GetPublicationAudienceResponse{Recipients: make([]*contentpb.PublicationRecipient, 0, len(rows))}
	for _, row := range rows {
		response.Recipients = append(response.Recipients, &contentpb.PublicationRecipient{
			RecipientId: row.RecipientID.String(), Accessible: row.AccessibleAtPublication,
		})
	}

	if next != nil {
		response.NextCursor = next.String()
	}

	return response, nil
}

func (h *Handler) CompletePublicationAudience(ctx context.Context, req *contentpb.CompletePublicationAudienceRequest) (*emptypb.Empty, error) {
	eventID, err := uuid.Parse(req.GetEventId())
	if err != nil || eventID == uuid.Nil {
		return nil, status.Error(codes.InvalidArgument, "invalid publication event")
	}

	if err := h.content.CompletePublicationAudience(ctx, eventID); err != nil {
		return nil, h.publicationError(ctx, "complete publication audience", err)
	}

	return &emptypb.Empty{}, nil
}

func (h *Handler) publicationError(ctx context.Context, action string, err error) error {
	if errors.Is(err, contentcontract.ErrAudienceNotFound) {
		return status.Error(codes.NotFound, "publication audience not found")
	}

	h.logError(ctx, action, err)
	return status.Error(codes.Internal, "publication audience request failed")
}
