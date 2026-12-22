package monetizationclient

import (
	"context"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (c *Client) ResolvePublicationAudience(ctx context.Context, params publication.ResolvePublicationAudienceRequest) ([]publication.AudienceRecipient, error) {
	requiredTier := ""
	if params.RequiredTierID != nil {
		requiredTier = params.RequiredTierID.String()
	}

	req := &monetizationpb.ResolvePublicationAudienceRequest{
		AuthorId:       params.AuthorID.String(),
		PublishedAt:    timestamppb.New(params.PublishedAt),
		RequiredTierId: requiredTier,
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	response, err := c.client.ResolvePublicationAudience(ctx, req)
	if err != nil {
		return nil, c.wrapRPCError("resolve publication audience", err)
	}

	recipients := make([]publication.AudienceRecipient, 0, len(response.GetRecipients()))
	for _, row := range response.GetRecipients() {
		id, err := uuid.Parse(row.GetRecipientId())
		if err != nil || id == uuid.Nil {
			if c.invalidRecipientsMetric != nil {
				c.invalidRecipientsMetric.Inc()
			}
			c.logger.WarnContext(ctx, "monetization client: invalid publication recipient id",
				"author_id", params.AuthorID,
				"recipient_id", row.GetRecipientId(),
			)
			continue
		}

		recipients = append(recipients, publication.AudienceRecipient{RecipientID: id, AccessibleAtPublication: row.GetAccessible()})
	}

	return recipients, nil
}
