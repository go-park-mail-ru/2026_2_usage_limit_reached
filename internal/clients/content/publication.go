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

func (c *Client) GetPublicationAudience(ctx context.Context, eventID uuid.UUID) ([]publication.AudienceRecipient, error) {
	var (
		recipients []publication.AudienceRecipient
		cursor     string
	)

	for {
		rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
		response, err := c.client.GetPublicationAudience(rpcCtx, &contentpb.GetPublicationAudienceRequest{
			EventId: eventID.String(), Cursor: cursor, Limit: contentcontract.PublicationAudiencePageSize,
		})
		cancel()

		if status.Code(err) == codes.NotFound {
			return nil, contentcontract.ErrAudienceNotFound
		}
		if err != nil {
			return nil, c.wrapRPCError("get publication audience", err)
		}

		for _, row := range response.GetRecipients() {
			id, err := uuid.Parse(row.GetRecipientId())
			if err != nil || id == uuid.Nil {
				return nil, fmt.Errorf("invalid publication recipient %q", row.GetRecipientId())
			}

			recipients = append(recipients, publication.AudienceRecipient{RecipientID: id, AccessibleAtPublication: row.GetAccessible()})
		}

		next := response.GetNextCursor()
		if next == "" {
			return recipients, nil
		}
		if next <= cursor {
			return nil, fmt.Errorf("publication audience cursor did not advance")
		}
		
		cursor = next
	}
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
