package repository

import (
	"context"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

var (
	authorCols   = []string{"id", "username", "nickname", "bio", "avatar_key"}
	authorMeCols = []string{"id", "username", "nickname", "bio", "category"}
	noNickname   = (*string)(nil)
	noCategory   = (*string)(nil)
	noID         = (*uuid.UUID)(nil)
)

func authorRows(items []*models.AuthorCard) *pgxmock.Rows {
	rows := pgxmock.NewRows(authorCols)
	for _, item := range items {
		rows.AddRow(item.ID, item.Username, item.Nickname, item.Bio, item.AvatarKey)
	}
	return rows
}

func TestRepository_SearchAuthors(t *testing.T) {
	firstID := uuid.New()
	avatarKey := "avatars/ivan.png"

	t.Run("by query, first page", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		author := &models.AuthorCard{ID: firstID, Username: "ivan", Nickname: "Иван", Bio: "Био", AvatarKey: &avatarKey}

		pool.ExpectQuery(testutils.SQLInOrder(
			"SELECT a.id, u.username, u.nickname, a.bio, u.avatar_key",
			`JOIN "user" u ON u.id = a.id`,
			"WHERE u.status = 'active'",
			"u.username ILIKE $1 OR u.nickname ILIKE $1",
			"($2::text[] IS NULL OR a.category = ANY($2::text[]))",
			"($3::text IS NULL OR (lower(u.nickname), u.id) > (lower($3::text), $4::uuid))",
			"ORDER BY lower(u.nickname), u.id",
			"LIMIT $5",
		)).
			WithArgs("%иван%", ([]string)(nil), noNickname, noID, 21).
			WillReturnRows(authorRows([]*models.AuthorCard{author}))

		got, err := repo.SearchAuthors(context.Background(), "иван", nil, nil, 21)

		require.NoError(t, err)
		require.Equal(t, []*models.AuthorCard{author}, got)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run("by categories, next page", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		categories := []string{"Книги", "Образование"}
		cursor := &dto.AuthorSearchCursor{Nickname: "иван", ID: firstID}
		author := &models.AuthorCard{ID: firstID, Username: "ivan", Nickname: "Иван 2", Bio: "Био"}

		pool.ExpectQuery(testutils.SQLInOrder(
			"SELECT a.id, u.username, u.nickname, a.bio, u.avatar_key",
			`JOIN "user" u ON u.id = a.id`,
			"WHERE u.status = 'active'",
			"($1::text IS NULL OR u.username ILIKE $1 OR u.nickname ILIKE $1)",
			"a.category = ANY($2::text[])",
			"($3::text IS NULL OR (lower(u.nickname), u.id) > (lower($3::text), $4::uuid))",
			"ORDER BY lower(u.nickname), u.id",
			"LIMIT $5",
		)).
			WithArgs(nil, categories, &cursor.Nickname, &cursor.ID, 21).
			WillReturnRows(authorRows([]*models.AuthorCard{author}))

		got, err := repo.SearchAuthors(context.Background(), "", categories, cursor, 21)

		require.NoError(t, err)
		require.Equal(t, []*models.AuthorCard{author}, got)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run("cursor nickname is passed to postgres unchanged", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		cursor := &dto.AuthorSearchCursor{Nickname: "İstanbul", ID: firstID}

		pool.ExpectQuery(testutils.SQLInOrder(
			"SELECT a.id, u.username, u.nickname, a.bio, u.avatar_key",
			`JOIN "user" u ON u.id = a.id`,
			"WHERE u.status = 'active'",
			"($1::text IS NULL OR u.username ILIKE $1 OR u.nickname ILIKE $1)",
			"($2::text[] IS NULL OR a.category = ANY($2::text[]))",
			"($3::text IS NULL OR (lower(u.nickname), u.id) > (lower($3::text), $4::uuid))",
			"ORDER BY lower(u.nickname), u.id",
			"LIMIT $5",
		)).
			WithArgs(nil, ([]string)(nil), &cursor.Nickname, &cursor.ID, 21).
			WillReturnRows(authorRows(nil))

		got, err := repo.SearchAuthors(context.Background(), "", nil, cursor, 21)

		require.NoError(t, err)
		require.Empty(t, got)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run("by query and categories", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		categories := []string{"Игры"}

		pool.ExpectQuery(testutils.SQLInOrder(
			"SELECT a.id, u.username, u.nickname, a.bio, u.avatar_key",
			`JOIN "user" u ON u.id = a.id`,
			"WHERE u.status = 'active'",
			"u.username ILIKE $1 OR u.nickname ILIKE $1",
			"a.category = ANY($2::text[])",
			"($3::text IS NULL OR (lower(u.nickname), u.id) > (lower($3::text), $4::uuid))",
			"ORDER BY lower(u.nickname), u.id",
			"LIMIT $5",
		)).
			WithArgs("%ivan%", categories, noNickname, noID, 21).
			WillReturnRows(authorRows(nil))

		got, err := repo.SearchAuthors(context.Background(), "ivan", categories, nil, 21)

		require.NoError(t, err)
		require.Empty(t, got)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run("search input remains a bound value", func(t *testing.T) {
		for _, input := range []string{"O'Brien", "' OR '1'='1", "'; DROP TABLE post; --"} {
			t.Run(input, func(t *testing.T) {
				repo, pool := newTestRepository(t)
				pattern := "%" + input + "%"
				pool.ExpectQuery(testutils.SQLInOrder(
					"u.username ILIKE $1 OR u.nickname ILIKE $1",
					"($2::text[] IS NULL OR a.category = ANY($2::text[]))",
					"LIMIT $5",
				)).WithArgs(pattern, ([]string)(nil), noNickname, noID, 21).
					WillReturnRows(authorRows(nil))

				got, err := repo.SearchAuthors(context.Background(), input, nil, nil, 21)

				require.NoError(t, err)
				require.Empty(t, got)
				require.NoError(t, pool.ExpectationsWereMet())
			})
		}
	})
}

func TestRepository_CreateAuthor(t *testing.T) {
	authorID := uuid.New()
	category := "Книги"

	insertQuery := testutils.SQLInOrder(
		"INSERT INTO author (id, bio, category)",
		"ON CONFLICT (id) DO NOTHING",
	)
	selectQuery := testutils.SQLInOrder(
		"SELECT a.id, u.username, u.nickname, a.bio, a.category",
		`JOIN "user" u ON u.id = a.id`,
		"WHERE a.id = $1",
	)

	t.Run("creates author", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		pool.ExpectExec(insertQuery).
			WithArgs(authorID, "Пишу о книгах", &category).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		pool.ExpectQuery(selectQuery).
			WithArgs(authorID).
			WillReturnRows(pgxmock.NewRows(authorMeCols).AddRow(authorID, "ivan001", "Иван", "Пишу о книгах", category))

		got, err := repo.CreateAuthor(context.Background(), authorID, "Пишу о книгах", &category)

		require.NoError(t, err)
		require.Equal(t, &models.AuthorCard{ID: authorID, Username: "ivan001", Nickname: "Иван", Bio: "Пишу о книгах", Category: category}, got)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run("creates author with default category", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		pool.ExpectExec(insertQuery).
			WithArgs(authorID, "Пишу о книгах", noCategory).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		pool.ExpectQuery(selectQuery).
			WithArgs(authorID).
			WillReturnRows(pgxmock.NewRows(authorMeCols).AddRow(authorID, "ivan001", "Иван", "Пишу о книгах", "Другое"))

		got, err := repo.CreateAuthor(context.Background(), authorID, "Пишу о книгах", nil)

		require.NoError(t, err)
		require.Equal(t, "Другое", got.Category)
		require.NoError(t, pool.ExpectationsWereMet())
	})

	t.Run("already exists returns existing row", func(t *testing.T) {
		repo, pool := newTestRepository(t)
		pool.ExpectExec(insertQuery).
			WithArgs(authorID, "Пишу о книгах", &category).
			WillReturnResult(pgxmock.NewResult("INSERT", 0))
		pool.ExpectQuery(selectQuery).
			WithArgs(authorID).
			WillReturnRows(pgxmock.NewRows(authorMeCols).AddRow(authorID, "ivan001", "Иван", "Старое био", category))

		got, err := repo.CreateAuthor(context.Background(), authorID, "Пишу о книгах", &category)

		require.NoError(t, err)
		require.Equal(t, "Старое био", got.Bio)
		require.NoError(t, pool.ExpectationsWereMet())
	})
}
