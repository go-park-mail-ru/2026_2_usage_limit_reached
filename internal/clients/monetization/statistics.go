package monetizationclient

import (
	"context"
	"fmt"

	contracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (c *Client) GetPostStatistics(ctx context.Context, params contracts.PostStatisticsRequest) (*contracts.PostStatisticsPage, error) {
	req := &monetizationpb.GetPostStatisticsRequest{
		AuthorId: params.AuthorID.String(),
		From:     timestamppb.New(params.From),
		To:       timestamppb.New(params.To),
		SortBy:   params.Sort,
	}
	for _, id := range params.PostIDs {
		req.PostIds = append(req.PostIds, id.String())
	}
	if params.After != nil {
		req.After = &monetizationpb.PostStatisticsCursor{PostId: params.After.PostID.String(), Value: params.After.Value}
	}

	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.client.GetPostStatistics(rpcCtx, req)
	if err != nil {
		return nil, c.wrapRPCError("get post statistics", err)
	}

	page := &contracts.PostStatisticsPage{
		Items:   make([]contracts.PostStatistics, 0, len(resp.GetItems())),
		HasMore: resp.GetHasMore(),
	}
	for _, item := range resp.GetItems() {
		id, err := uuid.Parse(item.GetPostId())
		if err != nil {
			return nil, fmt.Errorf("parse post statistics ID: %w", err)
		}
		page.Items = append(page.Items, contracts.PostStatistics{
			PostID:              id,
			DonationsMinor:      item.DonationsMinor,
			NewSubscribersCount: item.NewSubscribersCount,
		})
	}
	return page, nil
}

func (c *Client) RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error {
	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	_, err := c.client.RegisterAuthorPost(rpcCtx, &monetizationpb.RegisterAuthorPostRequest{
		AuthorId: authorID.String(),
		PostId:   postID.String(),
	})
	if err != nil {
		return c.wrapRPCError("register author post", err)
	}
	return nil
}

func (c *Client) UpdateSubscriberNickname(ctx context.Context, userID uuid.UUID, nickname string) error {
	rpcCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	_, err := c.client.UpdateSubscriberNickname(rpcCtx, &monetizationpb.UpdateSubscriberNicknameRequest{
		UserId:   userID.String(),
		Nickname: nickname,
	})
	if err != nil {
		return c.wrapRPCError("update subscriber nickname", err)
	}
	return nil
}
