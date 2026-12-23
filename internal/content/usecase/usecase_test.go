package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	postusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase/mock_content_usecase"
	identitycontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/identity"
	monetizationcontracts "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	pageLimit      = 2
	authorUsername = "ivan001"
)

var (
	postUserID    = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	postAuthorID  = uuid.MustParse("00000000-0000-4000-8000-000000000002")
	postID        = uuid.MustParse("00000000-0000-4000-8000-000000000101")
	postTime      = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	anonymous     = (*uuid.UUID)(nil)
	timedCursor   = &dto.TimedPostsCursor{PublishedOrUpdatedAt: postTime, PostID: postID}
	popularCursor = &dto.PopularPostsCursor{Likes: 10, PublishedAt: postTime, PostID: postID}
	postRequest   = dto.PostRequest{Title: "Мой первый пост", Body: "Текст поста", Status: "published"}
	postModel     = models.Post{
		Title:      "Мой первый пост",
		Body:       "Текст поста",
		SearchText: "Текст поста",
		Status:     "published",
		Access:     models.PostAccess{Schedule: []models.AccessStage{}},
	}
)

func newMonetizationMock(t *testing.T) *mock_content_usecase.MockMonetizationClient {
	t.Helper()

	m := mock_content_usecase.NewMockMonetizationClient(t)
	m.EXPECT().ListAccessibleTiers(mock.Anything, mock.Anything).
		Return(([]uuid.UUID)(nil), nil).
		Maybe()
	m.EXPECT().CheckAccess(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(map[uuid.UUID]monetizationcontracts.AccessDecision{}, nil).
		Maybe()
	m.EXPECT().ValidateTiers(mock.Anything, mock.Anything, mock.Anything).
		Return(([]monetizationcontracts.TierValidation)(nil), nil).
		Maybe()

	return m
}

type stubIdentityClient struct{}

func (stubIdentityClient) GetUsers(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*identitycontracts.UserInfo, error) {
	result := make(map[uuid.UUID]*identitycontracts.UserInfo, len(ids))
	for _, id := range ids {
		result[id] = &identitycontracts.UserInfo{ID: id, Username: "ivan001", Nickname: "Иван"}
	}

	return result, nil
}

func (stubIdentityClient) GetUserByUsername(context.Context, string) (*identitycontracts.UserInfo, error) {
	return nil, errors.New("not used in tests")
}

func newTestContentUsecaseWithDeps(
	repo postusecase.Repository,
	identity postusecase.IdentityClient,
	monetization postusecase.MonetizationClient,
) *postusecase.ContentUsecase {
	s, err := sanitizer.NewSanitizer(sanitizer.DefaultConfig())
	if err != nil {
		panic(err)
	}

	return postusecase.New(
		repo,
		identity,
		monetization,
		s,
		testutils.SetupValidator(),
		defaultTestLimits(),
		nil,
		testutils.SetupLogger(),
	)
}

func TestContentUsecase_GetNewPosts_PassesAccessibleTiers(t *testing.T) {
	t.Parallel()

	tierID := uuid.New()
	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		GetNewPosts(mock.Anything, &postUserID, timedCursor, pageLimit+1,
			mock.MatchedBy(func(f dto.FeedFilters) bool {
				return f.AccessibleOnly && len(f.AccessibleTiers) == 1 && f.AccessibleTiers[0] == tierID
			})).
		Return(previews(1), nil).
		Once()

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		ListAccessibleTiers(mock.Anything, &postUserID).
		Return([]uuid.UUID{tierID}, nil).
		Once()

	uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, monetization)

	dir := dto.FeedFilters{AccessibleOnly: true}
	_, err := uc.GetNewPosts(context.Background(), &postUserID, timedCursor, pageLimit, dir)

	require.NoError(t, err)
}

func TestContentUsecase_LikePost_PassesAccessibleTiers(t *testing.T) {
	t.Parallel()

	tierID := uuid.New()
	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		LikePost(mock.Anything, &postUserID, []uuid.UUID{tierID}, postID).
		Return(int64(1), nil).
		Once()

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		ListAccessibleTiers(mock.Anything, &postUserID).
		Return([]uuid.UUID{tierID}, nil).
		Once()

	uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, monetization)

	likes, err := uc.LikePost(context.Background(), &postUserID, postID)

	require.NoError(t, err)
	require.Equal(t, int64(1), likes)
}

type listMethod struct {
	name         string
	requiresAuth bool
	lookupAuthor bool
	nextCursor   func(p *dto.PostPreview) any
	expect       func(repo *mock_content_usecase.MockRepository, userID *uuid.UUID, items []*dto.PostPreview, err error)
	call         func(uc *postusecase.ContentUsecase, userID *uuid.UUID) (*page, error)
}

func listMethods() []listMethod {
	ctx := context.Background()

	return []listMethod{
		{
			name: "GetMyNewPosts", requiresAuth: true, nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetMyNewPosts(mock.Anything, u, timedCursor, pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetMyNewPosts(ctx, u, timedCursor, pageLimit))
			},
		},
		{
			name: "GetMyOldPosts", requiresAuth: true, nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetMyOldPosts(mock.Anything, u, timedCursor, pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetMyOldPosts(ctx, u, timedCursor, pageLimit))
			},
		},
		{
			name: "GetMyPopularPosts", requiresAuth: true, nextCursor: popularNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetMyPopularPosts(mock.Anything, u, popularCursor, pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromPopular(uc.GetMyPopularPosts(ctx, u, popularCursor, pageLimit))
			},
		},
		{
			name: "GetMyNewDrafts", requiresAuth: true, nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetMyNewDrafts(mock.Anything, u, timedCursor, pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetMyNewDrafts(ctx, u, timedCursor, pageLimit))
			},
		},
		{
			name: "GetMyOldDrafts", requiresAuth: true, nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetMyOldDrafts(mock.Anything, u, timedCursor, pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetMyOldDrafts(ctx, u, timedCursor, pageLimit))
			},
		},
		{
			name: "GetNewPosts", nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetNewPosts(mock.Anything, u, timedCursor, pageLimit+1, dto.FeedFilters{}).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetNewPosts(ctx, u, timedCursor, pageLimit, dto.FeedFilters{}))
			},
		},
		{
			name: "GetOldPosts", nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetOldPosts(mock.Anything, u, timedCursor, pageLimit+1, dto.FeedFilters{}).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetOldPosts(ctx, u, timedCursor, pageLimit, dto.FeedFilters{}))
			},
		},
		{
			name: "GetPopularPosts", nextCursor: popularNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				repo.EXPECT().GetPopularPosts(mock.Anything, u, popularCursor, pageLimit+1, dto.FeedFilters{}).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromPopular(uc.GetPopularPosts(ctx, u, popularCursor, pageLimit, dto.FeedFilters{}))
			},
		},
		{
			name: "GetUserNewPosts", lookupAuthor: true, nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				authorID := postAuthorIDForItems(items)
				repo.EXPECT().GetUserNewPosts(mock.Anything, u, authorID, timedCursor, ([]uuid.UUID)(nil), pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetUserNewPosts(ctx, u, authorUsername, timedCursor, pageLimit))
			},
		},
		{
			name: "GetUserOldPosts", lookupAuthor: true, nextCursor: timedNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				authorID := postAuthorIDForItems(items)
				repo.EXPECT().GetUserOldPosts(mock.Anything, u, authorID, timedCursor, ([]uuid.UUID)(nil), pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromTimed(uc.GetUserOldPosts(ctx, u, authorUsername, timedCursor, pageLimit))
			},
		},
		{
			name: "GetUserPopularPosts", lookupAuthor: true, nextCursor: popularNext,
			expect: func(repo *mock_content_usecase.MockRepository, u *uuid.UUID, items []*dto.PostPreview, err error) {
				authorID := postAuthorIDForItems(items)
				repo.EXPECT().GetUserPopularPosts(mock.Anything, u, authorID, popularCursor, ([]uuid.UUID)(nil), pageLimit+1).Return(items, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (*page, error) {
				return fromPopular(uc.GetUserPopularPosts(ctx, u, authorUsername, popularCursor, pageLimit))
			},
		},
	}
}

func TestContentUsecase_ListPosts_Pagination(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fetched   int
		wantItems int
		wantNext  bool
	}{
		{name: "empty page", fetched: 0, wantItems: 0},
		{name: "last full page", fetched: pageLimit, wantItems: pageLimit},
		{name: "extra item becomes next cursor", fetched: pageLimit + 1, wantItems: pageLimit, wantNext: true},
	}

	for _, m := range listMethods() {
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				repo := mock_content_usecase.NewMockRepository(t)
				identity := mock_content_usecase.NewMockIdentityClient(t)

				items := previews(tt.fetched)
				wantItems := enrichedPreviews(items)

				m.expect(repo, &postUserID, items, nil)
				expectListIdentity(identity, m, items)

				uc := newTestContentUsecase(t, repo, identity)
				got, err := m.call(uc, &postUserID)

				require.NoError(t, err)
				require.Equal(t, wantItems[:tt.wantItems], got.items)

				if tt.wantNext {
					require.Equal(t, m.nextCursor(items[tt.wantItems-1]), got.next)
				} else {
					require.Nil(t, got.next)
				}
			})
		}
	}
}

func TestContentUsecase_ListPosts_FilteredPostsContinuePagination(t *testing.T) {
	t.Parallel()

	for _, m := range listMethods() {
		for _, allFiltered := range []bool{false, true} {
			name := "some filtered"
			if allFiltered {
				name = "all filtered"
			}

			t.Run(m.name+"/"+name, func(t *testing.T) {
				t.Parallel()

				repo := mock_content_usecase.NewMockRepository(t)
				identity := mock_content_usecase.NewMockIdentityClient(t)
				items := previews(pageLimit + 1)
				missingAuthorID := uuid.New()

				for i := range items {
					if allFiltered || i == len(items)-1 {
						items[i].Author.ID = missingAuthorID
					}
				}

				m.expect(repo, &postUserID, items, nil)

				if m.lookupAuthor {
					identity.EXPECT().
						GetUserByUsername(mock.Anything, authorUsername).
						Return(identityUser(postAuthorIDForItems(items)), nil).
						Once()
				}

				users := map[uuid.UUID]*identitycontracts.UserInfo{}
				authorIDs := []uuid.UUID{postAuthorID, missingAuthorID}

				if allFiltered {
					authorIDs = []uuid.UUID{missingAuthorID}
				} else {
					users[postAuthorID] = identityUser(postAuthorID)
				}

				identity.EXPECT().
					GetUsers(mock.Anything, authorIDs).
					Return(users, nil).
					Once()

				uc := newTestContentUsecase(t, repo, identity)
				got, err := m.call(uc, &postUserID)

				require.NoError(t, err)

				if allFiltered {
					require.Empty(t, got.items)
				} else {
					require.Equal(t, enrichedPreviews(items[:pageLimit]), got.items)
				}

				require.Equal(t, m.nextCursor(items[len(items)-1]), got.next)
			})
		}
	}
}

func TestContentUsecase_ListPosts_Anonymous(t *testing.T) {
	t.Parallel()

	for _, m := range listMethods() {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			identity := mock_content_usecase.NewMockIdentityClient(t)

			if !m.requiresAuth {
				items := previews(1)
				m.expect(repo, anonymous, items, nil)
				expectListIdentity(identity, m, items)
			}

			uc := newTestContentUsecase(t, repo, identity)
			got, err := m.call(uc, anonymous)

			if m.requiresAuth {
				require.Nil(t, got)
				require.ErrorIs(t, err, postusecase.ErrUnauthorized)

				return
			}

			require.NoError(t, err)
			require.Len(t, got.items, 1)
		})
	}
}

func TestContentUsecase_ListPosts_Errors(t *testing.T) {
	t.Parallel()

	errTechnical := errors.New("post storage unavailable")

	tests := []struct {
		name    string
		repoErr error
		wantErr error
	}{
		{name: "unknown author", repoErr: models.ErrPostNotFound, wantErr: postusecase.ErrNotFound},
		{name: "storage failure", repoErr: errTechnical, wantErr: errTechnical},
	}

	for _, m := range listMethods() {
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				repo := mock_content_usecase.NewMockRepository(t)
				identity := mock_content_usecase.NewMockIdentityClient(t)

				m.expect(repo, &postUserID, nil, tt.repoErr)
				expectListIdentity(identity, m, nil)

				uc := newTestContentUsecase(t, repo, identity)
				got, err := m.call(uc, &postUserID)

				require.Nil(t, got)
				require.ErrorIs(t, err, tt.wantErr)
			})
		}
	}
}

type testPostTx struct {
	*mock_content_usecase.MockRepository
	publication models.Publication
	recipients  []publication.AudienceRecipient
}

func (tx *testPostTx) LockFirstPublication(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

func (tx *testPostTx) StartPublication(context.Context, uuid.UUID, uuid.UUID) (*models.Publication, error) {
	return &tx.publication, nil
}

func (tx *testPostTx) SavePublicationRecipients(_ context.Context, eventID uuid.UUID, recipients []publication.AudienceRecipient) error {
	if eventID != tx.publication.EventID {
		return errors.New("unexpected publication event")
	}

	tx.recipients = append(tx.recipients, recipients...)
	return nil
}

func expectPostTx(repo *mock_content_usecase.MockRepository, tx postusecase.PostTx) {
	repo.EXPECT().WithinPostTx(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, fn func(postusecase.PostTx) error) error {
		return fn(tx)
	})
}

func TestContentUsecase_CreatePost_Success(t *testing.T) {
	t.Parallel()

	repo := mock_content_usecase.NewMockRepository(t)
	postPublication := models.Publication{EventID: uuid.New(), PublishedAt: time.Now()}
	tx := &testPostTx{MockRepository: repo, publication: postPublication}
	expectPostTx(repo, tx)
	repo.EXPECT().CreatePost(mock.Anything, &postUserID, postModel).Return(postID, nil)

	recipients := []publication.AudienceRecipient{{RecipientID: uuid.New(), AccessibleAtPublication: true}}
	monetization := newMonetizationMock(t)
	monetization.EXPECT().ResolvePublicationAudience(mock.Anything, publication.ResolvePublicationAudienceRequest{AuthorID: postUserID, PublishedAt: postPublication.PublishedAt}, mock.Anything).
		RunAndReturn(func(_ context.Context, _ publication.ResolvePublicationAudienceRequest, save func([]publication.AudienceRecipient) error) error {
			return save(recipients)
		})

	monetization.EXPECT().RegisterAuthorPost(mock.Anything, postUserID, postID).Return(nil).Once()
	uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, monetization)
	got, err := uc.CreatePost(context.Background(), &postUserID, postRequest)

	require.NoError(t, err)
	require.Equal(t, postID, got)
	require.Equal(t, recipients, tx.recipients)
}

func TestContentUsecase_CreatePost_Anonymous(t *testing.T) {
	t.Parallel()

	uc := newTestContentUsecase(t, mock_content_usecase.NewMockRepository(t))

	got, err := uc.CreatePost(context.Background(), anonymous, postRequest)

	require.Equal(t, uuid.Nil, got)
	require.ErrorIs(t, err, postusecase.ErrUnauthorized)
}

func TestContentUsecase_CreatePost_Errors(t *testing.T) {
	t.Parallel()

	errTechnical := errors.New("post storage unavailable")

	tests := []struct {
		name    string
		repoErr error
		wantErr error
	}{
		{name: "reader is not an author", repoErr: models.ErrInvalidAuthorID, wantErr: postusecase.ErrForbidden},
		{name: "invalid fields", repoErr: models.ErrPostValidation, wantErr: postusecase.ErrValidation},
		{name: "unauthorized in storage", repoErr: models.ErrUnauthorized, wantErr: postusecase.ErrUnauthorized},
		{name: "storage failure", repoErr: errTechnical, wantErr: errTechnical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			expectPostTx(repo, &testPostTx{MockRepository: repo})
			repo.EXPECT().CreatePost(mock.Anything, &postUserID, postModel).Return(uuid.Nil, tt.repoErr)

			uc := newTestContentUsecase(t, repo)
			got, err := uc.CreatePost(context.Background(), &postUserID, postRequest)

			require.Equal(t, uuid.Nil, got)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestContentUsecase_GetPost(t *testing.T) {
	t.Parallel()

	errTechnical := errors.New("post storage unavailable")

	post := &dto.PostInfo{
		ID:     postID,
		Author: dto.AuthorResponse{ID: postAuthorID},
		Title:  "Мой первый пост",
	}

	tests := []struct {
		name    string
		userID  *uuid.UUID
		post    *dto.PostInfo
		repoErr error
		wantErr error
	}{
		{name: "authorized viewer", userID: &postUserID, post: post},
		{name: "anonymous viewer", userID: anonymous, post: post},
		{name: "hidden or unknown post", userID: &postUserID, repoErr: models.ErrPostNotFound, wantErr: postusecase.ErrNotFound},
		{name: "storage failure", userID: &postUserID, repoErr: errTechnical, wantErr: errTechnical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			identity := mock_content_usecase.NewMockIdentityClient(t)

			var repoPost *dto.PostInfo
			if tt.post != nil {
				postCopy := *tt.post
				repoPost = &postCopy
			}

			repo.EXPECT().
				GetPost(mock.Anything, tt.userID, ([]uuid.UUID)(nil), postID).
				Return(repoPost, tt.repoErr)

			if tt.repoErr == nil {
				identity.EXPECT().
					GetUsers(mock.Anything, []uuid.UUID{postAuthorID}).
					Return(map[uuid.UUID]*identitycontracts.UserInfo{
						postAuthorID: identityUser(postAuthorID),
					}, nil).
					Once()
			}

			uc := newTestContentUsecase(t, repo, identity)
			got, err := uc.GetPost(context.Background(), tt.userID, postID)

			if tt.wantErr != nil {
				require.Nil(t, got)
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
			require.Same(t, repoPost, got)
			require.Equal(t, dto.AuthorResponse{
				ID:       postAuthorID,
				Username: authorUsername,
				Nickname: "Иван",
			}, got.Author)
		})
	}
}

func TestContentUsecase_GetPost_AccessibleSkipsCheckAccess(t *testing.T) {
	t.Parallel()

	post := &dto.PostInfo{
		ID:     postID,
		Author: dto.AuthorResponse{ID: postAuthorID},
		Title:  "Открытый пост",
	}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		GetPost(mock.Anything, &postUserID, ([]uuid.UUID)(nil), postID).
		Return(post, nil).
		Once()
	identity := mock_content_usecase.NewMockIdentityClient(t)
	identity.EXPECT().
		GetUsers(mock.Anything, []uuid.UUID{postAuthorID}).
		Return(map[uuid.UUID]*identitycontracts.UserInfo{
			postAuthorID: identityUser(postAuthorID),
		}, nil).
		Once()

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		ListAccessibleTiers(mock.Anything, &postUserID).
		Return(([]uuid.UUID)(nil), nil).
		Once()

	uc := newTestContentUsecaseWithDeps(repo, identity, monetization)

	got, err := uc.GetPost(context.Background(), &postUserID, postID)

	require.NoError(t, err)
	require.Nil(t, got.AccessRestriction)
}

func TestContentUsecase_GetPost_LockedExplainsAccess(t *testing.T) {
	t.Parallel()

	tierID := uuid.New()
	post := &dto.PostInfo{
		ID:     postID,
		Author: dto.AuthorResponse{ID: postAuthorID},
		Title:  "Платный пост",
		Locked: true,
	}

	repo := mock_content_usecase.NewMockRepository(t)
	repo.EXPECT().
		GetPost(mock.Anything, &postUserID, ([]uuid.UUID)(nil), postID).
		Return(post, nil).
		Once()
	repo.EXPECT().
		GetPostAccessRequirements(mock.Anything, []uuid.UUID{postID}).
		Return(map[uuid.UUID]*uuid.UUID{postID: &tierID}, nil).
		Once()

	identity := mock_content_usecase.NewMockIdentityClient(t)
	identity.EXPECT().
		GetUsers(mock.Anything, []uuid.UUID{postAuthorID}).
		Return(map[uuid.UUID]*identitycontracts.UserInfo{
			postAuthorID: identityUser(postAuthorID),
		}, nil).
		Once()

	decision := monetizationcontracts.AccessDecision{
		Allowed: false,
		Restriction: &monetizationcontracts.AccessRestriction{
			Reason: "subscription_required",
			RequiredTier: monetizationcontracts.SubscriptionTierReference{
				ID:     tierID,
				Name:   "Silver",
				Status: "open",
			},
			LowestAvailablePriceMinor: 50000,
			Currency:                  "RUB",
		},
	}

	monetization := mock_content_usecase.NewMockMonetizationClient(t)
	monetization.EXPECT().
		ListAccessibleTiers(mock.Anything, &postUserID).
		Return(([]uuid.UUID)(nil), nil).
		Once()
	monetization.EXPECT().
		CheckAccess(mock.Anything, &postUserID,
			mock.MatchedBy(func(queries []monetizationcontracts.AccessQuery) bool {
				return len(queries) == 1 &&
					queries[0].PostID == postID &&
					queries[0].AuthorID == postAuthorID &&
					queries[0].RequiredTierID == tierID
			}),
			true,
		).
		Return(map[uuid.UUID]monetizationcontracts.AccessDecision{postID: decision}, nil).
		Once()

	uc := newTestContentUsecaseWithDeps(repo, identity, monetization)

	got, err := uc.GetPost(context.Background(), &postUserID, postID)

	require.NoError(t, err)
	require.NotNil(t, got.AccessRestriction)
	require.Equal(t, "RUB", got.AccessRestriction.Currency)
	require.Equal(t, tierID, got.AccessRestriction.RequiredTier.ID)
}

func TestContentUsecase_GetUserPosts_UnknownUsername(t *testing.T) {
	t.Parallel()

	for _, m := range listMethods() {
		if !m.lookupAuthor {
			continue
		}

		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			identity := mock_content_usecase.NewMockIdentityClient(t)

			identity.EXPECT().
				GetUserByUsername(mock.Anything, authorUsername).
				Return(&identitycontracts.UserInfo{}, identitycontracts.ErrUserNotFound).
				Once()

			uc := newTestContentUsecase(t, repo, identity)
			got, err := m.call(uc, &postUserID)

			require.Nil(t, got)
			require.ErrorIs(t, err, postusecase.ErrNotFound)
		})
	}
}

func TestContentUsecase_UpdatePost(t *testing.T) {
	t.Parallel()

	errTechnical := errors.New("post storage unavailable")
	updated := models.Post{
		ID:         postID,
		Title:      postModel.Title,
		Body:       postModel.Body,
		SearchText: postModel.SearchText,
		Status:     postModel.Status,
		Access:     models.PostAccess{Schedule: []models.AccessStage{}},
	}

	tests := []struct {
		name    string
		repoErr error
		wantErr error
	}{
		{name: "actual version"},
		{name: "stale version", repoErr: models.ErrPostConflict, wantErr: postusecase.ErrConflict},
		{name: "foreign or unknown post", repoErr: models.ErrPostNotFound, wantErr: postusecase.ErrNotFound},
		{name: "invalid fields", repoErr: models.ErrPostValidation, wantErr: postusecase.ErrValidation},
		{name: "storage failure", repoErr: errTechnical, wantErr: errTechnical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			expectPostTx(repo, &testPostTx{MockRepository: repo})
			repo.EXPECT().
				GetPostAccess(mock.Anything, &postUserID, postID).
				Return(&models.PostAccess{Schedule: []models.AccessStage{}}, nil).
				Once()
			repo.EXPECT().UpdatePost(mock.Anything, &postUserID, updated, postTime).Return(nil, tt.repoErr)

			monetization := newMonetizationMock(t)
			if tt.repoErr == nil {
				monetization.EXPECT().RegisterAuthorPost(mock.Anything, postUserID, postID).Return(nil).Once()
			}
			uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, monetization)
			err := uc.UpdatePost(context.Background(), &postUserID, postID, postRequest, postTime)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
		})
	}
}

func TestContentUsecase_UpdatePost_Anonymous(t *testing.T) {
	t.Parallel()

	uc := newTestContentUsecase(t, mock_content_usecase.NewMockRepository(t))

	err := uc.UpdatePost(context.Background(), anonymous, postID, postRequest, postTime)

	require.ErrorIs(t, err, postusecase.ErrUnauthorized)
}

func TestContentUsecase_DeletePost(t *testing.T) {
	t.Parallel()

	errTechnical := errors.New("post storage unavailable")

	tests := []struct {
		name    string
		repoErr error
		wantErr error
	}{
		{name: "own post"},
		{name: "foreign or unknown post", repoErr: models.ErrPostNotFound, wantErr: postusecase.ErrNotFound},
		{name: "storage failure", repoErr: errTechnical, wantErr: errTechnical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			repo := mock_content_usecase.NewMockRepository(t)
			repo.EXPECT().DeletePost(mock.Anything, &postUserID, postID).Return(nil, tt.repoErr)

			uc := newTestContentUsecase(t, repo)
			err := uc.DeletePost(context.Background(), &postUserID, postID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)

				return
			}

			require.NoError(t, err)
		})
	}
}

func TestContentUsecase_DeletePost_Anonymous(t *testing.T) {
	t.Parallel()

	uc := newTestContentUsecase(t, mock_content_usecase.NewMockRepository(t))

	err := uc.DeletePost(context.Background(), anonymous, postID)

	require.ErrorIs(t, err, postusecase.ErrUnauthorized)
}

type likeMethod struct {
	name   string
	expect func(repo *mock_content_usecase.MockRepository, likes int64, err error)
	call   func(uc *postusecase.ContentUsecase, userID *uuid.UUID) (int64, error)
}

func likeMethods() []likeMethod {
	ctx := context.Background()

	return []likeMethod{
		{
			name: "LikePost",
			expect: func(repo *mock_content_usecase.MockRepository, likes int64, err error) {
				repo.EXPECT().LikePost(mock.Anything, &postUserID, ([]uuid.UUID)(nil), postID).Return(likes, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (int64, error) {
				return uc.LikePost(ctx, u, postID)
			},
		},
		{
			name: "DeletePostLike",
			expect: func(repo *mock_content_usecase.MockRepository, likes int64, err error) {
				repo.EXPECT().DeletePostLike(mock.Anything, &postUserID, postID).Return(likes, err)
			},
			call: func(uc *postusecase.ContentUsecase, u *uuid.UUID) (int64, error) {
				return uc.DeletePostLike(ctx, u, postID)
			},
		},
	}
}

func TestContentUsecase_Likes(t *testing.T) {
	t.Parallel()

	errTechnical := errors.New("post storage unavailable")
	tests := []struct {
		name      string
		repoLikes int64
		repoErr   error
		wantLikes int64
		wantErr   error
	}{
		{name: "returns actual likes count", repoLikes: 13, wantLikes: 13},
		{name: "unavailable post", repoErr: models.ErrPostNotFound, wantErr: postusecase.ErrNotFound},
		{name: "storage failure", repoErr: errTechnical, wantErr: errTechnical},
	}
	for _, m := range likeMethods() {
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				repo := mock_content_usecase.NewMockRepository(t)
				m.expect(repo, tt.repoLikes, tt.repoErr)

				uc := newTestContentUsecase(t, repo)
				got, err := m.call(uc, &postUserID)

				require.Equal(t, tt.wantLikes, got)
				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)

					return
				}
				require.NoError(t, err)
			})
		}
	}
}

func TestContentUsecase_Likes_Anonymous(t *testing.T) {
	t.Parallel()

	for _, m := range likeMethods() {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()

			uc := newTestContentUsecase(t, mock_content_usecase.NewMockRepository(t))

			got, err := m.call(uc, anonymous)

			require.Zero(t, got)
			require.ErrorIs(t, err, postusecase.ErrUnauthorized)
		})
	}
}

func newTestContentUsecase(t *testing.T, repo postusecase.Repository, identities ...postusecase.IdentityClient) *postusecase.ContentUsecase {
	return newTestContentUsecaseWithMedia(t, repo, nil, identities...)
}

func newTestContentUsecaseWithMedia(
	t *testing.T,
	repo postusecase.Repository,
	media postusecase.MediaStorage,
	identities ...postusecase.IdentityClient,
) *postusecase.ContentUsecase {
	s, err := sanitizer.NewSanitizer(sanitizer.DefaultConfig())
	if err != nil {
		panic(err)
	}

	var identity postusecase.IdentityClient
	if len(identities) > 0 {
		identity = identities[0]
	}

	return postusecase.New(
		repo,
		identity,
		newMonetizationMock(t),
		s,
		testutils.SetupValidator(),
		defaultTestLimits(),
		media,
		testutils.SetupLogger(),
	)
}

func TestContentUsecase_CreatePost_RegistrationFailure(t *testing.T) {
	repo := mock_content_usecase.NewMockRepository(t)
	expectPostTx(repo, &testPostTx{MockRepository: repo, publication: models.Publication{EventID: uuid.New(), PublishedAt: time.Now()}})
	repo.EXPECT().CreatePost(mock.Anything, &postUserID, postModel).Return(postID, nil).Once()
	monetization := newMonetizationMock(t)
	monetization.EXPECT().ResolvePublicationAudience(mock.Anything, mock.MatchedBy(func(request publication.ResolvePublicationAudienceRequest) bool {
		return request.AuthorID == postUserID && request.RequiredTierID == nil
	}), mock.Anything).Return(nil).Once()
	monetization.EXPECT().RegisterAuthorPost(mock.Anything, postUserID, postID).Return(context.DeadlineExceeded).Once()
	uc := newTestContentUsecaseWithDeps(repo, stubIdentityClient{}, monetization)

	got, err := uc.CreatePost(t.Context(), &postUserID, postRequest)
	require.NoError(t, err)
	require.Equal(t, postID, got)
}
