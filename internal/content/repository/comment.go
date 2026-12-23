package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const commentPostAccessQuery = `
		SELECT p.author_id, CASE WHEN stage.starts_at IS NOT NULL THEN stage.subscription_type_id
		            ELSE pa.subscription_type_id END
		FROM post p
		LEFT JOIN post_access pa ON pa.post_id = p.id
		LEFT JOIN LATERAL (
			SELECT starts_at, subscription_type_id
			FROM post_access_stage
			WHERE post_id = p.id AND starts_at <= statement_timestamp()
			ORDER BY starts_at DESC
			LIMIT 1
		) stage ON TRUE
		WHERE p.id = $1 AND p.status = 'published' AND ` + livePostExpr

func (r *Repository) GetCommentPostAccess(ctx context.Context, postID uuid.UUID) (*models.CommentPostAccess, error) {
	var access models.CommentPostAccess
	err := r.pool.QueryRow(ctx, commentPostAccessQuery, postID).Scan(&access.AuthorID, &access.RequiredTierID)
	if err != nil {
		return nil, mapCommentQueryError(err, "get comment post access", models.ErrPostNotFound)
	}

	return &access, nil
}

func (r *Repository) CreateComment(ctx context.Context, comment models.Comment, access models.CommentPostAccess) (*models.Comment, error) {
	const lockParent = `
		SELECT user_id, deleted_at IS NOT NULL FROM comments
		WHERE id = $1 AND post_id = $2 FOR SHARE`

	const insertComment = `
		INSERT INTO comments (post_id, user_id, parent_id, text)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at, updated_at`

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockCommentPostAccess(ctx, tx, comment.PostID, access); err != nil {
			return err
		}

		var parentAuthorID uuid.UUID

		if comment.ParentID != nil {
			var deleted bool
			err := tx.QueryRow(ctx, lockParent, *comment.ParentID, comment.PostID).Scan(&parentAuthorID, &deleted)
			if err != nil {
				return mapCommentQueryError(err, "lock comment parent", models.ErrCommentParentMissing)
			}

			if deleted {
				return models.ErrCommentParentDeleted
			}
		}

		if err := tx.QueryRow(ctx, insertComment, comment.PostID, comment.UserID, comment.ParentID, comment.Text).
			Scan(&comment.ID, &comment.CreatedAt, &comment.UpdatedAt); err != nil {
			return fmt.Errorf("insert comment: %w", err)
		}

		if comment.ParentID != nil {
			_, err := r.outbox.Enqueue(ctx, tx, outbox.EventToEnqueue{
				Type:       contentcontract.CommentRepliedType,
				OccurredAt: comment.CreatedAt,
				Payload: contentcontract.CommentReplied{
					PostID:          comment.PostID,
					CommentID:       comment.ID,
					CommentAuthorID: comment.UserID,
					ParentAuthorID:  parentAuthorID,
				},
			})

			return err
		}

		_, err := r.outbox.Enqueue(ctx, tx, outbox.EventToEnqueue{
			Type:       contentcontract.CommentCreatedType,
			OccurredAt: comment.CreatedAt,
			Payload: contentcontract.CommentCreated{
				PostID:          comment.PostID,
				CommentID:       comment.ID,
				PostAuthorID:    access.AuthorID,
				CommentAuthorID: comment.UserID,
			},
		})

		return err
	})

	if err != nil {
		return nil, err
	}

	return &comment, nil
}

func (r *Repository) GetNewComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, access models.CommentPostAccess) (*models.CommentList, error) {
	const cursorCondition = `AND ($2::timestamptz IS NULL OR (candidate.created_at, candidate.id) < ($2, $3::uuid))`
	return r.getTimedComments(ctx, params, cursor, cursorCondition, "candidate.created_at DESC, candidate.id DESC", access)
}

func (r *Repository) GetOldComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, access models.CommentPostAccess) (*models.CommentList, error) {
	const cursorCondition = `AND ($2::timestamptz IS NULL OR (candidate.created_at, candidate.id) > ($2, $3::uuid))`
	return r.getTimedComments(ctx, params, cursor, cursorCondition, "candidate.created_at ASC, candidate.id ASC", access)
}

func (r *Repository) getTimedComments(ctx context.Context, params dto.CommentListParams, cursor *dto.TimedCommentsCursor, cursorCondition, order string, access models.CommentPostAccess) (*models.CommentList, error) {
	var (
		createdAt *time.Time
		id        *uuid.UUID
	)
	if cursor != nil {
		createdAt = &cursor.CreatedAt
		id = &cursor.ID
	}

	args := []any{params.PostID, createdAt, id, params.Limit, params.ViewerID}
	query := buildRootCommentsQuery(cursorCondition, order)

	return r.getComments(ctx, params, query, args, access)
}

func (r *Repository) GetPopularComments(ctx context.Context, params dto.CommentListParams, cursor *dto.PopularCommentsCursor, access models.CommentPostAccess) (*models.CommentList, error) {
	cursorCondition := `AND ($2::timestamptz IS NULL OR (` + visibleCommentLikes("candidate") + `, candidate.created_at, candidate.id)
		< ($6::bigint, $2, $3::uuid))`
	order := visibleCommentLikes("candidate") + ` DESC, candidate.created_at DESC, candidate.id DESC`

	var (
		createdAt *time.Time
		id        *uuid.UUID
		likes     *int64
	)
	if cursor != nil {
		createdAt = &cursor.CreatedAt
		id = &cursor.ID
		likes = cursor.LikesCount
	}

	args := []any{params.PostID, createdAt, id, params.Limit, params.ViewerID, likes}
	query := buildRootCommentsQuery(cursorCondition, order)

	return r.getComments(ctx, params, query, args, access)
}

const (
	commentSortNew     = "new"
	commentSortOld     = "old"
	commentSortPopular = "popular"
)

func (r *Repository) GetNewCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, access models.CommentPostAccess) (*models.CommentList, error) {
	return r.getCommentReplies(ctx, params, cursor, commentSortNew, access)
}

func (r *Repository) GetOldCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, access models.CommentPostAccess) (*models.CommentList, error) {
	return r.getCommentReplies(ctx, params, cursor, commentSortOld, access)
}

func (r *Repository) GetPopularCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, access models.CommentPostAccess) (*models.CommentList, error) {
	return r.getCommentReplies(ctx, params, cursor, commentSortPopular, access)
}

func (r *Repository) getCommentReplies(ctx context.Context, params dto.CommentListParams, cursor *dto.CommentBranchCursor, sort string, access models.CommentPostAccess) (*models.CommentList, error) {
	if params.ParentID == nil || *params.ParentID == uuid.Nil {
		return nil, fmt.Errorf("comment branch root is required: %w", models.ErrCommentParentMissing)
	}

	var cursorPath *string
	if cursor != nil {
		cursorPath = &cursor.Path
	}

	args := []any{params.PostID, *params.ParentID, cursorPath, params.Limit, params.ViewerID}
	query := buildCommentBranchQuery(sort)

	return r.getCommentBranch(ctx, params, query, args, access)
}

func visibleCommentLikes(alias string) string {
	return `CASE WHEN ` + alias + `.deleted_at IS NULL THEN ` + alias + `.likes_count ELSE 0 END`
}

func visibleComment(alias string) string {
	return `(` + alias + `.deleted_at IS NULL OR EXISTS (
	WITH RECURSIVE descendants AS (
		SELECT child.id, child.deleted_at, ARRAY[` + alias + `.id, child.id] AS visited
		FROM comments child
		WHERE child.post_id = ` + alias + `.post_id AND child.parent_id = ` + alias + `.id
		UNION ALL
		SELECT next.id, next.deleted_at, d.visited || next.id
		FROM descendants d
		CROSS JOIN LATERAL (
			SELECT child.id, child.deleted_at
			FROM comments child
			WHERE child.post_id = ` + alias + `.post_id AND child.parent_id = d.id
				AND NOT child.id = ANY(d.visited)
			OFFSET 0
		) next
		WHERE d.deleted_at IS NOT NULL
	)
	SELECT 1 FROM descendants WHERE deleted_at IS NULL
))`
}

func reverseCommentDigits(expr string) string {
	return `translate(` + expr + `, '0123456789', '9876543210')`
}

func reverseCommentUUID(expr string) string {
	return `translate(` + expr + `, '0123456789abcdef', 'fedcba9876543210')`
}

func commentBranchToken(alias, sort string) string {
	createdAt := `to_char(` + alias + `.created_at AT TIME ZONE 'UTC', 'YYYYMMDDHH24MISSUS')`
	id := `lower(` + alias + `.id::text)`

	switch sort {
	case commentSortOld:
		return `(` + createdAt + ` || '-' || ` + id + `)`
	case commentSortPopular:
		likes := `lpad((` + visibleCommentLikes(alias) + `)::text, 20, '0')`
		return `(` + reverseCommentDigits(likes) + ` || '-' || ` + reverseCommentDigits(createdAt) + ` || '-' || ` + reverseCommentUUID(id) + `)`
	default:
		return `(` + reverseCommentDigits(createdAt) + ` || '-' || ` + reverseCommentUUID(id) + `)`
	}
}

func buildRootCommentsQuery(cursorCondition, order string) string {
	return `
		WITH RECURSIVE page AS MATERIALIZED (
			SELECT candidate.id, candidate.post_id, candidate.user_id, candidate.parent_id, candidate.text,
				candidate.created_at, candidate.updated_at, candidate.deleted_at, candidate.likes_count,
				row_number() OVER (ORDER BY ` + order + `) AS rn
			FROM comments candidate
			WHERE candidate.post_id = $1 AND candidate.parent_id IS NULL
				AND ` + visibleComment("candidate") + ` ` + cursorCondition + `
			ORDER BY ` + order + `
			LIMIT ($4::integer + 1)
		),
		thread_descendants AS (
			SELECT page.id AS root_id, child.id, child.deleted_at,
				ARRAY[page.id, child.id] AS visited
			FROM page
			JOIN comments child ON child.post_id = $1 AND child.parent_id = page.id
			WHERE page.rn <= $4::integer
			UNION ALL
			SELECT d.root_id, child.id, child.deleted_at,
				d.visited || child.id
			FROM thread_descendants d
			JOIN comments child ON child.post_id = $1 AND child.parent_id = d.id
			WHERE NOT child.id = ANY(d.visited)
		),
		thread_replies AS (
			SELECT root_id, count(*) FILTER (WHERE deleted_at IS NULL) AS thread_replies_count
			FROM thread_descendants
			GROUP BY root_id
		)
		SELECT candidate.id, candidate.post_id, candidate.user_id, candidate.parent_id,
			CASE WHEN candidate.deleted_at IS NULL THEN candidate.text ELSE '' END,
			candidate.created_at, candidate.updated_at, candidate.deleted_at IS NOT NULL,
			` + visibleCommentLikes("candidate") + `,
			candidate.deleted_at IS NULL AND EXISTS (
				SELECT 1 FROM comment_likes cl WHERE cl.comment_id = candidate.id AND cl.user_id = $5::uuid
			),
			CASE WHEN candidate.rn <= $4 THEN (
				SELECT count(*)
				FROM comments reply
				WHERE reply.post_id = candidate.post_id AND reply.parent_id = candidate.id
					AND ` + visibleComment("reply") + `
			) ELSE 0 END,
			COALESCE(thread_replies.thread_replies_count, 0)
		FROM page candidate
		LEFT JOIN thread_replies ON thread_replies.root_id = candidate.id
		ORDER BY ` + order
}

func buildCommentBranchQuery(sort string) string {
	return `
		WITH RECURSIVE branch AS (
			SELECT c.id, c.post_id, c.user_id, c.parent_id, c.text,
				c.created_at, c.updated_at, c.deleted_at, c.likes_count,
				(` + commentBranchToken("c", sort) + ` || ',') COLLATE "C" AS path,
				ARRAY[$2::uuid, c.id] AS visited
			FROM comments c
			WHERE c.post_id = $1 AND c.parent_id = $2::uuid
			UNION ALL
			SELECT child.id, child.post_id, child.user_id, child.parent_id, child.text,
				child.created_at, child.updated_at, child.deleted_at, child.likes_count,
				(b.path || ` + commentBranchToken("child", sort) + ` || ',') COLLATE "C",
				b.visited || child.id
			FROM branch b
			JOIN comments child ON child.post_id = b.post_id AND child.parent_id = b.id
			WHERE NOT child.id = ANY(b.visited)
		),
		visible_branch AS (
			SELECT id, parent_id FROM branch WHERE deleted_at IS NULL
			UNION
			SELECT parent.id, parent.parent_id
			FROM visible_branch
			JOIN branch parent ON parent.id = visible_branch.parent_id
		),
		page AS MATERIALIZED (
			SELECT b.id, b.post_id, b.user_id, b.parent_id, b.text,
				b.created_at, b.updated_at, b.deleted_at, b.likes_count, b.path,
				row_number() OVER (ORDER BY b.path COLLATE "C") AS rn
			FROM branch b
			JOIN visible_branch v ON v.id = b.id
			WHERE ($3::text IS NULL OR (b.path COLLATE "C") > ($3::text COLLATE "C"))
			ORDER BY b.path COLLATE "C"
			LIMIT ($4::integer + 1)
		),
		reply_counts AS (
			SELECT child.parent_id, count(*) AS replies_count
			FROM branch child
			JOIN visible_branch v ON v.id = child.id
			GROUP BY child.parent_id
		)
		SELECT candidate.id, candidate.post_id, candidate.user_id, candidate.parent_id,
			CASE WHEN candidate.deleted_at IS NULL THEN candidate.text ELSE '' END,
			candidate.created_at, candidate.updated_at, candidate.deleted_at IS NOT NULL,
			` + visibleCommentLikes("candidate") + `,
			candidate.deleted_at IS NULL AND EXISTS (
				SELECT 1 FROM comment_likes cl WHERE cl.comment_id = candidate.id AND cl.user_id = $5::uuid
			),
			CASE WHEN candidate.rn <= $4 THEN COALESCE(reply_counts.replies_count, 0) ELSE 0 END,
			candidate.path
		FROM page candidate
		LEFT JOIN reply_counts ON reply_counts.parent_id = candidate.id
		ORDER BY candidate.path COLLATE "C"`
}

func (r *Repository) getComments(ctx context.Context, params dto.CommentListParams, query string, args []any, access models.CommentPostAccess) (*models.CommentList, error) {
	list := &models.CommentList{Items: make([]*models.CommentListItem, 0)}
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := checkCommentPostAccess(ctx, tx, params.PostID, access); err != nil {
			return err
		}

		const count = `SELECT count(*) FROM comments WHERE post_id = $1 AND deleted_at IS NULL`
		var total int64
		if err := tx.QueryRow(ctx, count, params.PostID).Scan(&total); err != nil {
			return fmt.Errorf("count comments: %w", err)
		}
		list.TotalCount = &total

		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("query comments: %w", err)
		}

		defer rows.Close()

		for rows.Next() {
			var (
				item               models.CommentListItem
				threadRepliesCount int64
			)
			if err := rows.Scan(&item.ID, &item.PostID, &item.UserID, &item.ParentID, &item.Text,
				&item.CreatedAt, &item.UpdatedAt, &item.Deleted, &item.LikesCount, &item.LikedByMe,
				&item.RepliesCount, &threadRepliesCount); err != nil {
				return fmt.Errorf("scan comment: %w", err)
			}
			item.ThreadRepliesCount = &threadRepliesCount

			list.Items = append(list.Items, &item)
		}

		return rows.Err()
	})

	if err != nil {
		return nil, err
	}

	return list, nil
}

func (r *Repository) getCommentBranch(ctx context.Context, params dto.CommentListParams, query string, args []any, access models.CommentPostAccess) (*models.CommentList, error) {
	list := &models.CommentList{Items: make([]*models.CommentListItem, 0)}
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := checkCommentPostAccess(ctx, tx, params.PostID, access); err != nil {
			return err
		}

		var exists bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM comments WHERE id = $1 AND post_id = $2)`, *params.ParentID, params.PostID).Scan(&exists)
		if err != nil {
			return fmt.Errorf("find comment parent: %w", err)
		}

		if !exists {
			return models.ErrCommentParentMissing
		}

		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("query comment branch: %w", err)
		}

		defer rows.Close()

		for rows.Next() {
			var item models.CommentListItem
			if err := rows.Scan(&item.ID, &item.PostID, &item.UserID, &item.ParentID, &item.Text,
				&item.CreatedAt, &item.UpdatedAt, &item.Deleted, &item.LikesCount, &item.LikedByMe,
				&item.RepliesCount, &item.BranchPath); err != nil {
				return fmt.Errorf("scan comment branch: %w", err)
			}

			list.Items = append(list.Items, &item)
		}

		return rows.Err()
	})

	if err != nil {
		return nil, err
	}

	return list, nil
}

func checkCommentPostAccess(ctx context.Context, tx pgx.Tx, postID uuid.UUID, access models.CommentPostAccess) error {
	var current models.CommentPostAccess
	err := tx.QueryRow(ctx, commentPostAccessQuery, postID).Scan(&current.AuthorID, &current.RequiredTierID)
	if err != nil {
		return mapCommentQueryError(err, "read comment post access", models.ErrPostNotFound)
	}

	if !current.Equal(access) {
		return models.ErrCommentAccessChanged
	}

	return nil
}

func lockCommentPostAccess(ctx context.Context, tx pgx.Tx, postID uuid.UUID, access models.CommentPostAccess) error {
	var found int
	err := tx.QueryRow(ctx, `SELECT 1 FROM post WHERE id = $1 FOR SHARE`, postID).Scan(&found)
	if err != nil {
		return mapCommentQueryError(err, "lock comment post", models.ErrPostNotFound)
	}

	var current models.CommentPostAccess
	err = tx.QueryRow(ctx, commentPostAccessQuery, postID).Scan(&current.AuthorID, &current.RequiredTierID)
	if err != nil {
		return mapCommentQueryError(err, "read comment post access", models.ErrCommentAccessChanged)
	}

	if !current.Equal(access) {
		return models.ErrCommentAccessChanged
	}

	return nil
}

func (r *Repository) GetEditableCommentPostID(ctx context.Context, commentID, userID uuid.UUID) (uuid.UUID, error) {
	const query = `SELECT post_id, deleted_at IS NOT NULL FROM comments WHERE id = $1 AND user_id = $2`

	var postID uuid.UUID
	var deleted bool
	err := r.pool.QueryRow(ctx, query, commentID, userID).Scan(&postID, &deleted)
	if err != nil {
		return uuid.Nil, mapCommentQueryError(err, "get editable comment", models.ErrCommentNotFound)
	}

	if deleted {
		return uuid.Nil, models.ErrCommentConflict
	}

	return postID, nil
}

func (r *Repository) UpdateComment(ctx context.Context, comment models.Comment, lastUpdatedAt time.Time, access models.CommentPostAccess) (*models.Comment, error) {
	const lockComment = `
		SELECT updated_at, deleted_at IS NOT NULL FROM comments
		WHERE id = $1 AND post_id = $2 AND user_id = $3 FOR NO KEY UPDATE`

	const update = `
		UPDATE comments SET text = $1
		WHERE id = $2
		RETURNING parent_id, created_at, updated_at`

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockCommentPostAccess(ctx, tx, comment.PostID, access); err != nil {
			return err
		}

		var deleted bool
		err := tx.QueryRow(ctx, lockComment, comment.ID, comment.PostID, comment.UserID).Scan(&comment.UpdatedAt, &deleted)
		if err != nil {
			return mapCommentQueryError(err, "lock comment", models.ErrCommentNotFound)
		}

		if deleted || !comment.UpdatedAt.Equal(lastUpdatedAt) {
			return models.ErrCommentConflict
		}

		if err := tx.QueryRow(ctx, update, comment.Text, comment.ID).
			Scan(&comment.ParentID, &comment.CreatedAt, &comment.UpdatedAt); err != nil {
			return fmt.Errorf("update comment: %w", err)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return &comment, nil
}

func (r *Repository) DeleteComment(ctx context.Context, commentID, userID uuid.UUID) error {
	const update = `UPDATE comments SET deleted_at = now()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`

	tag, err := r.pool.Exec(ctx, update, commentID, userID)
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}

	if tag.RowsAffected() != 0 {
		return nil
	}

	const exists = `SELECT EXISTS (SELECT 1 FROM comments WHERE id = $1 AND user_id = $2)`
	var owned bool
	if err := r.pool.QueryRow(ctx, exists, commentID, userID).Scan(&owned); err != nil {
		return fmt.Errorf("find deleted comment: %w", err)
	}

	if !owned {
		return models.ErrCommentNotFound
	}

	return nil
}

func (r *Repository) GetCommentPostID(ctx context.Context, commentID uuid.UUID) (uuid.UUID, error) {
	const query = `SELECT post_id FROM comments WHERE id = $1 AND deleted_at IS NULL`

	var postID uuid.UUID
	err := r.pool.QueryRow(ctx, query, commentID).Scan(&postID)
	if err != nil {
		return uuid.Nil, mapCommentQueryError(err, "get comment post id", models.ErrCommentNotFound)
	}

	return postID, nil
}

func (r *Repository) LikeComment(ctx context.Context, commentID, postID, userID uuid.UUID, access models.CommentPostAccess) (int64, error) {
	const (
		lockComment = `
			SELECT user_id FROM comments
			WHERE id = $1 AND post_id = $2 AND deleted_at IS NULL FOR NO KEY UPDATE`

		insertLike = `
			INSERT INTO comment_likes (comment_id, user_id, created_at)
			VALUES ($1, $2, statement_timestamp())
			ON CONFLICT (comment_id, user_id) DO NOTHING
			RETURNING id, created_at`

		insertFact = `
			INSERT INTO comment_like_notification_fact (comment_id, user_id, like_id)
			VALUES ($1, $2, $3) ON CONFLICT (comment_id, user_id) DO NOTHING`

		getCount = `SELECT likes_count FROM comments WHERE id = $1`
	)

	var count int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockCommentPostAccess(ctx, tx, postID, access); err != nil {
			return err
		}

		var authorID uuid.UUID
		err := tx.QueryRow(ctx, lockComment, commentID, postID).Scan(&authorID)
		if err != nil {
			return mapCommentQueryError(err, "lock comment for reaction", models.ErrCommentNotFound)
		}

		var (
			likeID     uuid.UUID
			occurredAt time.Time
		)
		err = tx.QueryRow(ctx, insertLike, commentID, userID).Scan(&likeID, &occurredAt)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return fmt.Errorf("insert comment like: %w", err)
		case userID != authorID:
			fact, err := tx.Exec(ctx, insertFact, commentID, userID, likeID)
			if err != nil {
				return fmt.Errorf("insert comment like notification fact: %w", err)
			}

			if fact.RowsAffected() == 1 {
				payload := contentcontract.CommentLiked{
					LikeID: likeID, PostID: postID, CommentID: commentID,
					CommentAuthorID: authorID, LikerID: userID,
				}
				if err := r.enqueueLikeEvent(ctx, tx, occurredAt, payload); err != nil {
					return err
				}
			}
		}

		if err := tx.QueryRow(ctx, getCount, commentID).Scan(&count); err != nil {
			return fmt.Errorf("get comment likes count: %w", err)
		}

		return nil
	})

	return count, err
}

func (r *Repository) DeleteCommentLike(ctx context.Context, commentID, userID uuid.UUID) (int64, error) {
	const (
		lockComment = `
			SELECT post_id, user_id FROM comments
			WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`

		deleteLike = `
			WITH removed AS (
				DELETE FROM comment_likes
				WHERE comment_id = $1 AND user_id = $2
				RETURNING id
			)
			SELECT removed.id, statement_timestamp()
			FROM removed
			JOIN comment_like_notification_fact f
			  ON f.comment_id = $1 AND f.user_id = $2 AND f.like_id = removed.id`

		getCount = `SELECT likes_count FROM comments WHERE id = $1`
	)

	var count int64
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		payload := contentcontract.CommentUnliked{CommentID: commentID, LikerID: userID}
		err := tx.QueryRow(ctx, lockComment, commentID).Scan(&payload.PostID, &payload.CommentAuthorID)
		if err != nil {
			return mapCommentQueryError(err, "lock comment for reaction", models.ErrCommentNotFound)
		}

		likeID, occurredAt, err := deleteNotifiedLike(ctx, tx, deleteLike, commentID, userID)
		if err != nil {
			return fmt.Errorf("delete comment like: %w", err)
		}
		if likeID != uuid.Nil {
			payload.LikeID = likeID
			if err := r.enqueueLikeEvent(ctx, tx, occurredAt, payload); err != nil {
				return err
			}
		}

		if err := tx.QueryRow(ctx, getCount, commentID).Scan(&count); err != nil {
			return fmt.Errorf("get comment likes count: %w", err)
		}

		return nil
	})

	if err != nil {
		return 0, err
	}

	return count, nil
}

func mapCommentQueryError(err error, op string, noRows error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return noRows
	}

	return fmt.Errorf("%s: %w", op, err)
}

func (r *Repository) GetCommentContext(ctx context.Context, params dto.CommentContextParams, access models.CommentPostAccess) (*models.CommentContext, error) {
	query := `
        WITH RECURSIVE ancestors AS (
            SELECT id, parent_id, 0 AS distance
            FROM comments
            WHERE id = $2 AND post_id = $1 AND deleted_at IS NULL
            UNION ALL
            SELECT parent.id, parent.parent_id, child.distance + 1
            FROM ancestors child
            JOIN comments parent ON parent.id = child.parent_id AND parent.post_id = $1
        ), chain AS (
            SELECT *, max(distance) OVER () AS depth FROM ancestors
        ), thread_root AS (
            SELECT id FROM ancestors ORDER BY distance DESC LIMIT 1
        ), thread_descendants AS (
            SELECT thread_root.id AS root_id, child.id, child.deleted_at,
                ARRAY[thread_root.id, child.id] AS visited
            FROM thread_root
            JOIN comments child ON child.post_id = $1 AND child.parent_id = thread_root.id
            UNION ALL
            SELECT d.root_id, child.id, child.deleted_at,
                d.visited || child.id
            FROM thread_descendants d
            JOIN comments child ON child.post_id = $1 AND child.parent_id = d.id
            WHERE NOT child.id = ANY(d.visited)
        ), thread_replies AS (
            SELECT root_id, count(*) FILTER (WHERE deleted_at IS NULL) AS thread_replies_count
            FROM thread_descendants
            GROUP BY root_id
        )
        SELECT candidate.id, candidate.post_id, candidate.user_id, candidate.parent_id,
            CASE WHEN candidate.deleted_at IS NULL THEN candidate.text ELSE '' END,
            candidate.created_at, candidate.updated_at, candidate.deleted_at IS NOT NULL,
            ` + visibleCommentLikes("candidate") + `,
            candidate.deleted_at IS NULL AND EXISTS (
                SELECT 1 FROM comment_likes cl WHERE cl.comment_id = candidate.id AND cl.user_id = $3::uuid
            ),
            (SELECT count(*) FROM comments reply
                WHERE reply.post_id = candidate.post_id AND reply.parent_id = candidate.id
                    AND ` + visibleComment("reply") + `),
            chain.depth,
            CASE WHEN chain.distance = chain.depth
                THEN COALESCE(thread_replies.thread_replies_count, 0) END
        FROM chain
        JOIN comments candidate ON candidate.id = chain.id
        LEFT JOIN thread_replies ON thread_replies.root_id = candidate.id
        WHERE chain.distance <= $4 OR chain.distance = chain.depth
        ORDER BY chain.distance DESC`

	result := &models.CommentContext{Items: make([]*models.CommentListItem, 0)}
	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := checkCommentPostAccess(ctx, tx, params.PostID, access); err != nil {
			return err
		}

		rows, err := tx.Query(ctx, query, params.PostID, params.CommentID, params.ViewerID, params.AncestorsLimit)
		if err != nil {
			return fmt.Errorf("query comment context: %w", err)
		}

		defer rows.Close()

		for rows.Next() {
			var (
				item               models.CommentListItem
				threadRepliesCount *int64
			)
			if err := rows.Scan(&item.ID, &item.PostID, &item.UserID, &item.ParentID, &item.Text,
				&item.CreatedAt, &item.UpdatedAt, &item.Deleted, &item.LikesCount, &item.LikedByMe,
				&item.RepliesCount, &result.Depth, &threadRepliesCount); err != nil {
				return fmt.Errorf("scan comment context: %w", err)
			}

			item.ThreadRepliesCount = threadRepliesCount
			result.Items = append(result.Items, &item)
		}

		if err := rows.Err(); err != nil {
			return fmt.Errorf("read comment context: %w", err)
		}

		if len(result.Items) == 0 {
			return models.ErrCommentNotFound
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return result, nil
}
