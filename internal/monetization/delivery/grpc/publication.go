package grpc

import (
	"context"

	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const maxPublicationAudienceResponseSize = 4 << 20

func (h *Handler) ResolvePublicationAudience(ctx context.Context, req *monetizationpb.ResolvePublicationAudienceRequest) (*monetizationpb.ResolvePublicationAudienceResponse, error) {
	authorID, err := uuid.Parse(req.GetAuthorId())
	publishedAt := req.GetPublishedAt()
	if err != nil || publishedAt.CheckValid() != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid publication author or time")
	}

	var requiredTierID *uuid.UUID
	if raw := req.GetRequiredTierId(); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid required tier")
		}
		requiredTierID = &id
	}

	audience, err := h.monetization.ResolvePublicationAudience(ctx, authorID, publishedAt.AsTime(), requiredTierID)
	if err != nil {
		return nil, h.toStatus(ctx, "resolve publication audience", err)
	}

	response := &monetizationpb.ResolvePublicationAudienceResponse{
		Recipients: make([]*monetizationpb.PublicationRecipient, 0, len(audience)),
	}
	for _, recipient := range audience {
		response.Recipients = append(response.Recipients, &monetizationpb.PublicationRecipient{
			RecipientId: recipient.RecipientID.String(),
			Accessible:  recipient.AccessibleAtPublication,
		})
	}

	if proto.Size(response) > maxPublicationAudienceResponseSize {
		return nil, status.Error(codes.ResourceExhausted, "publication audience exceeds gRPC response limit")
	}

	return response, nil
}
