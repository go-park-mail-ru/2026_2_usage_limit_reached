package contentclient

import (
	"context"
	"fmt"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (c *Client) GetPublicationAudience(ctx context.Context, eventID uuid.UUID, cursor string) ([]publication.AudienceRecipient, string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	response, err := c.client.GetPublicationAudience(ctx, &contentpb.GetPublicationAudienceRequest{
		EventId: eventID.String(), Cursor: cursor, Limit: contentcontract.PublicationAudiencePageSize,
	})
	if status.Code(err) == codes.NotFound {
		return nil, "", contentcontract.ErrAudienceNotFound
	}
	if err != nil {
		return nil, "", c.wrapRPCError("get publication audience", err)
	}

	if response == nil || len(response.GetRecipients()) > contentcontract.PublicationAudiencePageSize {
		return nil, "", fmt.Errorf("invalid publication audience page")
	}

	recipients := make([]publication.AudienceRecipient, 0, len(response.GetRecipients()))
	previousRecipientID := cursor
	for _, row := range response.GetRecipients() {
		id, err := uuid.Parse(row.GetRecipientId())
		if err != nil || id == uuid.Nil || id.String() <= previousRecipientID {
			return nil, "", fmt.Errorf("invalid publication recipient %q", row.GetRecipientId())
		}

		previousRecipientID = id.String()
		recipients = append(recipients, publication.AudienceRecipient{RecipientID: id, AccessibleAtPublication: row.GetAccessible()})
	}

	nextCursor := response.GetNextCursor()
	if nextCursor != "" {
		id, err := uuid.Parse(nextCursor)
		if err != nil || id == uuid.Nil || id.String() != nextCursor {
			return nil, "", fmt.Errorf("invalid publication audience cursor")
		}

		if nextCursor <= cursor {
			return nil, "", fmt.Errorf("publication audience cursor did not advance")
		}
		
		if len(recipients) == 0 || recipients[len(recipients)-1].RecipientID != id {
			return nil, "", fmt.Errorf("publication audience cursor does not match last recipient")
		}
	}

	return recipients, nextCursor, nil
}

func (c *Client) CompletePublicationAudience(ctx context.Context, eventID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	_, err := c.client.CompletePublicationAudience(ctx, &contentpb.CompletePublicationAudienceRequest{EventId: eventID.String()})
	if err != nil {
		return c.wrapRPCError("complete publication audience", err)
	}

	return nil
}
