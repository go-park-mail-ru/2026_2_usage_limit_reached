package dto_test

import (
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAuthorSearchRequest_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	tests := []struct {
		name    string
		req     dto.AuthorSearchRequest
		wantErr bool
	}{
		{name: "query", req: dto.AuthorSearchRequest{Query: "reader"}},
		{name: "category", req: dto.AuthorSearchRequest{Categories: []string{"Книги"}}},
		{name: "query with categories", req: dto.AuthorSearchRequest{Query: "reader", Categories: []string{"Книги"}}},
		{name: "empty request", wantErr: true},
		{name: "short query", req: dto.AuthorSearchRequest{Query: "a"}, wantErr: true},
		{name: "long query", req: dto.AuthorSearchRequest{Query: strings.Repeat("a", 65)}, wantErr: true},
		{name: "query contains null byte", req: dto.AuthorSearchRequest{Query: "reader\x00"}, wantErr: true},
		{name: "cursor nickname contains null byte", req: dto.AuthorSearchRequest{Query: "reader", Cursor: &dto.AuthorSearchCursor{Nickname: "bad\x00cursor", ID: uuid.New()}}, wantErr: true},
		{
			name: "too many categories",
			req: dto.AuthorSearchRequest{
				Query: "reader", Categories: []string{"Книги", "Игры", "Кино", "Музыка", "Спорт", "Юмор"},
			},
			wantErr: true,
		},
		{name: "unknown category", req: dto.AuthorSearchRequest{Categories: []string{"unknown"}}, wantErr: true},
		{name: "blank category", req: dto.AuthorSearchRequest{Categories: []string{" "}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.req.Validate(v)
			if tt.wantErr {
				require.ErrorIs(t, err, validator.ErrValidation)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAuthorCreateRequest_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	tests := []struct {
		name    string
		req     dto.AuthorCreateRequest
		wantErr bool
	}{
		{name: "bio", req: dto.AuthorCreateRequest{Bio: "Writes about books"}},
		{
			name: "allowed category",
			req: func() dto.AuthorCreateRequest {
				category := "Книги"
				return dto.AuthorCreateRequest{Bio: "Writes about books", Category: &category}
			}(),
		},
		{name: "invalid bio", wantErr: true},
		{
			name: "unknown category",
			req: func() dto.AuthorCreateRequest {
				category := "unknown"
				return dto.AuthorCreateRequest{Bio: "Writes about books", Category: &category}
			}(),
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.req.Validate(v)
			if tt.wantErr {
				require.ErrorIs(t, err, validator.ErrValidation)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAuthorDTO_Mappers(t *testing.T) {
	t.Parallel()

	require.Nil(t, dto.ToAuthorSearchItem(nil, nil))
	require.Nil(t, dto.ToAuthorMeResponse(nil))
	require.Nil(t, dto.ToAuthorResponse(nil))

	authorID := uuid.New()
	avatar := "/media/avatars/author.png"
	card := &models.AuthorCard{
		ID: authorID, Username: "author", Nickname: "Author", Bio: "Writes about books",
	}
	require.Equal(t, &dto.AuthorSearchItem{
		ID: authorID, Username: "author", Nickname: "Author", AvatarURL: &avatar, Bio: "Writes about books",
	}, dto.ToAuthorSearchItem(card, &avatar))

	require.Equal(t, &dto.AuthorMeResponse{
		ID: authorID, Username: "author", Nickname: "Author", Bio: "Writes about books", Category: "",
	}, dto.ToAuthorMeResponse(card))

	require.Equal(t, &dto.AuthorResponse{
		Bio: "Writes about books", Category: "Книги",
	}, dto.ToAuthorResponse(&models.ProfileAuthor{Bio: "Writes about books", Category: "Книги"}))
}
