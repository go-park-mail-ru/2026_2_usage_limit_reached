package amqp

import (
	"encoding/json"
	"fmt"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/events"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
)

func decodeEvent(body []byte) (*dto.EventInput, error) {
	var message events.Message
	if err := json.Unmarshal(body, &message); err != nil {
		return nil, fmt.Errorf("decode event message: %w", err)
	}

	input := &dto.EventInput{
		ID:         message.EventID,
		Source:     message.Source,
		Type:       message.Type,
		OccurredAt: message.OccurredAt,
	}

	switch message.Type {
	case contentcontract.CommentCreatedType:
		var payload contentcontract.CommentCreated
		if err := json.Unmarshal(message.Payload, &payload); err != nil {
			return nil, fmt.Errorf("decode comment_created payload: %w", err)
		}

		input.PostID = payload.PostID
		input.CommentID = &payload.CommentID
		input.RecipientID = payload.PostAuthorID
		input.ActorID = payload.CommentAuthorID
	case contentcontract.CommentRepliedType:
		var payload contentcontract.CommentReplied
		if err := json.Unmarshal(message.Payload, &payload); err != nil {
			return nil, fmt.Errorf("decode comment_replied payload: %w", err)
		}

		input.PostID = payload.PostID
		input.CommentID = &payload.CommentID
		input.RecipientID = payload.ParentAuthorID
		input.ActorID = payload.CommentAuthorID
	case contentcontract.PostLikedType:
		var payload contentcontract.PostLiked
		if err := json.Unmarshal(message.Payload, &payload); err != nil {
			return nil, fmt.Errorf("decode post_liked payload: %w", err)
		}

		input.PostID = payload.PostID
		input.RecipientID = payload.PostAuthorID
		input.ActorID = payload.LikerID
	default:
		return nil, fmt.Errorf("unsupported event type %q", message.Type)
	}

	return input, nil
}
