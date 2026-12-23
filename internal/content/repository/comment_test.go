package repository

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestCreateCommentOutbox(t *testing.T) {
	id, parent, parentAuthorID := uuid.New(), uuid.New(), uuid.New()

	for _, tc := range []struct {
		name      string
		parent    *uuid.UUID
		outboxErr error
	}{
		{name: "root"},
		{name: "reply", parent: &parent},
		{name: "rollback on outbox failure", outboxErr: errTechnical},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, pool := newRepository(t)
			comment := models.Comment{PostID: postID, UserID: postUserID, ParentID: tc.parent, Text: "hello"}

			pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
			pool.ExpectQuery("SELECT 1 FROM post").WithArgs(postID).
				WillReturnRows(pgxmock.NewRows([]string{"found"}).AddRow(1))
			pool.ExpectQuery("SELECT p.author_id").WithArgs(postID).
				WillReturnRows(pgxmock.NewRows([]string{"author_id", "tier"}).AddRow(postAuthorID, nil))

			if tc.parent != nil {
				pool.ExpectQuery("SELECT user_id, deleted_at").WithArgs(parent, postID).
					WillReturnRows(pgxmock.NewRows([]string{"user_id", "deleted"}).AddRow(parentAuthorID, false))
			}

			pool.ExpectQuery("INSERT INTO comments").WithArgs(postID, postUserID, tc.parent, comment.Text).
				WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(id, postTime, postTime))

			eventType := contentcontract.CommentCreatedType
			payload := fmt.Sprintf(`{"post_id":"%s","comment_id":"%s","post_author_id":"%s","comment_author_id":"%s"}`, postID, id, postAuthorID, postUserID)
			if tc.parent != nil {
				eventType = contentcontract.CommentRepliedType
				payload = fmt.Sprintf(`{"post_id":"%s","comment_id":"%s","parent_author_id":"%s","comment_author_id":"%s"}`, postID, id, parentAuthorID, postUserID)
			}

			matchPayload := pgxmock.ArgumentFunc(func(value any) bool {
				body, ok := value.(json.RawMessage)
				require.True(t, ok)
				require.JSONEq(t, payload, string(body))

				return true
			})

			insert := pool.ExpectExec(`INSERT INTO "content_event_outbox"`).WithArgs(pgxmock.AnyArg(), eventType, postTime, matchPayload)
			if tc.outboxErr != nil {
				insert.WillReturnError(tc.outboxErr)
			} else {
				insert.WillReturnResult(pgxmock.NewResult("INSERT", 1))
			}

			if tc.outboxErr != nil {
				testutils.ExpectTxRolledBack(pool)
			} else {
				testutils.ExpectTxCommitted(pool)
			}

			got, err := repo.CreateComment(t.Context(), comment, models.CommentPostAccess{AuthorID: postAuthorID})
			if tc.outboxErr != nil {
				require.ErrorIs(t, err, tc.outboxErr)
				require.Nil(t, got)

				return
			}

			require.NoError(t, err)
			require.Equal(t, id, got.ID)
		})
	}
}

func TestRepository_GetCommentContext_ThreadRepliesCount(t *testing.T) {
	t.Parallel()

	rootID, replyID := uuid.New(), uuid.New()
	threadCount := int64(2)
	access := models.CommentPostAccess{AuthorID: postAuthorID}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	pool.ExpectQuery(testutils.SQLInOrder("SELECT p.author_id", "FROM post p", "WHERE p.id = $1")).
		WithArgs(postID).
		WillReturnRows(pgxmock.NewRows([]string{"author_id", "subscription_type_id"}).AddRow(postAuthorID, nil))

	rows := pgxmock.NewRows([]string{
		"id", "post_id", "user_id", "parent_id", "text", "created_at", "updated_at",
		"deleted", "likes_count", "liked_by_me", "replies_count", "depth", "thread_replies_count",
	}).
		AddRow(rootID, postID, postAuthorID, nil, "root", postTime, postTime,
			false, int64(1), false, int64(1), 1, &threadCount).
		AddRow(replyID, postID, postUserID, &rootID, "reply", postTime, postTime,
			false, int64(0), true, int64(0), 1, nil)

	pool.ExpectQuery(testutils.SQLInOrder(
		"WITH RECURSIVE ancestors",
		"thread_replies AS",
		"thread_replies_count",
		"CASE WHEN chain.distance = chain.depth",
		"LEFT JOIN thread_replies",
	)).
		WithArgs(postID, replyID, &postUserID, 50).
		WillReturnRows(rows)
	testutils.ExpectTxCommitted(pool)

	got, err := repo.GetCommentContext(t.Context(), dto.CommentContextParams{
		PostID:         postID,
		CommentID:      replyID,
		ViewerID:       &postUserID,
		AncestorsLimit: 50,
	}, access)

	require.NoError(t, err)
	require.Len(t, got.Items, 2)
	require.Equal(t, 1, got.Depth)
	require.NotNil(t, got.Items[0].ThreadRepliesCount)
	require.Equal(t, threadCount, *got.Items[0].ThreadRepliesCount)
	require.Nil(t, got.Items[1].ThreadRepliesCount)
}
