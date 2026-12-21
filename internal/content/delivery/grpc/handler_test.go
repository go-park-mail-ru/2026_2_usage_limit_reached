package grpc

import (
	"context"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type testContent struct {
	ContentUsecase
	viewer uuid.UUID
	ids    []uuid.UUID
}

func (c *testContent) GetNotificationPosts(_ context.Context, viewer uuid.UUID, ids []uuid.UUID) ([]*dto.NotificationPost, error) {
	c.viewer = viewer
	c.ids = ids
	tier := "Silver"
	return []*dto.NotificationPost{{ID: ids[0], Title: "Post", Locked: true, RequiredTierName: &tier}}, nil
}

func TestGetNotificationPosts(t *testing.T) {
	viewer := uuid.New()
	post := uuid.New()
	content := &testContent{}
	handler := NewHandler(content, nil)
	result, err := handler.GetNotificationPosts(t.Context(), &contentpb.GetNotificationPostsRequest{
		ViewerId: viewer.String(),
		PostIds:  []string{post.String()},
	})
	require.NoError(t, err)
	require.Equal(t, viewer, content.viewer)
	require.Equal(t, []uuid.UUID{post}, content.ids)
	require.Equal(t, "Post", result.Posts[0].Title)
	require.True(t, result.Posts[0].Locked)
	require.Equal(t, "Silver", result.Posts[0].GetRequiredTierName())

	_, err = handler.GetNotificationPosts(t.Context(), &contentpb.GetNotificationPostsRequest{ViewerId: "invalid"})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
}
