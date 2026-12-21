package monetizationclient

import (
	"context"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (c *Client) ResolvePublicationAudience(ctx context.Context, authorID uuid.UUID, publishedAt time.Time, requiredTierID *uuid.UUID) ([]publication.AudienceRecipient, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req := &monetizationpb.ResolvePublicationAudienceRequest{
		AuthorId:    authorID.String(),
		PublishedAt: timestamppb.New(publishedAt),
	}
	if requiredTierID != nil {
		req.RequiredTierId = requiredTierID.String()
	}

	response, err := c.client.ResolvePublicationAudience(ctx, req)
	if err != nil {
		return nil, c.wrapRPCError("resolve publication audience", err)
	}

	recipients := make([]publication.AudienceRecipient, 0, len(response.GetRecipients()))
	for _, row := range response.GetRecipients() {
		id, err := uuid.Parse(row.GetRecipientId())
		if err != nil || id == uuid.Nil {
			return nil, fmt.Errorf("invalid publication recipient %q", row.GetRecipientId())
		}

		recipients = append(recipients, publication.AudienceRecipient{RecipientID: id, AccessibleAtPublication: row.GetAccessible()})
	}

	return recipients, nil
}
