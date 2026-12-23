package handlers

import (
	"net/url"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/google/uuid"
)

var NotificationCursor = cursor.Codec[dto.FeedCursor]{
	Kind: "notifications",
	Valid: func(c *dto.FeedCursor) bool {
		return c.RecipientID != uuid.Nil && c.ID != uuid.Nil && !c.CreatedAt.IsZero() &&
			(c.Status == "all" || c.Status == "unread")
	},
}

func parseFeedRequest(params url.Values, recipientID uuid.UUID) (dto.FeedRequest, error) {
	req := dto.FeedRequest{RecipientID: recipientID, Status: "all"}
	if values, ok := params["status"]; ok {
		if len(values) != 1 || (values[0] != "all" && values[0] != "unread") {
			return dto.FeedRequest{}, usecase.ErrInvalidFilter
		}
		req.Status = values[0]
	}
	category, err := parseCategory(params)
	if err != nil {
		return dto.FeedRequest{}, err
	}
	req.Category = category
	if values, ok := params["cursor"]; ok {
		if len(values) != 1 || values[0] == "" {
			return dto.FeedRequest{}, usecase.ErrInvalidCursor
		}
		cur, err := NotificationCursor.Decode(values[0])
		if err != nil || cur == nil || cur.RecipientID != recipientID ||
			cur.Status != req.Status || cur.Category != req.Category {
			return dto.FeedRequest{}, usecase.ErrInvalidCursor
		}
		req.Cursor = cur
	}
	return req, nil
}

func parseCategory(params url.Values) (string, error) {
	if values, ok := params["category"]; ok {
		if len(values) != 1 {
			return "", usecase.ErrInvalidFilter
		}
		switch values[0] {
		case "posts", "comments", "likes", "subscriptions", "donations":
			return values[0], nil
		default:
			return "", usecase.ErrInvalidFilter
		}
	}
	return "", nil
}
