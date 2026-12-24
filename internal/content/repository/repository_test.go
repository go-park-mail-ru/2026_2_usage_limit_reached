package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

const pageLimit = 21

var (
	postUserID       = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	postAuthorID     = uuid.MustParse("00000000-0000-4000-8000-000000000002")
	postID           = uuid.MustParse("00000000-0000-4000-8000-000000000101")
	lockedPostID     = uuid.MustParse("00000000-0000-4000-8000-000000000102")
	likeCreatedAt    = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	postTime         = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	postCreatedAt    = time.Date(2026, time.September, 1, 11, 0, 0, 0, time.UTC)
	anonymous        = (*uuid.UUID)(nil)
	noCover          = (*uuid.UUID)(nil)
	noPublicationEnd = (*time.Time)(nil)
	previewCoverID   = uuid.MustParse("00000000-0000-4000-8000-000000000303")
	errTechnical     = errors.New("post storage unavailable")
	likeTxOptions    = pgx.TxOptions{IsoLevel: pgx.ReadCommitted}

	createPostQuery             = testutils.SQLInOrder("INSERT INTO post (author_id, title, body, search_text, status, published_at, publication_ends_at, cover_media_id)", "RETURNING id")
	getPostQuery                = testutils.SQLInOrder("FROM post p", "WHERE p.id = $2", "p.author_id = $1", "p.status = 'published'", "p.publication_ends_at IS NULL")
	updatePostQuery             = testutils.SQLInOrder("UPDATE post SET", "search_text = $5", "cover_media_id = CASE WHEN $8", "publication_ends_at = $10", "END = $7")
	coverMediaQuery             = testutils.SQLInOrder("SELECT media_type FROM media WHERE id = $1 AND author_id = $2")
	deletePostAccessQuery       = testutils.SQLInOrder("DELETE FROM post_access WHERE post_id = $1")
	deletePostAccessStagesQuery = testutils.SQLInOrder("DELETE FROM post_access_stage WHERE post_id = $1")
	postVersionQuery            = testutils.SQLInOrder("SELECT author_id, updated_at FROM post WHERE id = $1")
	deletePostQuery             = testutils.SQLInOrder("UPDATE post SET status = 'archived' WHERE id = $1 AND author_id = $2")
	availablePostQuery          = testutils.SQLInOrder("SELECT p.author_id", "LEFT JOIN post_access pa", "active_stage", "WHERE p.id = $2", "AND p.status = 'published'", "p.publication_ends_at IS NULL", "ANY($3::uuid[])", "FOR NO KEY UPDATE OF p")
	insertLikeQuery             = testutils.SQLInOrder("INSERT INTO post_like (post_id, user_id, created_at)", "ON CONFLICT (post_id, user_id) DO NOTHING", "RETURNING id, created_at")
	insertNotifyQuery           = testutils.SQLInOrder(`INSERT INTO "content_event_outbox"`)
	likesCountQuery             = testutils.SQLInOrder("SELECT likes_count FROM post WHERE id = $1")
	deleteLikeQuery             = testutils.SQLInOrder("DELETE FROM post_like WHERE post_id = $1 AND user_id = $2")

	postColumns         = []string{"id", "author_id", "title", "body", "status", "published_at", "likes_count", "created_at", "updated_at", "locked", "liked_by_me", "cover_media_id"}
	previewColumns      = []string{"id", "author_id", "title", "body_preview", "published_at", "likes_count", "locked", "liked_by_me", "cover_media_id", "comments_count"}
	postVersionColumns  = []string{"author_id", "updated_at"}
	authorIDColumn      = []string{"author_id"}
	likeCreatedAtColumn = []string{"id", "created_at"}
	likesCountColumn    = []string{"likes_count"}
	createdPostIDColumn = []string{"id"}
	mediaIDColumn       = []string{"id"}
	mediaTypeColumn     = []string{"media_type"}
	countColumn         = []string{"count"}
	mediaKeyColumn      = []string{"media_key"}
	attachmentColumns   = []string{"id", "media_type", "mime_type", "filename", "size_bytes"}
	mediaColumns        = []string{"id", "author_id", "media_type", "mime_type", "media_key", "filename", "size_bytes"}

	postTxOptions = pgx.TxOptions{IsoLevel: pgx.ReadCommitted}

	countOwnedMediaMatch   = testutils.SQLInOrder("SELECT count(DISTINCT id) FROM media", "AND author_id = $2")
	insertPostBlockMatch   = testutils.SQLInOrder("INSERT INTO post_block (post_id, media_id, position)", "FROM unnest($2::uuid[]) WITH ORDINALITY")
	selectPostMediaQuery   = testutils.SQLInOrder("SELECT DISTINCT media_id FROM post_block WHERE post_id = $1")
	deletePostBlocksQuery  = testutils.SQLInOrder("DELETE FROM post_block WHERE post_id = $1")
	deleteDetachedQuery    = testutils.SQLInOrder("DELETE FROM media m", "NOT EXISTS (SELECT 1 FROM post_block pb", "RETURNING m.media_key")
	postAttachmentsMatch   = testutils.SQLInOrder("FROM post_block pb", "JOIN media m ON m.id = pb.media_id", "ORDER BY pb.position")
	createMediaQuery       = testutils.SQLInOrder("INSERT INTO media (author_id, media_type, mime_type, media_key, filename, size_bytes)", "RETURNING id")
	countPendingMediaQuery = testutils.SQLInOrder("SELECT count(*)", "FROM media m", "NOT EXISTS (SELECT 1 FROM post_block pb")
	getMediaQuery          = testutils.SQLInOrder("SELECT m.id, m.author_id, m.media_type", "m.media_key", "m.author_id = $2", "p.publication_ends_at IS NULL")
	coverAccessQuery       = testutils.SQLInOrder("FROM media m", "p.cover_media_id = m.id", "AND p.status = 'published'")
)

func previews() []*dto.PostPreview {
	return []*dto.PostPreview{
		{
			ID:                   postID,
			Author:               dto.AuthorResponse{ID: postAuthorID},
			Title:                "Мой первый пост",
			BodyPreview:          "Текст поста",
			PublishedOrUpdatedAt: &postTime,
			LikesCount:           12,
			CommentsCount:        3,
			LikedByUser:          true,
			CoverMediaID:         &previewCoverID,
		},
		{
			ID:                   lockedPostID,
			Author:               dto.AuthorResponse{ID: postAuthorID},
			Title:                "Пост для подписчиков",
			PublishedOrUpdatedAt: &postTime,
			Locked:               true,
		},
	}
}

type listMethod struct {
	name  string
	query string
	args  []any
	call  func(r *Repository) ([]*dto.PostPreview, error)
}

func listMethods() []listMethod {
	var methods []listMethod

	methods = append(methods, timed("GetMyNewPosts",
		testutils.SQLInOrder("p.author_id = $1", "AND p.status = 'published'", "p.publication_ends_at IS NULL",
			"(p.published_at, p.id) < ($2::timestamptz, $3::uuid)",
			"ORDER BY p.published_at DESC, p.id DESC", "LIMIT $4"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error) {
			return r.GetMyNewPosts
		})...)

	methods = append(methods, timed("GetMyOldPosts",
		testutils.SQLInOrder("p.author_id = $1", "AND p.status = 'published'", "p.publication_ends_at IS NULL",
			"(p.published_at, p.id) > ($2::timestamptz, $3::uuid)",
			"ORDER BY p.published_at, p.id", "LIMIT $4"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error) {
			return r.GetMyOldPosts
		})...)

	methods = append(methods, timed("GetMyNewDrafts",
		testutils.SQLInOrder("p.updated_at", "p.author_id = $1", "p.status = 'draft'",
			"(p.updated_at, p.id) < ($2::timestamptz, $3::uuid)",
			"ORDER BY p.updated_at DESC, p.id DESC", "LIMIT $4"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error) {
			return r.GetMyNewDrafts
		})...)

	methods = append(methods, timed("GetMyOldDrafts",
		testutils.SQLInOrder("p.updated_at", "p.author_id = $1", "p.status = 'draft'",
			"(p.updated_at, p.id) > ($2::timestamptz, $3::uuid)",
			"ORDER BY p.updated_at, p.id", "LIMIT $4"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error) {
			return r.GetMyOldDrafts
		})...)

	methods = append(methods, timedWithTiers("GetNewPosts",
		testutils.SQLInOrder("WITH page AS", "LEFT JOIN post_access pa", "active_stage", "WHERE p.status = 'published'",
			"p.publication_ends_at IS NULL",
			"(p.published_at, p.id) < ($2::timestamptz, $3::uuid)", "ORDER BY p.published_at DESC, p.id DESC", "LIMIT $5",
			"CASE WHEN p.locked THEN '' ELSE p.body END", "ORDER BY p.published_at DESC, p.id DESC"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error) {
			return func(ctx context.Context, u *uuid.UUID, c *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
				return r.GetNewPosts(ctx, u, c, limit, dto.FeedFilters{})
			}
		})...)

	methods = append(methods, timedWithTiers("GetOldPosts",
		testutils.SQLInOrder("WITH page AS", "LEFT JOIN post_access pa", "active_stage", "WHERE p.status = 'published'",
			"p.publication_ends_at IS NULL",
			"(p.published_at, p.id) > ($2::timestamptz, $3::uuid)", "ORDER BY p.published_at, p.id", "LIMIT $5",
			"CASE WHEN p.locked THEN '' ELSE p.body END", "ORDER BY p.published_at, p.id"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error) {
			return func(ctx context.Context, u *uuid.UUID, c *dto.TimedPostsCursor, limit int) ([]*dto.PostPreview, error) {
				return r.GetOldPosts(ctx, u, c, limit, dto.FeedFilters{})
			}
		})...)

	methods = append(methods, popular("GetMyPopularPosts",
		testutils.SQLInOrder("p.author_id = $1", "AND p.status = 'published'", "p.publication_ends_at IS NULL",
			"(p.likes_count, p.published_at, p.id) < ($2::bigint, $3::timestamptz, $4::uuid)",
			"ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC", "LIMIT $5"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.PopularPostsCursor, int) ([]*dto.PostPreview, error) {
			return r.GetMyPopularPosts
		})...)

	methods = append(methods, popularWithTiers("GetPopularPosts",
		testutils.SQLInOrder("WITH page AS", "LEFT JOIN post_access pa", "active_stage", "WHERE p.status = 'published'",
			"p.publication_ends_at IS NULL",
			"(p.likes_count, p.published_at, p.id) < ($2::bigint, $3::timestamptz, $4::uuid)",
			"ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC", "LIMIT $6",
			"CASE WHEN p.locked THEN '' ELSE p.body END",
			"ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC"),
		func(r *Repository) func(context.Context, *uuid.UUID, *dto.PopularPostsCursor, int) ([]*dto.PostPreview, error) {
			return func(ctx context.Context, u *uuid.UUID, c *dto.PopularPostsCursor, limit int) ([]*dto.PostPreview, error) {
				return r.GetPopularPosts(ctx, u, c, limit, dto.FeedFilters{})
			}
		})...)

	methods = append(methods, userTimed("GetUserNewPosts",
		testutils.SQLInOrder("WITH page AS", "WHERE p.status = 'published'", "AND p.author_id = $2",
			"p.publication_ends_at IS NULL",
			"(p.published_at, p.id) < ($3::timestamptz, $4::uuid)", "ORDER BY p.published_at DESC, p.id DESC", "LIMIT $6",
			"LEFT JOIN post_access pa", "active_stage"),
		func(r *Repository) func(context.Context, *uuid.UUID, uuid.UUID, *dto.TimedPostsCursor, []uuid.UUID, int) ([]*dto.PostPreview, error) {
			return r.GetUserNewPosts
		})...)

	methods = append(methods, userTimed("GetUserOldPosts",
		testutils.SQLInOrder("WITH page AS", "WHERE p.status = 'published'", "AND p.author_id = $2",
			"p.publication_ends_at IS NULL",
			"(p.published_at, p.id) > ($3::timestamptz, $4::uuid)", "ORDER BY p.published_at ASC, p.id ASC", "LIMIT $6",
			"LEFT JOIN post_access pa", "active_stage"),
		func(r *Repository) func(context.Context, *uuid.UUID, uuid.UUID, *dto.TimedPostsCursor, []uuid.UUID, int) ([]*dto.PostPreview, error) {
			return r.GetUserOldPosts
		})...)

	methods = append(methods, userPopular("GetUserPopularPosts",
		testutils.SQLInOrder("WITH page AS", "WHERE p.status = 'published'", "AND p.author_id = $2",
			"p.publication_ends_at IS NULL",
			"(p.likes_count, p.published_at, p.id) < ($3::bigint, $4::timestamptz, $5::uuid)",
			"ORDER BY p.likes_count DESC, p.published_at DESC, p.id DESC", "LIMIT $7", "LEFT JOIN post_access pa", "active_stage"),
		func(r *Repository) func(context.Context, *uuid.UUID, uuid.UUID, *dto.PopularPostsCursor, []uuid.UUID, int) ([]*dto.PostPreview, error) {
			return r.GetUserPopularPosts
		})...)

	return methods
}

func TestRepository_CreatePost_Success(t *testing.T) {
	t.Parallel()

	post := models.Post{Title: "Мой первый пост", Body: "Текст поста", SearchText: "Текст поста", Status: "published"}
	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(createPostQuery).WithArgs(&postUserID, post.Title, post.Body, post.SearchText, post.Status, noPublicationEnd, noCover).
		WillReturnRows(pgxmock.NewRows(createdPostIDColumn).AddRow(postID))
	expectSavedEmptyAccess(pool, postID)
	testutils.ExpectTxCommitted(pool)

	got, err := repo.CreatePost(context.Background(), &postUserID, post)

	require.NoError(t, err)
	require.Equal(t, postID, got)
}

func expectSavedEmptyAccess(pool pgxmock.PgxPoolIface, postID uuid.UUID) {
	pool.ExpectExec(deletePostAccessQuery).WithArgs(postID).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectExec(deletePostAccessStagesQuery).WithArgs(postID).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
}

func TestRepository_CreatePost_WithAttachments(t *testing.T) {
	t.Parallel()

	mediaID := uuid.MustParse("00000000-0000-4000-8000-000000000301")
	post := models.Post{
		Title:       "Мой первый пост",
		Body:        "Текст поста",
		Status:      "draft",
		Attachments: []uuid.UUID{mediaID},
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(createPostQuery).WithArgs(&postUserID, post.Title, post.Body, post.SearchText, post.Status, noPublicationEnd, noCover).
		WillReturnRows(pgxmock.NewRows(createdPostIDColumn).AddRow(postID))
	expectSavedEmptyAccess(pool, postID)
	pool.ExpectQuery(countOwnedMediaMatch).WithArgs([]uuid.UUID{mediaID}, postUserID).
		WillReturnRows(pgxmock.NewRows(countColumn).AddRow(int64(1)))
	pool.ExpectExec(insertPostBlockMatch).WithArgs(postID, []uuid.UUID{mediaID}).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	testutils.ExpectTxCommitted(pool)

	got, err := repo.CreatePost(context.Background(), &postUserID, post)

	require.NoError(t, err)
	require.Equal(t, postID, got)
}

func TestRepository_CreatePost_ForeignMedia(t *testing.T) {
	t.Parallel()

	mediaID := uuid.MustParse("00000000-0000-4000-8000-000000000301")
	post := models.Post{
		Title:       "Мой первый пост",
		Body:        "Текст поста",
		Status:      "draft",
		Attachments: []uuid.UUID{mediaID},
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(createPostQuery).WithArgs(&postUserID, post.Title, post.Body, post.SearchText, post.Status, noPublicationEnd, noCover).
		WillReturnRows(pgxmock.NewRows(createdPostIDColumn).AddRow(postID))
	expectSavedEmptyAccess(pool, postID)
	pool.ExpectQuery(countOwnedMediaMatch).WithArgs([]uuid.UUID{mediaID}, postUserID).
		WillReturnRows(pgxmock.NewRows(countColumn).AddRow(int64(0)))
	testutils.ExpectTxRolledBack(pool)

	got, err := repo.CreatePost(context.Background(), &postUserID, post)

	require.Equal(t, uuid.Nil, got)
	require.ErrorIs(t, err, models.ErrPostValidation)
}

func TestRepository_CreatePost_WithCover(t *testing.T) {
	t.Parallel()

	coverID := uuid.MustParse("00000000-0000-4000-8000-000000000302")
	post := models.Post{
		Title:        "Пост с обложкой",
		Body:         "Текст поста",
		SearchText:   "Текст поста",
		Status:       "published",
		CoverMediaID: &coverID,
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(coverMediaQuery).WithArgs(coverID, postUserID).
		WillReturnRows(pgxmock.NewRows(mediaTypeColumn).AddRow("image"))
	pool.ExpectQuery(createPostQuery).
		WithArgs(&postUserID, post.Title, post.Body, post.SearchText, post.Status, noPublicationEnd, &coverID).
		WillReturnRows(pgxmock.NewRows(createdPostIDColumn).AddRow(postID))
	expectSavedEmptyAccess(pool, postID)
	testutils.ExpectTxCommitted(pool)

	got, err := repo.CreatePost(context.Background(), &postUserID, post)

	require.NoError(t, err)
	require.Equal(t, postID, got)
}

func TestRepository_CreatePost_InvalidCover(t *testing.T) {
	t.Parallel()

	coverID := uuid.MustParse("00000000-0000-4000-8000-000000000302")
	tests := []struct {
		name string
		rows *pgxmock.Rows
	}{
		{name: "foreign or unknown file", rows: pgxmock.NewRows(mediaTypeColumn)},
		{name: "not an image", rows: pgxmock.NewRows(mediaTypeColumn).AddRow("video")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			post := models.Post{
				Title:        "Пост с обложкой",
				Body:         "Текст поста",
				SearchText:   "Текст поста",
				Status:       "draft",
				CoverMediaID: &coverID,
			}

			repo, pool := newRepository(t)
			pool.ExpectBeginTx(postTxOptions)
			pool.ExpectQuery(coverMediaQuery).WithArgs(coverID, postUserID).WillReturnRows(tt.rows)
			testutils.ExpectTxRolledBack(pool)

			got, err := repo.CreatePost(context.Background(), &postUserID, post)

			require.Equal(t, uuid.Nil, got)
			require.ErrorIs(t, err, models.ErrPostValidation)
		})
	}
}

func TestRepository_CreatePost_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dbErr   error
		wantErr error
	}{
		{name: "unknown author", dbErr: testutils.PgError("23503"), wantErr: models.ErrInvalidAuthorID},
		{name: "check constraint", dbErr: testutils.PgError("23514"), wantErr: models.ErrPostValidation},
		{name: "storage failure", dbErr: errTechnical, wantErr: errTechnical},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			post := models.Post{Title: "Мой первый пост", Body: "Текст поста", SearchText: "Текст поста", Status: "draft"}
			repo, pool := newRepository(t)
			pool.ExpectBeginTx(postTxOptions)
			pool.ExpectQuery(createPostQuery).WithArgs(&postUserID, post.Title, post.Body, post.SearchText, post.Status, noPublicationEnd, noCover).WillReturnError(tt.dbErr)
			testutils.ExpectTxRolledBack(pool)

			got, err := repo.CreatePost(context.Background(), &postUserID, post)

			require.Equal(t, uuid.Nil, got)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestRepository_GetPost(t *testing.T) {
	t.Parallel()

	post := &dto.PostInfo{
		ID:          postID,
		Author:      dto.AuthorResponse{ID: postAuthorID},
		Title:       "Мой первый пост",
		Status:      "published",
		PublishedAt: &postTime,
		CreatedAt:   postCreatedAt,
		UpdatedAt:   postTime,
		Locked:      true,
		LikesCount:  3,
		Attachments: []*dto.Attachment{},
	}

	postRow := []any{
		post.ID,
		post.Author.ID,
		post.Title,
		post.Body,
		post.Status,
		post.PublishedAt,
		post.LikesCount,
		post.CreatedAt,
		post.UpdatedAt,
		post.Locked,
		post.LikedByUser,
		post.CoverMediaID,
	}

	coverID := uuid.MustParse("00000000-0000-4000-8000-000000000302")
	postWithCover := *post
	postWithCover.CoverMediaID = &coverID

	coverRow := make([]any, len(postRow))
	copy(coverRow, postRow)
	coverRow[len(coverRow)-1] = &coverID

	tests := []struct {
		name    string
		userID  *uuid.UUID
		rows    *pgxmock.Rows
		dbErr   error
		want    *dto.PostInfo
		wantErr error
	}{
		{name: "authorized viewer", userID: &postUserID, rows: pgxmock.NewRows(postColumns).AddRow(postRow...), want: post},
		{name: "anonymous viewer", userID: anonymous, rows: pgxmock.NewRows(postColumns).AddRow(postRow...), want: post},
		{name: "post with cover", userID: anonymous, rows: pgxmock.NewRows(postColumns).AddRow(coverRow...), want: &postWithCover},
		{name: "hidden or unknown post", userID: &postUserID, dbErr: pgx.ErrNoRows, wantErr: models.ErrPostNotFound},
		{name: "storage failure", userID: &postUserID, dbErr: errTechnical, wantErr: errTechnical},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo, pool := newRepository(t)
			query := pool.ExpectQuery(getPostQuery).WithArgs(tt.userID, postID, ([]uuid.UUID)(nil))
			if tt.rows != nil {
				query.WillReturnRows(tt.rows)
			} else {
				query.WillReturnError(tt.dbErr)
			}

			got, err := repo.GetPost(context.Background(), tt.userID, nil, postID)

			if tt.wantErr != nil {
				require.Nil(t, got)
				require.ErrorIs(t, err, tt.wantErr)
				if tt.wantErr != models.ErrPostNotFound {
					require.False(t, errors.Is(err, models.ErrPostNotFound))
				}

				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestRepository_GetNewPosts_AccessibleOnly(t *testing.T) {
	t.Parallel()

	repo, pool := newRepository(t)
	pool.ExpectQuery(testutils.SQLInOrder(
		"WITH page AS",
		"CASE WHEN active_stage.starts_at IS NOT NULL",
		"THEN active_stage.subscription_type_id",
		"ELSE pa.subscription_type_id END IS NULL",
		"SELECT pas.starts_at, pas.subscription_type_id",
		"ANY($4::uuid[])",
		"ORDER BY p.published_at DESC, p.id DESC",
	)).WithArgs(&postUserID, noTime, noID, ([]uuid.UUID)(nil), pageLimit).
		WillReturnRows(previewRows([]*dto.PostPreview{}))

	got, err := repo.GetNewPosts(context.Background(), &postUserID, nil, pageLimit, dto.FeedFilters{AccessibleOnly: true})

	require.NoError(t, err)
	require.Empty(t, got)
}

func TestVisibleExprHandlesAnonymousViewer(t *testing.T) {
	t.Parallel()

	expr := visibleExpr(1, 3)

	require.Contains(t, expr, "COALESCE(p.author_id = $1, false)")
	require.Contains(t, expr, activeTierExpr+" IS NULL")
	require.Contains(t, expr, "COALESCE("+activeTierExpr+" = ANY($3::uuid[]), false)")
}

func TestRepository_ListPosts_Success(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		posts []*dto.PostPreview
	}{
		{name: "open and locked posts", posts: previews()},
		{name: "empty page", posts: []*dto.PostPreview{}},
	}
	for _, m := range listMethods() {
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				repo, pool := newRepository(t)
				pool.ExpectQuery(m.query).WithArgs(m.args...).WillReturnRows(previewRows(tt.posts))

				got, err := m.call(repo)

				require.NoError(t, err)
				require.Equal(t, tt.posts, got)
			})
		}
	}
}

func TestRepository_ListPosts_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		expect  func(q *pgxmock.ExpectedQuery)
		wantErr error
	}{
		{
			name:    "query failure",
			expect:  func(q *pgxmock.ExpectedQuery) { q.WillReturnError(errTechnical) },
			wantErr: errTechnical,
		},
		{
			name:    "row iteration failure",
			expect:  func(q *pgxmock.ExpectedQuery) { q.WillReturnRows(previewRows(previews()).RowError(1, errTechnical)) },
			wantErr: errTechnical,
		},
		{
			name:   "unexpected columns",
			expect: func(q *pgxmock.ExpectedQuery) { q.WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(postID)) },
		},
	}
	for _, m := range listMethods() {
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				repo, pool := newRepository(t)
				tt.expect(pool.ExpectQuery(m.query).WithArgs(m.args...))

				got, err := m.call(repo)

				require.Nil(t, got)
				require.Error(t, err)
				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
				}
			})
		}
	}
}

func TestRepository_UpdatePost(t *testing.T) {
	t.Parallel()

	post := models.Post{ID: postID, Title: "Новый заголовок", Body: "Новый текст", SearchText: "Новый текст", Status: "published"}
	updateAttempt := func(pool pgxmock.PgxPoolIface) *pgxmock.ExpectedExec {
		return pool.ExpectExec(updatePostQuery).WithArgs(post.ID, &postUserID, post.Title, post.Body, post.SearchText, post.Status, postTime, post.CoverSet, post.CoverMediaID, noPublicationEnd)
	}
	updated := func(pool pgxmock.PgxPoolIface) {
		updateAttempt(pool).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		expectSavedEmptyAccess(pool, post.ID)
	}
	noPreviousMedia := func(pool pgxmock.PgxPoolIface) {
		pool.ExpectQuery(selectPostMediaQuery).WithArgs(post.ID).WillReturnRows(pgxmock.NewRows(mediaIDColumn))
		pool.ExpectExec(deletePostBlocksQuery).WithArgs(post.ID).WillReturnResult(pgxmock.NewResult("DELETE", 0))
	}
	notUpdated := func(pool pgxmock.PgxPoolIface) {
		updateAttempt(pool).WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	}
	currentVersion := func(pool pgxmock.PgxPoolIface, authorID uuid.UUID, updatedAt time.Time) {
		notUpdated(pool)
		pool.ExpectQuery(postVersionQuery).WithArgs(post.ID).
			WillReturnRows(pgxmock.NewRows(postVersionColumns).AddRow(authorID, updatedAt))
	}
	tests := []struct {
		name    string
		expect  func(pool pgxmock.PgxPoolIface)
		wantErr error
	}{
		{
			name: "actual version",
			expect: func(pool pgxmock.PgxPoolIface) {
				updated(pool)
				noPreviousMedia(pool)
			},
		},
		{
			name: "check constraint",
			expect: func(pool pgxmock.PgxPoolIface) {
				updateAttempt(pool).WillReturnError(testutils.PgError("23514"))
			},
			wantErr: models.ErrPostValidation,
		},
		{
			name: "update storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				updateAttempt(pool).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
		{
			name: "unknown post",
			expect: func(pool pgxmock.PgxPoolIface) {
				notUpdated(pool)
				pool.ExpectQuery(postVersionQuery).WithArgs(post.ID).WillReturnError(pgx.ErrNoRows)
			},
			wantErr: models.ErrPostNotFound,
		},
		{
			name:    "foreign post is hidden",
			expect:  func(pool pgxmock.PgxPoolIface) { currentVersion(pool, postAuthorID, postTime) },
			wantErr: models.ErrPostNotFound,
		},
		{
			name:    "stale version",
			expect:  func(pool pgxmock.PgxPoolIface) { currentVersion(pool, postUserID, postTime.Add(time.Second)) },
			wantErr: models.ErrPostConflict,
		},
		{
			name:    "version changed and restored concurrently",
			expect:  func(pool pgxmock.PgxPoolIface) { currentVersion(pool, postUserID, postTime) },
			wantErr: models.ErrPostConflict,
		},
		{
			name: "version lookup storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				notUpdated(pool)
				pool.ExpectQuery(postVersionQuery).WithArgs(post.ID).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo, pool := newRepository(t)
			pool.ExpectBeginTx(postTxOptions)
			tt.expect(pool)
			if tt.wantErr != nil {
				testutils.ExpectTxRolledBack(pool)
			} else {
				testutils.ExpectTxCommitted(pool)
			}

			keys, err := repo.UpdatePost(context.Background(), &postUserID, post, postTime)

			if tt.wantErr != nil {
				require.Nil(t, keys)
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{}, keys)
		})
	}
}

func TestRepository_UpdatePost_RebuildsAttachments(t *testing.T) {
	t.Parallel()

	var (
		oldMediaID = uuid.MustParse("00000000-0000-4000-8000-000000000301")
		newMediaID = uuid.MustParse("00000000-0000-4000-8000-000000000302")
		oldKey     = "posts/author/old.png"
	)
	post := models.Post{
		ID:          postID,
		Title:       "Новый заголовок",
		Body:        "Новый текст",
		Status:      "published",
		Attachments: []uuid.UUID{newMediaID},
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectExec(updatePostQuery).WithArgs(post.ID, &postUserID, post.Title, post.Body, post.SearchText, post.Status, postTime, post.CoverSet, post.CoverMediaID, noPublicationEnd).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectSavedEmptyAccess(pool, post.ID)
	pool.ExpectQuery(countOwnedMediaMatch).WithArgs([]uuid.UUID{newMediaID}, postUserID).
		WillReturnRows(pgxmock.NewRows(countColumn).AddRow(int64(1)))
	pool.ExpectQuery(selectPostMediaQuery).WithArgs(post.ID).
		WillReturnRows(pgxmock.NewRows(mediaIDColumn).AddRow(oldMediaID))
	pool.ExpectExec(deletePostBlocksQuery).WithArgs(post.ID).WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec(insertPostBlockMatch).WithArgs(post.ID, []uuid.UUID{newMediaID}).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectQuery(deleteDetachedQuery).WithArgs([]uuid.UUID{oldMediaID}, postUserID).
		WillReturnRows(pgxmock.NewRows(mediaKeyColumn).AddRow(oldKey))
	testutils.ExpectTxCommitted(pool)

	keys, err := repo.UpdatePost(context.Background(), &postUserID, post, postTime)

	require.NoError(t, err)
	require.Equal(t, []string{oldKey}, keys)
}

func TestRepository_UpdatePost_WithCover(t *testing.T) {
	t.Parallel()

	coverID := uuid.MustParse("00000000-0000-4000-8000-000000000302")
	post := models.Post{
		ID:           postID,
		Title:        "Новый заголовок",
		Body:         "Новый текст",
		SearchText:   "Новый текст",
		Status:       "published",
		CoverMediaID: &coverID,
		CoverSet:     true,
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(coverMediaQuery).WithArgs(coverID, postUserID).
		WillReturnRows(pgxmock.NewRows(mediaTypeColumn).AddRow("image"))
	pool.ExpectExec(updatePostQuery).
		WithArgs(post.ID, &postUserID, post.Title, post.Body, post.SearchText, post.Status, postTime, true, &coverID, noPublicationEnd).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectSavedEmptyAccess(pool, post.ID)
	pool.ExpectQuery(selectPostMediaQuery).WithArgs(post.ID).WillReturnRows(pgxmock.NewRows(mediaIDColumn))
	pool.ExpectExec(deletePostBlocksQuery).WithArgs(post.ID).WillReturnResult(pgxmock.NewResult("DELETE", 0))
	testutils.ExpectTxCommitted(pool)

	keys, err := repo.UpdatePost(context.Background(), &postUserID, post, postTime)

	require.NoError(t, err)
	require.Equal(t, []string{}, keys)
}

func TestRepository_UpdatePost_ClearsCover(t *testing.T) {
	t.Parallel()

	post := models.Post{
		ID:         postID,
		Title:      "Новый заголовок",
		Body:       "Новый текст",
		SearchText: "Новый текст",
		Status:     "published",
		CoverSet:   true,
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	// проверки файла нет: обложка снимается, а не назначается
	pool.ExpectExec(updatePostQuery).
		WithArgs(post.ID, &postUserID, post.Title, post.Body, post.SearchText, post.Status, postTime, true, noCover, noPublicationEnd).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectSavedEmptyAccess(pool, post.ID)
	pool.ExpectQuery(selectPostMediaQuery).WithArgs(post.ID).WillReturnRows(pgxmock.NewRows(mediaIDColumn))
	pool.ExpectExec(deletePostBlocksQuery).WithArgs(post.ID).WillReturnResult(pgxmock.NewResult("DELETE", 0))
	testutils.ExpectTxCommitted(pool)

	_, err := repo.UpdatePost(context.Background(), &postUserID, post, postTime)

	require.NoError(t, err)
}

func TestRepository_UpdatePost_InvalidCover(t *testing.T) {
	t.Parallel()

	coverID := uuid.MustParse("00000000-0000-4000-8000-000000000302")
	post := models.Post{
		ID:           postID,
		Title:        "Новый заголовок",
		Body:         "Новый текст",
		SearchText:   "Новый текст",
		Status:       "published",
		CoverMediaID: &coverID,
		CoverSet:     true,
	}

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(coverMediaQuery).WithArgs(coverID, postUserID).
		WillReturnRows(pgxmock.NewRows(mediaTypeColumn).AddRow("file"))
	testutils.ExpectTxRolledBack(pool)

	_, err := repo.UpdatePost(context.Background(), &postUserID, post, postTime)

	require.ErrorIs(t, err, models.ErrPostValidation)
}

func TestRepository_DeletePost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		deleted int64
		dbErr   error
		wantErr error
	}{
		{name: "own post", deleted: 1},
		{name: "foreign or unknown post", deleted: 0, wantErr: models.ErrPostNotFound},
		{name: "storage failure", dbErr: errTechnical, wantErr: errTechnical},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo, pool := newRepository(t)
			pool.ExpectBeginTx(postTxOptions)
			pool.ExpectQuery(selectPostMediaQuery).WithArgs(postID).WillReturnRows(pgxmock.NewRows(mediaIDColumn))

			exec := pool.ExpectExec(deletePostQuery).WithArgs(postID, &postUserID)
			if tt.dbErr != nil {
				exec.WillReturnError(tt.dbErr)
			} else {
				exec.WillReturnResult(pgxmock.NewResult("UPDATE", tt.deleted))
			}

			if tt.wantErr != nil {
				testutils.ExpectTxRolledBack(pool)
			} else {
				testutils.ExpectTxCommitted(pool)
			}

			keys, err := repo.DeletePost(context.Background(), &postUserID, postID)

			if tt.wantErr != nil {
				require.Nil(t, keys)
				require.ErrorIs(t, err, tt.wantErr)

				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{}, keys)
		})
	}
}

func TestRepository_DeletePost_DetachedMedia(t *testing.T) {
	t.Parallel()

	var (
		mediaID = uuid.MustParse("00000000-0000-4000-8000-000000000301")
		key     = "posts/author/file.pdf"
	)

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(postTxOptions)
	pool.ExpectQuery(selectPostMediaQuery).WithArgs(postID).
		WillReturnRows(pgxmock.NewRows(mediaIDColumn).AddRow(mediaID))
	pool.ExpectExec(deletePostQuery).WithArgs(postID, &postUserID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectQuery(deleteDetachedQuery).WithArgs([]uuid.UUID{mediaID}, postUserID).
		WillReturnRows(pgxmock.NewRows(mediaKeyColumn).AddRow(key))
	testutils.ExpectTxCommitted(pool)

	keys, err := repo.DeletePost(context.Background(), &postUserID, postID)

	require.NoError(t, err)
	require.Equal(t, []string{key}, keys)
}

func TestRepository_LikePost_Success(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		expect func(pool pgxmock.PgxPoolIface)
	}{
		{
			name: "new like notifies author",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectLikeInserted(pool, postAuthorID)
				pool.ExpectExec("INSERT INTO post_like_notification_fact").WithArgs(postID, &postUserID, postID).WillReturnResult(pgxmock.NewResult("INSERT", 1))
				pool.ExpectExec(insertNotifyQuery).WithArgs(pgxmock.AnyArg(), "post_liked", likeCreatedAt, pgxmock.AnyArg()).
					WillReturnResult(pgxmock.NewResult("INSERT", 1))
			},
		},
		{
			name:   "own post like does not notify",
			expect: func(pool pgxmock.PgxPoolIface) { expectLikeInserted(pool, postUserID) },
		},
		{
			name: "repeated like is idempotent",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectAvailablePost(pool, postAuthorID)
				pool.ExpectQuery(insertLikeQuery).WithArgs(postID, &postUserID).WillReturnRows(pgxmock.NewRows(likeCreatedAtColumn))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo, pool := newRepository(t)
			tt.expect(pool)
			expectLikesCount(pool, 13)
			testutils.ExpectTxCommitted(pool)

			got, err := repo.LikePost(context.Background(), &postUserID, nil, postID)

			require.NoError(t, err)
			require.Equal(t, int64(13), got)
		})
	}
}

func TestRepository_LikePost_WithAccessibleTier(t *testing.T) {
	t.Parallel()

	tierID := uuid.MustParse("00000000-0000-4000-8000-000000000401")
	repo, pool := newRepository(t)
	pool.ExpectBeginTx(likeTxOptions)
	pool.ExpectQuery(availablePostQuery).WithArgs(&postUserID, postID, []uuid.UUID{tierID}).
		WillReturnRows(pgxmock.NewRows(authorIDColumn).AddRow(postAuthorID))
	pool.ExpectQuery(insertLikeQuery).WithArgs(postID, &postUserID).
		WillReturnRows(pgxmock.NewRows(likeCreatedAtColumn).AddRow(postID, likeCreatedAt))
	pool.ExpectExec("INSERT INTO post_like_notification_fact").WithArgs(postID, &postUserID, postID).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec(insertNotifyQuery).WithArgs(pgxmock.AnyArg(), "post_liked", likeCreatedAt, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectQuery(likesCountQuery).WithArgs(postID).
		WillReturnRows(pgxmock.NewRows(likesCountColumn).AddRow(int64(13)))
	testutils.ExpectTxCommitted(pool)

	got, err := repo.LikePost(context.Background(), &postUserID, []uuid.UUID{tierID}, postID)

	require.NoError(t, err)
	require.Equal(t, int64(13), got)
}

func TestRepository_LikePost_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		expect  func(pool pgxmock.PgxPoolIface)
		wantErr error
	}{
		{
			name: "unavailable post",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectBeginTx(likeTxOptions)
				pool.ExpectQuery(availablePostQuery).WithArgs(&postUserID, postID, ([]uuid.UUID)(nil)).WillReturnRows(pgxmock.NewRows(authorIDColumn))
			},
			wantErr: models.ErrPostNotFound,
		},
		{
			name: "post lookup storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectBeginTx(likeTxOptions)
				pool.ExpectQuery(availablePostQuery).WithArgs(&postUserID, postID, ([]uuid.UUID)(nil)).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
		{
			name: "like insert storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectAvailablePost(pool, postAuthorID)
				pool.ExpectQuery(insertLikeQuery).WithArgs(postID, &postUserID).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
		{
			name: "notification storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectLikeInserted(pool, postAuthorID)
				pool.ExpectExec("INSERT INTO post_like_notification_fact").WithArgs(postID, &postUserID, postID).WillReturnResult(pgxmock.NewResult("INSERT", 1))
				pool.ExpectExec(insertNotifyQuery).WithArgs(pgxmock.AnyArg(), "post_liked", likeCreatedAt, pgxmock.AnyArg()).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
		{
			name: "likes count storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectLikeInserted(pool, postUserID)
				pool.ExpectQuery(likesCountQuery).WithArgs(postID).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo, pool := newRepository(t)
			tt.expect(pool)
			testutils.ExpectTxRolledBack(pool)

			got, err := repo.LikePost(context.Background(), &postUserID, nil, postID)

			require.Zero(t, got)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestRepository_LikePost_BeginFailure(t *testing.T) {
	t.Parallel()

	repo, pool := newRepository(t)
	pool.ExpectBeginTx(likeTxOptions).WillReturnError(errTechnical)

	got, err := repo.LikePost(context.Background(), &postUserID, nil, postID)

	require.Zero(t, got)
	require.ErrorIs(t, err, errTechnical)
}

const lockUnlikePostQuery = `SELECT author_id FROM post WHERE id = \$1 FOR NO KEY UPDATE`

func expectUnlikePostLock(pool pgxmock.PgxPoolIface) {
	pool.ExpectQuery(lockUnlikePostQuery).WithArgs(postID).WillReturnRows(pgxmock.NewRows(authorIDColumn).AddRow(postAuthorID))
}

func TestRepository_DeletePostLike(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		expect    func(pool pgxmock.PgxPoolIface)
		wantLikes int64
		wantErr   error
	}{
		{
			name: "existing like is removed",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectUnlikePostLock(pool)
				pool.ExpectQuery(deleteLikeQuery).WithArgs(postID, postUserID).WillReturnRows(pgxmock.NewRows(likeCreatedAtColumn).AddRow(postID, likeCreatedAt))
				pool.ExpectExec(insertNotifyQuery).WithArgs(pgxmock.AnyArg(), "post_unliked", likeCreatedAt, pgxmock.AnyArg()).WillReturnResult(pgxmock.NewResult("INSERT", 1))
				expectLikesCount(pool, 12)
			},
			wantLikes: 12,
		},
		{
			name: "missing like is idempotent",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectUnlikePostLock(pool)
				pool.ExpectQuery(deleteLikeQuery).WithArgs(postID, postUserID).WillReturnRows(pgxmock.NewRows(likeCreatedAtColumn))
				expectLikesCount(pool, 12)
			},
			wantLikes: 12,
		},
		{
			name: "unknown post",
			expect: func(pool pgxmock.PgxPoolIface) {
				pool.ExpectQuery(lockUnlikePostQuery).WithArgs(postID).WillReturnRows(pgxmock.NewRows(authorIDColumn))
			},
			wantErr: models.ErrPostNotFound,
		},
		{
			name: "delete storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectUnlikePostLock(pool)
				pool.ExpectQuery(deleteLikeQuery).WithArgs(postID, postUserID).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
		{
			name: "likes count storage failure",
			expect: func(pool pgxmock.PgxPoolIface) {
				expectUnlikePostLock(pool)
				pool.ExpectQuery(deleteLikeQuery).WithArgs(postID, postUserID).WillReturnRows(pgxmock.NewRows(likeCreatedAtColumn).AddRow(postID, likeCreatedAt))
				pool.ExpectExec(insertNotifyQuery).WithArgs(pgxmock.AnyArg(), "post_unliked", likeCreatedAt, pgxmock.AnyArg()).WillReturnResult(pgxmock.NewResult("INSERT", 1))
				pool.ExpectQuery(likesCountQuery).WithArgs(postID).WillReturnError(errTechnical)
			},
			wantErr: errTechnical,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo, pool := newRepository(t)
			pool.ExpectBeginTx(likeTxOptions)
			tt.expect(pool)
			if tt.wantErr == nil {
				testutils.ExpectTxCommitted(pool)
			} else {
				testutils.ExpectTxRolledBack(pool)
			}

			got, err := repo.DeletePostLike(context.Background(), &postUserID, postID)

			require.Equal(t, tt.wantLikes, got)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				if tt.wantErr != models.ErrPostNotFound {
					require.False(t, errors.Is(err, models.ErrPostNotFound))
				}

				return
			}
			require.NoError(t, err)
		})
	}
}
