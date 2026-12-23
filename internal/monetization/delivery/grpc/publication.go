package grpc

import (
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (h *Handler) ResolvePublicationAudience(req *monetizationpb.ResolvePublicationAudienceRequest, stream monetizationpb.MonetizationService_ResolvePublicationAudienceServer) error {
	ctx := stream.Context()
	authorID, err := uuid.Parse(req.GetAuthorId())
	publishedAt := req.GetPublishedAt()
	if err != nil || publishedAt.CheckValid() != nil {
		return status.Error(codes.InvalidArgument, "invalid publication author or time")
	}

	var requiredTierID *uuid.UUID
	if raw := req.GetRequiredTierId(); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return status.Error(codes.InvalidArgument, "invalid required tier")
		}
		requiredTierID = &id
	}

	err = h.monetization.ResolvePublicationAudience(ctx, authorID, publishedAt.AsTime(), requiredTierID, func(audience []publication.AudienceRecipient) error {
		response := &monetizationpb.ResolvePublicationAudienceResponse{
			Recipients: make([]*monetizationpb.PublicationRecipient, 0, len(audience)),
		}
		for _, recipient := range audience {
			response.Recipients = append(response.Recipients, &monetizationpb.PublicationRecipient{
				RecipientId: recipient.RecipientID.String(),
				Accessible:  recipient.AccessibleAtPublication,
			})
		}
		return stream.Send(response)
	})
	if err != nil {
		return h.toStatus(ctx, "resolve publication audience", err)
	}
	return nil
}
