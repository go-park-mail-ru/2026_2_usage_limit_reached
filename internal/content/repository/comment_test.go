package repository

import (
	"encoding/json"
	"fmt"
	"testing"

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
		{name: "rollback on outbox failure", outboxErr: technicalErr},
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
