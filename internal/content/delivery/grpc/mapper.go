package grpc

import (
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
)

func newGetNotificationPostsResponse(posts []*dto.NotificationPost) *contentpb.GetNotificationPostsResponse {
	resp := &contentpb.GetNotificationPostsResponse{Posts: make([]*contentpb.NotificationPost, 0, len(posts))}
	for _, post := range posts {
		if post == nil {
			continue
		}
		resp.Posts = append(resp.Posts, &contentpb.NotificationPost{
			Id:               post.ID.String(),
			Title:            post.Title,
			Locked:           post.Locked,
			RequiredTierName: post.RequiredTierName,
		})
	}

	return resp
}
