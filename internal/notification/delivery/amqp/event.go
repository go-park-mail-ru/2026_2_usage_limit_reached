package amqp

import (
	"encoding/json"
	"fmt"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/events"
	monetizationcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
)

func decodeEvent(body []byte) (*dto.EventInput, error) {
	var message events.Message
	if err := json.Unmarshal(body, &message); err != nil {
		return nil, fmt.Errorf("decode event message: %w", err)
	}

	var payload dto.EventPayload

	switch message.Type {
	case contentcontract.PostPublishedType:
		payload = new(contentcontract.PostPublished)
	case contentcontract.CommentCreatedType:
		payload = new(contentcontract.CommentCreated)
	case contentcontract.CommentRepliedType:
		payload = new(contentcontract.CommentReplied)
	case contentcontract.PostLikedType:
		payload = new(contentcontract.PostLiked)
	case contentcontract.CommentLikedType:
		payload = new(contentcontract.CommentLiked)
	case contentcontract.PostUnlikedType:
		payload = new(contentcontract.PostUnliked)
	case contentcontract.CommentUnlikedType:
		payload = new(contentcontract.CommentUnliked)
	case monetizationcontract.SubscriberJoinedType:
		payload = new(monetizationcontract.SubscriberJoined)
	case monetizationcontract.DonationReceivedType:
		payload = new(monetizationcontract.DonationReceived)
	default:
		return nil, fmt.Errorf("unsupported event type %q", message.Type)
	}

	if err := json.Unmarshal(message.Payload, payload); err != nil {
		return nil, fmt.Errorf("decode %s payload: %w", message.Type, err)
	}

	return &dto.EventInput{
		ID:         message.EventID,
		Source:     message.Source,
		OccurredAt: message.OccurredAt,
		Payload:    payload,
	}, nil
}
