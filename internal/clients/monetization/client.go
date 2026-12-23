package monetizationclient

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	contracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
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
	return Config{
		Address: "localhost:50052",
		Timeout: time.Second,
	}
}

func (c Config) Validate() error {
	var errs []error

	if strings.TrimSpace(c.Address) == "" {
		errs = append(errs, errors.New("monetization client: address must not be empty"))
	}
	if c.Timeout <= 0 {
		errs = append(errs, fmt.Errorf(
			"monetization client: timeout must be positive, got %s",
			c.Timeout,
		))
	}

	return errors.Join(errs...)
}

type Counter interface {
	Inc()
}

type Client struct {
	client                  monetizationpb.MonetizationServiceClient
	timeout                 time.Duration
	logger                  *slog.Logger
	invalidRecipientsMetric Counter
}

type Option func(*Client)

func WithInvalidRecipientsMetric(metric Counter) Option {
	return func(c *Client) {
		c.invalidRecipientsMetric = metric
	}
}

func New(conn grpc.ClientConnInterface, timeout time.Duration, logger *slog.Logger, opts ...Option) *Client {
	if logger == nil {
		logger = slog.Default()
	}

	client := &Client{
		client:  monetizationpb.NewMonetizationServiceClient(conn),
		timeout: timeout,
		logger:  logger,
	}
	for _, opt := range opts {
		opt(client)
	}
	return client
}

func (c *Client) CheckAccess(ctx context.Context, viewerID *uuid.UUID, queries []contracts.AccessQuery, includeRestriction bool) (map[uuid.UUID]contracts.AccessDecision, error) {
	decisions := make(map[uuid.UUID]contracts.AccessDecision, len(queries))

	if len(queries) == 0 {
		return decisions, nil
	}

	req := &monetizationpb.CheckAccessRequest{
		IncludeRestriction: includeRestriction,
		Queries:            make([]*monetizationpb.AccessQuery, 0, len(queries)),
	}

	if viewerID != nil {
		id := viewerID.String()
		req.ViewerId = &id
	}

	for _, query := range queries {
		req.Queries = append(req.Queries, &monetizationpb.AccessQuery{
			PostId:         query.PostID.String(),
			AuthorId:       query.AuthorID.String(),
			RequiredTierId: query.RequiredTierID.String(),
		})
	}

	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.CheckAccess(rpcCtx, req)
	if err != nil {
		return nil, c.wrapRPCError("check access", err)
	}

	for _, item := range resp.GetDecisions() {
		postID, err := uuid.Parse(item.GetPostId())
		if err != nil {
			return nil, fmt.Errorf("parse post ID from CheckAccess response: %w", err)
		}

		decision := contracts.AccessDecision{
			Allowed: item.GetAllowed(),
		}

		if item.GetRestriction() != nil {
			restriction, err := parseAccessRestriction(item.GetRestriction())
			if err != nil {
				return nil, fmt.Errorf("parse access restriction for post %s: %w", postID, err)
			}

			decision.Restriction = restriction
		}

		decisions[postID] = decision
	}

	return decisions, nil
}

func parseAccessRestriction(r *monetizationpb.AccessRestriction) (*contracts.AccessRestriction, error) {
	requiredTier, err := parseTierRef(r.GetRequiredTier())
	if err != nil {
		return nil, fmt.Errorf("parse required tier: %w", err)
	}

	result := &contracts.AccessRestriction{
		Reason:                    r.GetReason(),
		RequiredTier:              *requiredTier,
		LowestAvailablePriceMinor: r.GetLowestAvailablePriceMinor(),
		Currency:                  r.GetCurrency(),
	}

	if r.GetCurrentTier() != nil {
		currentTier, err := parseTierRef(r.GetCurrentTier())
		if err != nil {
			return nil, fmt.Errorf("parse current tier: %w", err)
		}

		result.CurrentTier = currentTier
	}

	return result, nil
}

func parseTierRef(t *monetizationpb.TierRef) (*contracts.SubscriptionTierReference, error) {
	if t == nil {
		return nil, fmt.Errorf("tier reference is nil")
	}

	id, err := uuid.Parse(t.GetId())
	if err != nil {
		return nil, fmt.Errorf("parse tier ID: %w", err)
	}

	return &contracts.SubscriptionTierReference{
		ID:     id,
		Name:   t.GetName(),
		Status: t.GetStatus(),
	}, nil
}

func (c *Client) ValidateTiers(ctx context.Context, authorID uuid.UUID, tierIDs []uuid.UUID) ([]contracts.TierValidation, error) {
	if len(tierIDs) == 0 {
		return []contracts.TierValidation{}, nil
	}

	req := &monetizationpb.ValidateTiersRequest{
		AuthorId: authorID.String(),
		TierIds:  make([]string, 0, len(tierIDs)),
	}

	for _, id := range tierIDs {
		req.TierIds = append(req.TierIds, id.String())
	}

	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.ValidateTiers(rpcCtx, req)
	if err != nil {
		return nil, c.wrapRPCError("validate tiers", err)
	}

	result := make([]contracts.TierValidation, 0, len(resp.GetTiers()))

	for _, item := range resp.GetTiers() {
		tierID, err := uuid.Parse(item.GetTierId())
		if err != nil {
			return nil, fmt.Errorf("parse tier ID from ValidateTiers response: %w", err)
		}

		result = append(result, contracts.TierValidation{
			TierID:          tierID,
			BelongsToAuthor: item.GetBelongsToAuthor(),
			Status:          item.GetStatus(),
		})
	}

	return result, nil
}

func (c *Client) ListAccessibleTiers(ctx context.Context, viewerID *uuid.UUID) ([]uuid.UUID, error) {
	if viewerID == nil {
		return []uuid.UUID{}, nil
	}

	req := &monetizationpb.ListAccessibleTiersRequest{ViewerId: viewerID.String()}

	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.ListAccessibleTiers(rpcCtx, req)
	if err != nil {
		return nil, c.wrapRPCError("list accessible tiers", err)
	}

	result := make([]uuid.UUID, 0, len(resp.GetTierIds()))
	for _, raw := range resp.GetTierIds() {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("parse tier ID from ListAccessibleTiers response: %w", err)
		}
		result = append(result, id)
	}

	return result, nil
}

func (c *Client) wrapRPCError(operation string, err error) error {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return fmt.Errorf(
			"%w: %s: %v",
			contracts.ErrUnavailable,
			operation,
			err,
		)
	case codes.InvalidArgument:
		return fmt.Errorf(
			"%w: %s: %v",
			contracts.ErrInvalidRequest,
			operation,
			err,
		)
	default:
		return fmt.Errorf("monetization %s: %w", operation, err)
	}
}
