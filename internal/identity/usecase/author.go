package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/mediaurl"
	"github.com/google/uuid"
)

const AuthorSearchPageSize = 20

func mapAuthorRepoError(op string, err error) error {
	if errors.Is(err, models.ErrAuthorNotFound) {
		return fmt.Errorf("%s: %w", op, ErrAuthorNotFound)
	}

	return fmt.Errorf("%s: %w", op, err)
}

func (uc *Usecase) SearchAuthors(ctx context.Context, req dto.AuthorSearchRequest) (*dto.AuthorSearchPage, error) {
	if req.Query == "" && len(req.Categories) == 0 {
		return nil, fmt.Errorf("search authors: empty query and categories: %w", validator.ErrValidation)
	}

	authors, err := uc.repo.SearchAuthors(ctx, req.Query, req.Categories, req.Cursor, AuthorSearchPageSize+1)
	if err != nil {
		return nil, mapAuthorRepoError("search authors", err)
	}

	items := make([]*dto.AuthorSearchItem, 0, len(authors))
	for _, author := range authors {
		items = append(items, dto.ToAuthorSearchItem(author, mediaurl.PublicPtr(uc.avatarBasePath, author.AvatarKey)))
	}

	page := feed.Paginate(items, AuthorSearchPageSize, func(card *dto.AuthorSearchItem) dto.AuthorSearchCursor {
		return dto.AuthorSearchCursor{Nickname: card.Nickname, ID: card.ID}
	})

	return &dto.AuthorSearchPage{Items: page.Items, Next: page.Next}, nil
}

func (uc *Usecase) CreateAuthor(ctx context.Context, userID uuid.UUID, req dto.AuthorCreateRequest) (*dto.AuthorMeResponse, error) {
	if _, err := uc.getActiveUser(ctx, userID); err != nil {
		return nil, fmt.Errorf("create author: %w", err)
	}

	author, err := uc.repo.CreateAuthor(ctx, userID, strings.TrimSpace(req.Bio), normalizeCategory(req.Category))
	if err != nil {
		return nil, mapAuthorRepoError("create author", err)
	}

	return dto.ToAuthorMeResponse(author), nil
}

func normalizeCategory(category *string) *string {
	if category == nil {
		return nil
	}

	trimmed := strings.TrimSpace(*category)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}
