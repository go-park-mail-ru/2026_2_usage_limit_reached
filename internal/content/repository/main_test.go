package repository

import (
	"context"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
)

func newRepository(t *testing.T) (*Repository, pgxmock.PgxPoolIface) {
	t.Helper()

	pool := testutils.SetupPgxMock(t)

	return &Repository{
		pool:   pool,
		logger: testutils.SetupLogger(),
		outbox: outbox.NewWriter(outboxTable),
	}, pool
}

func previewRows(posts []*dto.PostPreview) *pgxmock.Rows {
	rows := pgxmock.NewRows(previewColumns)
	for _, p := range posts {
		rows.AddRow(
			p.ID,
			p.Author.ID,
			p.Title,
			p.BodyPreview,
			p.PublishedOrUpdatedAt,
			p.LikesCount,
			p.Locked,
			p.LikedByUser,
			p.CoverMediaID,
			p.CommentsCount,
		)
	}
	return rows
}

var (
	timedCursor   = &dto.TimedPostsCursor{PublishedOrUpdatedAt: postTime, PostID: postID}
	popularCursor = &dto.PopularPostsCursor{Likes: 12, PublishedAt: postTime, PostID: postID}
	noTime        = (*time.Time)(nil)
	noID          = (*uuid.UUID)(nil)
	noLikes       = (*int64)(nil)
)

type (
	timedFunc       func(*Repository) func(context.Context, *uuid.UUID, *dto.TimedPostsCursor, int) ([]*dto.PostPreview, error)
	popularFunc     func(*Repository) func(context.Context, *uuid.UUID, *dto.PopularPostsCursor, int) ([]*dto.PostPreview, error)
	userTimedFunc   func(*Repository) func(context.Context, *uuid.UUID, uuid.UUID, *dto.TimedPostsCursor, []uuid.UUID, int) ([]*dto.PostPreview, error)
	userPopularFunc func(*Repository) func(context.Context, *uuid.UUID, uuid.UUID, *dto.PopularPostsCursor, []uuid.UUID, int) ([]*dto.PostPreview, error)
)

func timed(name, query string, method timedFunc) []listMethod {
	return timedWithArgs(name, query, method, false)
}

func timedWithTiers(name, query string, method timedFunc) []listMethod {
	return timedWithArgs(name, query, method, true)
}

func timedWithArgs(name, query string, method timedFunc, withTiers bool) []listMethod {
	ctx := context.Background()

	firstArgs := []any{&postUserID, noTime, noID}
	nextArgs := []any{&postUserID, &timedCursor.PublishedOrUpdatedAt, &timedCursor.PostID}

	if withTiers {
		firstArgs = append(firstArgs, ([]uuid.UUID)(nil))
		nextArgs = append(nextArgs, ([]uuid.UUID)(nil))
	}

	return []listMethod{
		{
			name: name + "/first page", query: query,
			args: append(firstArgs, pageLimit),
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, nil, pageLimit)
			},
		},
		{
			name: name + "/next page", query: query,
			args: append(nextArgs, pageLimit),
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, timedCursor, pageLimit)
			},
		},
	}
}

func popular(name, query string, method popularFunc) []listMethod {
	return popularWithArgs(name, query, method, false)
}

func popularWithTiers(name, query string, method popularFunc) []listMethod {
	return popularWithArgs(name, query, method, true)
}

func popularWithArgs(name, query string, method popularFunc, withTiers bool) []listMethod {
	ctx := context.Background()

	firstArgs := []any{&postUserID, noLikes, noTime, noID}
	nextArgs := []any{&postUserID, &popularCursor.Likes, &popularCursor.PublishedAt, &popularCursor.PostID}

	if withTiers {
		firstArgs = append(firstArgs, ([]uuid.UUID)(nil))
		nextArgs = append(nextArgs, ([]uuid.UUID)(nil))
	}

	return []listMethod{
		{
			name: name + "/first page", query: query,
			args: append(firstArgs, pageLimit),
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, nil, pageLimit)
			},
		},
		{
			name: name + "/next page", query: query,
			args: append(nextArgs, pageLimit),
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, popularCursor, pageLimit)
			},
		},
	}
}

func userTimed(name, query string, method userTimedFunc) []listMethod {
	ctx := context.Background()
	return []listMethod{
		{
			name: name + "/first page", query: query,
			args: []any{&postUserID, postAuthorID, noTime, noID, ([]uuid.UUID)(nil), pageLimit},
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, postAuthorID, nil, nil, pageLimit)
			},
		},
		{
			name: name + "/next page", query: query,
			args: []any{&postUserID, postAuthorID, &timedCursor.PublishedOrUpdatedAt, &timedCursor.PostID, ([]uuid.UUID)(nil), pageLimit},
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, postAuthorID, timedCursor, nil, pageLimit)
			},
		},
	}
}

func userPopular(name, query string, method userPopularFunc) []listMethod {
	ctx := context.Background()
	return []listMethod{
		{
			name: name + "/first page", query: query,
			args: []any{&postUserID, postAuthorID, noLikes, noTime, noID, ([]uuid.UUID)(nil), pageLimit},
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, postAuthorID, nil, nil, pageLimit)
			},
		},
		{
			name: name + "/next page", query: query,
			args: []any{&postUserID, postAuthorID, &popularCursor.Likes, &popularCursor.PublishedAt, &popularCursor.PostID, ([]uuid.UUID)(nil), pageLimit},
			call: func(r *Repository) ([]*dto.PostPreview, error) {
				return method(r)(ctx, &postUserID, postAuthorID, popularCursor, nil, pageLimit)
			},
		},
	}
}

func expectAvailablePost(pool pgxmock.PgxPoolIface, authorID uuid.UUID) {
	pool.ExpectBeginTx(likeTxOptions)
	pool.ExpectQuery(availablePostQuery).WithArgs(&postUserID, postID, ([]uuid.UUID)(nil)).
		WillReturnRows(pgxmock.NewRows(authorIDColumn).AddRow(authorID))
}

func expectLikeInserted(pool pgxmock.PgxPoolIface, authorID uuid.UUID) {
	expectAvailablePost(pool, authorID)
	pool.ExpectQuery(insertLikeQuery).WithArgs(postID, &postUserID).
		WillReturnRows(pgxmock.NewRows(likeCreatedAtColumn).AddRow(postID, likeCreatedAt))
}

func expectLikesCount(pool pgxmock.PgxPoolIface, likes int64) {
	pool.ExpectQuery(likesCountQuery).WithArgs(postID).
		WillReturnRows(pgxmock.NewRows(likesCountColumn).AddRow(likes))
}
