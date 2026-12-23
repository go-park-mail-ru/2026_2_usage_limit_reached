package dto

import (
	"encoding/json"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/stretchr/testify/require"
)

func TestCommentItem_ThreadRepliesCountJSON(t *testing.T) {
	t.Parallel()

	count := int64(0)
	rootBytes, err := json.Marshal(ToCommentItem(&models.CommentListItem{ThreadRepliesCount: &count}, nil))
	require.NoError(t, err)

	var root map[string]any
	require.NoError(t, json.Unmarshal(rootBytes, &root))
	require.Contains(t, root, "thread_replies_count")
	require.Equal(t, float64(0), root["thread_replies_count"])

	branchBytes, err := json.Marshal(ToCommentItem(&models.CommentListItem{}, nil))
	require.NoError(t, err)

	var branch map[string]any
	require.NoError(t, json.Unmarshal(branchBytes, &branch))
	require.NotContains(t, branch, "thread_replies_count")
}
