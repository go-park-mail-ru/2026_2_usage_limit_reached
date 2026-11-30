package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/jackc/pgx/v5"
)

const (
	IDField       = "id"
	EmailField    = "email"
	UsernameField = "username"
)

type Repository struct {
	pool   postgres.DB
	logger *slog.Logger
}

func NewRepository(db *postgres.DBClient, logger *slog.Logger) *Repository {
	return &Repository{pool: db.Pool, logger: logger}
}

func (r *Repository) CreateUser(ctx context.Context, u models.User) (*models.User, error) {
	const query = `
		INSERT INTO "user" (username, nickname, email, password_hash, status)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "create user"),
		slog.String("username", u.Username),
	)

	err := r.pool.QueryRow(ctx, query, u.Username, u.Nickname, u.Email, u.PasswordHash, u.Status).Scan(&u.ID, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		err = postgres.ParseError(err)
		if errors.Is(err, postgres.ErrUniqViolation) {
			return nil, models.ErrUserExists
		}

		return nil, fmt.Errorf("Create user error: %w", err)
	}

	return &u, nil
}

func (r *Repository) UpdateNickname(ctx context.Context, id uuid.UUID, nickname string) (string, error) {
	const query = `
		UPDATE "user"
		SET nickname = $2
		WHERE id = $1
		RETURNING nickname
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "update nickname"),
		slog.String("userID", id.String()),
	)

	var updated string

	err := r.pool.QueryRow(ctx, query, id, nickname).Scan(&updated)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", models.ErrUserNotFound
		}

		return "", fmt.Errorf("update nickname error: %w", err)
	}

	return updated, nil
}

func (r *Repository) UpdateProfile(ctx context.Context, upd models.ProfileUpdate) (*models.ProfileUpdateResult, error) {
	const (
		updateNicknameQuery = `
			UPDATE "user"
			SET nickname = $2
			WHERE id = $1
			RETURNING nickname
		`
		updateAuthorQuery = `
			UPDATE author
			SET bio = $2, category = COALESCE($3, category)
			WHERE id = $1
			RETURNING bio, category
		`
		selectAuthorQuery = `
			SELECT bio, category
			FROM author
			WHERE id = $1
		`
	)

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "update profile"),
		slog.String("userID", upd.UserID.String()),
		slog.Bool("updateAuthor", upd.Author != nil),
	)

	result := &models.ProfileUpdateResult{}

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, updateNicknameQuery, upd.UserID, upd.Nickname).Scan(&result.Nickname); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrUserNotFound
			}

			return fmt.Errorf("update profile error: %w", err)
		}

		if upd.Author != nil {
			var author models.ProfileAuthor

			err := tx.QueryRow(ctx, updateAuthorQuery, upd.UserID, upd.Author.Bio, upd.Author.Category).
				Scan(&author.Bio, &author.Category)
			switch {
			case err == nil:
				result.Author = &author
			case errors.Is(err, pgx.ErrNoRows):
				return models.ErrAuthorNotFound
			default:
				return fmt.Errorf("update profile author error: %w", err)
			}

			return nil
		}

		var author models.ProfileAuthor

		err := tx.QueryRow(ctx, selectAuthorQuery, upd.UserID).Scan(&author.Bio, &author.Category)
		switch {
		case err == nil:
			result.Author = &author
		case errors.Is(err, pgx.ErrNoRows):
		default:
			return fmt.Errorf("select profile author error: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (r *Repository) UpdateAvatarKey(ctx context.Context, id uuid.UUID, key *string) (*string, error) {
	const query = `
		UPDATE "user" AS u
		SET avatar_key = $2
		FROM (SELECT id, avatar_key FROM "user" WHERE id = $1 FOR UPDATE) AS old
		WHERE u.id = old.id
		RETURNING old.avatar_key
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "update avatar key"),
		slog.String("userID", id.String()),
		slog.Bool("removeAvatar", key == nil),
	)

	var oldKey *string

	err := r.pool.QueryRow(ctx, query, id, key).Scan(&oldKey)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrUserNotFound
		}

		return nil, fmt.Errorf("update avatar key error: %w", err)
	}

	return oldKey, nil
}

func (r *Repository) GetUserByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	return r.getUser(ctx, IDField, id)
}

func (r *Repository) GetUsersByIDs(ctx context.Context, ids []uuid.UUID) ([]models.User, error) {
	const query = `
		SELECT id, username, nickname, email, password_hash, avatar_key, status, created_at, updated_at
		FROM "user"
		WHERE id = ANY($1)
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get users by ids"),
		slog.Int("count", len(ids)),
	)

	rows, err := r.pool.Query(ctx, query, ids)
	if err != nil {
		return nil, fmt.Errorf("get users by ids error: %w", err)
	}
	defer rows.Close()

	users := make([]models.User, 0, len(ids))
	for rows.Next() {
		var user models.User

		if err := rows.Scan(
			&user.ID,
			&user.Username,
			&user.Nickname,
			&user.Email,
			&user.PasswordHash,
			&user.AvatarKey,
			&user.Status,
			&user.CreatedAt,
			&user.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("get users by ids scan error: %w", err)
		}

		users = append(users, user)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get users by ids error: %w", err)
	}

	return users, nil
}

func (r *Repository) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	return r.getUser(ctx, UsernameField, username)
}

func (r *Repository) GetUserByEmail(ctx context.Context, email string) (*models.User, error) {
	return r.getUser(ctx, EmailField, email)
}

const profileSelect = `
	SELECT u.id, u.username, u.nickname, u.email, u.avatar_key, u.status, u.created_at, u.updated_at,
	       a.bio, a.category
	FROM "user" u
	LEFT JOIN author a ON a.id = u.id
`

func (r *Repository) GetProfileByID(ctx context.Context, id uuid.UUID) (*models.Profile, error) {
	r.logger.LogAttrs(ctx, slog.LevelDebug, "executing query",
		slog.String("op", "get profile by id"),
		slog.String("id", id.String()),
	)

	return scanProfile(r.pool.QueryRow(ctx, profileSelect+` WHERE u.id = $1`, id))
}

func (r *Repository) GetProfileByUsername(ctx context.Context, username string) (*models.Profile, error) {
	r.logger.LogAttrs(ctx, slog.LevelDebug, "executing query",
		slog.String("op", "get profile by username"),
		slog.String("username", username),
	)

	return scanProfile(r.pool.QueryRow(ctx, profileSelect+` WHERE u.username = $1`, username))
}

func scanProfile(row pgx.Row) (*models.Profile, error) {
	var (
		profile  models.Profile
		bio      *string
		category *string
	)

	err := row.Scan(
		&profile.User.ID,
		&profile.User.Username,
		&profile.User.Nickname,
		&profile.User.Email,
		&profile.User.AvatarKey,
		&profile.User.Status,
		&profile.User.CreatedAt,
		&profile.User.UpdatedAt,
		&bio,
		&category,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrUserNotFound
		}

		return nil, fmt.Errorf("get profile error: %w", err)
	}

	if bio != nil {
		author := models.ProfileAuthor{Bio: *bio}
		if category != nil {
			author.Category = *category
		}

		profile.Author = &author
	}

	return &profile, nil
}

func (r *Repository) getUser(ctx context.Context, field string, v any) (*models.User, error) {
	const getQuery = `
		SELECT id, username, nickname, email, password_hash, avatar_key, status, created_at, updated_at
		FROM "user"
		WHERE %s = $1
	`

	switch field {
	case IDField:
		v = v.(uuid.UUID)
	case EmailField, UsernameField:
		v = v.(string)
	default:
		return nil, fmt.Errorf("Invalid search field")
	}

	attrs := []slog.Attr{slog.String("op", "get user by "+field)}
	if field != EmailField {
		attrs = append(attrs, slog.Any(field, v))
	}
	r.logger.LogAttrs(ctx, slog.LevelDebug, "executing query", attrs...)

	query := fmt.Sprintf(getQuery, field)

	var user models.User
	err := r.pool.QueryRow(ctx, query, v).Scan(
		&user.ID,
		&user.Username,
		&user.Nickname,
		&user.Email,
		&user.PasswordHash,
		&user.AvatarKey,
		&user.Status,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, models.ErrUserNotFound
		}

		return nil, fmt.Errorf("get user error: %w", err)
	}

	return &user, nil
}
