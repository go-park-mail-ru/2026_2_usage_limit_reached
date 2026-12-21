package contentclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Config struct {
	Address string        `mapstructure:"address"`
	Timeout time.Duration `mapstructure:"timeout"`
}

func DefaultConfig() Config {
	return Config{Address: "localhost:50053", Timeout: time.Second}
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Address) == "" || c.Timeout <= 0 {
		return errors.New("content client: address and positive timeout are required")
	}
	return nil
}

type Client struct {
	client  contentpb.ContentServiceClient
	timeout time.Duration
	logger  *slog.Logger
}

func New(conn grpc.ClientConnInterface, timeout time.Duration, logger *slog.Logger) *Client {
	return &Client{
		client:  contentpb.NewContentServiceClient(conn),
		timeout: timeout,
		logger:  logger,
	}
}

func (c *Client) GetNotificationPosts(ctx context.Context, viewer uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*contentcontract.NotificationPost, error) {
	result := make(map[uuid.UUID]*contentcontract.NotificationPost, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	
	raw := make([]string, 0, len(ids))
	for _, id := range ids {
		raw = append(raw, id.String())
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.client.GetNotificationPosts(ctx, &contentpb.GetNotificationPostsRequest{ViewerId: viewer.String(), PostIds: raw})
	if err != nil {
		return nil, c.wrapRPCError("get notification posts", err)
	}

	if resp == nil {
		return nil, fmt.Errorf("%w: empty get notification posts response", contentcontract.ErrInvalidResponse)
	}

	for _, post := range resp.GetPosts() {
		if post == nil {
			if c.logger != nil {
				c.logger.WarnContext(ctx, "content client: nil post in get notification posts response")
			}
			continue
		}
		id, err := uuid.Parse(post.GetId())
		if err != nil || id == uuid.Nil {
			if c.logger != nil {
				c.logger.WarnContext(ctx, "content client: invalid post id", "post_id", post.GetId())
			}
			return nil, fmt.Errorf("%w: invalid post id %q", contentcontract.ErrInvalidResponse, post.GetId())
		}
		result[id] = &contentcontract.NotificationPost{
			ID:               id,
			Title:            post.GetTitle(),
			Locked:           post.GetLocked(),
			RequiredTierName: post.RequiredTierName,
		}
	}

	return result, nil
}

func (c *Client) wrapRPCError(operation string, err error) error {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return fmt.Errorf("%w: %s: %v", contentcontract.ErrUnavailable, operation, err)
	case codes.InvalidArgument:
		return fmt.Errorf("%w: %s: %v", contentcontract.ErrInvalidRequest, operation, err)
	default:
		return fmt.Errorf("content %s: %w", operation, err)
	}
}
