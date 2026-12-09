package handlers_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	handlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http/mock_delivery_http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	contentusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	defaultLimit   = 20
	authorUsername = "ivan001"
)

var (
	postUserID   = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	postAuthorID = uuid.MustParse("00000000-0000-4000-8000-000000000002")
	postID       = uuid.MustParse("00000000-0000-4000-8000-000000000101")
	postTime     = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	anonymous    = (*uuid.UUID)(nil)
	technicalErr = errors.New("post storage unavailable")

	postRequest  = dto.PostRequest{Title: "Мой первый пост", Body: "Текст поста", Status: "published"}
	editRequest  = dto.PostRequest{Title: "Мой первый пост", Body: "Текст поста", Status: "published", LastUpdatedAt: &postTime}
	postJSON     = `{"title":"Мой первый пост","body":"Текст поста","status":"published"}`
	editPostJSON = `{"title":"Мой первый пост","body":"Текст поста","status":"published","last_updated_at":"2026-09-01T12:00:00Z"}`
)

type listEndpoint struct {
	name   string
	target string
	kind   cursorKind
	expect func(uc *mock_delivery_http.MockContentUsecase, userID *uuid.UUID, rawCursor string, limit int) *mock.Call
}

func listEndpoints() []listEndpoint {
	return []listEndpoint{
		{
			name: "feed new", target: "/feed?sort=new", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetNewPosts(mock.Anything, u, timed(raw), limit, dto.FeedFilters{}).Call
			},
		},
		{
			name: "feed old", target: "/feed?sort=old", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetOldPosts(mock.Anything, u, timed(raw), limit, dto.FeedFilters{}).Call
			},
		},
		{
			name: "feed popular", target: "/feed?sort=popular", kind: popularKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetPopularPosts(mock.Anything, u, popular(raw), limit, dto.FeedFilters{}).Call
			},
		},
		{
			name: "user new", target: "/users/" + authorUsername + "/posts?sort=new", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetUserNewPosts(mock.Anything, u, authorUsername, timed(raw), limit).Call
			},
		},
		{
			name: "user old", target: "/users/" + authorUsername + "/posts?sort=old", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetUserOldPosts(mock.Anything, u, authorUsername, timed(raw), limit).Call
			},
		},
		{
			name: "user popular", target: "/users/" + authorUsername + "/posts?sort=popular", kind: popularKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetUserPopularPosts(mock.Anything, u, authorUsername, popular(raw), limit).Call
			},
		},
		{
			name: "my new posts", target: "/profile/me/posts?sort=new", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetMyNewPosts(mock.Anything, u, timed(raw), limit).Call
			},
		},
		{
			name: "my old posts", target: "/profile/me/posts?sort=old", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetMyOldPosts(mock.Anything, u, timed(raw), limit).Call
			},
		},
		{
			name: "my popular posts", target: "/profile/me/posts?sort=popular", kind: popularKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetMyPopularPosts(mock.Anything, u, popular(raw), limit).Call
			},
		},
		{
			name: "my new drafts", target: "/profile/me/drafts?sort=new", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetMyNewDrafts(mock.Anything, u, timed(raw), limit).Call
			},
		},
		{
			name: "my old drafts", target: "/profile/me/drafts?sort=old", kind: timedKind,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID, raw string, limit int) *mock.Call {
				return uc.EXPECT().GetMyOldDrafts(mock.Anything, u, timed(raw), limit).Call
			},
		},
	}
}

func TestPostHandler_List_Pages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		withNext bool
	}{
		{name: "page with next cursor", withNext: true},
		{name: "last page"},
	}
	for _, e := range listEndpoints() {
		for _, tt := range tests {
			t.Run(e.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				items := previews(2)
				var next any
				if tt.withNext {
					next = nextCursor(e.kind, items[1])
				}
				router, uc := newRouter(t)
				e.expect(uc, &postUserID, "", defaultLimit).Return(pageOf(e.kind, items, next), nil)

				rec := serve(router, newRequest(http.MethodGet, e.target, "", &postUserID))

				require.Equal(t, http.StatusOK, rec.Code)
				got := testutils.DecodeJSON[dto.PostsPageResponse](t, rec)
				require.Equal(t, items, got.Items)
				if tt.withNext {
					require.NotNil(t, got.NextCursor)
					require.Equal(t, encodeCursor(t, next), *got.NextCursor)
				} else {
					require.Nil(t, got.NextCursor)
				}
			})
		}
	}
}

func TestPostHandler_List_CoverURL(t *testing.T) {
	t.Parallel()

	coverID := attachmentID
	wantURL := "/api/attachments/" + coverID.String()

	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			items := previews(3)
			items[0].CoverMediaID = &coverID
			items[1].CoverMediaID = &coverID
			items[1].Locked = true

			router, uc := newRouter(t)
			e.expect(uc, &postUserID, "", defaultLimit).Return(pageOf(e.kind, items, nil), nil)

			rec := serve(router, newRequest(http.MethodGet, e.target, "", &postUserID))

			require.Equal(t, http.StatusOK, rec.Code)

			got := testutils.DecodeJSON[dto.PostsPageResponse](t, rec)
			require.Len(t, got.Items, 3)
			require.NotNil(t, got.Items[0].CoverURL)
			require.Equal(t, wantURL, *got.Items[0].CoverURL)
			require.NotNil(t, got.Items[1].CoverURL)
			require.Equal(t, wantURL, *got.Items[1].CoverURL)
			require.Nil(t, got.Items[2].CoverURL)
		})
	}
}

func TestPostHandler_Feed_AccessibleOnly(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		target   string
		want     bool
		wantCode int
	}{
		{name: "true enables filter", target: "/feed?sort=new&accessible_only=true", want: true, wantCode: http.StatusOK},
		{name: "false equals disabled", target: "/feed?sort=new&accessible_only=false", wantCode: http.StatusOK},
		{name: "absent", target: "/feed?sort=new", wantCode: http.StatusOK},
		{name: "repeated", target: "/feed?sort=new&accessible_only=true&accessible_only=false", wantCode: http.StatusBadRequest},
		{name: "invalid value", target: "/feed?sort=new&accessible_only=yes", wantCode: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			if tt.wantCode == http.StatusOK {
				uc.EXPECT().
					GetNewPosts(mock.Anything, &postUserID, timed(""), defaultLimit, mock.MatchedBy(func(f dto.FeedFilters) bool {
						return f.AccessibleOnly == tt.want
					})).
					Return(&dto.TimedPostsPage{Items: previews(1)}, nil).
					Once()
			}

			rec := serve(router, newRequest(http.MethodGet, tt.target, "", &postUserID))

			require.Equal(t, tt.wantCode, rec.Code)
		})
	}
}

func TestPostHandler_List_CursorAndLimit(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			cursor := validCursor(t, e.kind)
			router, uc := newRouter(t)
			e.expect(uc, &postUserID, cursor, 5).Return(pageOf(e.kind, previews(1), nil), nil)

			rec := serve(router, newRequest(http.MethodGet, e.target+"&limit=5&cursor="+cursor, "", &postUserID))

			require.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

func TestPostHandler_List_LimitOutOfRange(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		for _, limit := range []string{"0", "-1", "51", "много"} {
			t.Run(e.name+"/"+limit, func(t *testing.T) {
				t.Parallel()

				router, uc := newRouter(t)
				e.expect(uc, &postUserID, "", defaultLimit).Return(pageOf(e.kind, previews(0), nil), nil)

				rec := serve(router, newRequest(http.MethodGet, e.target+"&limit="+limit, "", &postUserID))

				require.Equal(t, http.StatusOK, rec.Code)
			})
		}
	}
}

func TestPostHandler_List_Anonymous(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			e.expect(uc, anonymous, "", defaultLimit).Return(pageOf(e.kind, previews(1), nil), nil)

			rec := serve(router, newRequest(http.MethodGet, e.target, "", anonymous))

			require.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

func TestPostHandler_List_InvalidCursor(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		cursors := map[string]string{
			"not base64":       "not*base64!",
			"not json":         "bm90LWpzb24",
			"other sort order": otherKindCursor(t, e.kind),
		}
		for name, cursor := range cursors {
			t.Run(e.name+"/"+name, func(t *testing.T) {
				t.Parallel()

				router, _ := newRouter(t)

				rec := serve(router, newRequest(http.MethodGet, e.target+"&cursor="+cursor, "", &postUserID))

				require.Equal(t, http.StatusBadRequest, rec.Code)
			})
		}
	}
}

func TestPostHandler_List_InvalidNextCursor(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			zeroCursor := map[cursorKind]any{timedKind: &dto.TimedPostsCursor{}, popularKind: &dto.PopularPostsCursor{}}
			router, uc := newRouter(t)
			e.expect(uc, &postUserID, "", defaultLimit).Return(pageOf(e.kind, previews(1), zeroCursor[e.kind]), nil)

			rec := serve(router, newRequest(http.MethodGet, e.target, "", &postUserID))

			require.Equal(t, http.StatusInternalServerError, rec.Code)
		})
	}
}

func TestPostHandler_List_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "anonymous on private list", ucErr: contentusecase.ErrUnauthorized, wantStatus: http.StatusUnauthorized},
		{name: "unknown author", ucErr: contentusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "storage failure", ucErr: technicalErr, wantStatus: http.StatusInternalServerError},
	}
	for _, e := range listEndpoints() {
		for _, tt := range tests {
			t.Run(e.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				router, uc := newRouter(t)
				e.expect(uc, &postUserID, "", defaultLimit).Return(nil, wrapped(tt.ucErr))

				rec := serve(router, newRequest(http.MethodGet, e.target, "", &postUserID))

				require.Equal(t, tt.wantStatus, rec.Code)
			})
		}
	}
}

func TestPostHandler_List_InvalidSort(t *testing.T) {
	t.Parallel()

	targets := []string{
		"/feed",
		"/feed?sort=top",
		"/users/" + authorUsername + "/posts",
		"/users/" + authorUsername + "/posts?sort=top",
		"/profile/me/posts",
		"/profile/me/posts?sort=top",
		"/profile/me/drafts?sort=popular",
	}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			rec := serve(router, newRequest(http.MethodGet, target, "", &postUserID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestPostHandler_UserPosts_EmptyUsername(t *testing.T) {
	t.Parallel()

	h := handlers.NewPostHandler(mock_delivery_http.NewMockContentUsecase(t), testutils.SetupValidator(), testutils.SetupLogger(), attachmentBase)
	rec := httptest.NewRecorder()

	h.UserPosts(rec, httptest.NewRequest(http.MethodGet, "/users//posts?sort=new", nil))

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPostHandler_ViewPost_Success(t *testing.T) {
	t.Parallel()

	post := &dto.PostInfo{
		ID:          postID,
		Author:      dto.AuthorResponse{ID: postAuthorID, Username: authorUsername, Nickname: "Иван"},
		Title:       "Мой первый пост",
		Body:        "Текст поста",
		Status:      "published",
		PublishedAt: &postTime,
		CreatedAt:   postTime,
		UpdatedAt:   postTime,
		LikesCount:  12,
		LikedByUser: true,
	}
	tests := []struct {
		name   string
		userID *uuid.UUID
	}{
		{name: "authorized viewer", userID: &postUserID},
		{name: "anonymous viewer", userID: anonymous},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().GetPost(mock.Anything, tt.userID, postID).Return(post, nil)

			rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String(), "", tt.userID))

			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, *post, testutils.DecodeJSON[dto.PostInfo](t, rec))
		})
	}
}

func TestPostHandler_ViewPost_AttachmentURLs(t *testing.T) {
	t.Parallel()

	post := &dto.PostInfo{
		ID:     postID,
		Author: dto.AuthorResponse{ID: postAuthorID},
		Title:  "Пост с вложением",
		Body:   `<p>Текст</p><figure data-attachment-id="` + attachmentID.String() + `"></figure>`,
		Status: "published",
		Attachments: []*dto.Attachment{
			{
				ID:        attachmentID,
				MediaType: dto.AttachmentTypeImage,
				MimeType:  "image/png",
				Name:      "cat.png",
				SizeBytes: 10,
			},
		},
	}

	router, uc := newRouter(t)
	uc.EXPECT().GetPost(mock.Anything, anonymous, postID).Return(post, nil)

	rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String(), "", anonymous))

	require.Equal(t, http.StatusOK, rec.Code)

	got := testutils.DecodeJSON[dto.PostInfo](t, rec)
	require.Len(t, got.Attachments, 1)
	require.Equal(t, "/api/attachments/"+attachmentID.String(), got.Attachments[0].URL)
}

func TestPostHandler_ViewPost_CoverURL(t *testing.T) {
	t.Parallel()

	coverURL := "/api/attachments/" + attachmentID.String()
	coverID := attachmentID

	tests := []struct {
		name      string
		locked    bool
		coverID   *uuid.UUID
		wantCover *string
	}{
		{name: "no cover", wantCover: nil},
		{name: "open post", coverID: &coverID, wantCover: &coverURL},
		{name: "locked post keeps cover", locked: true, coverID: &coverID, wantCover: &coverURL},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			post := &dto.PostInfo{
				ID:           postID,
				Author:       dto.AuthorResponse{ID: postAuthorID},
				Title:        "Пост",
				Status:       "published",
				Locked:       tt.locked,
				Attachments:  []*dto.Attachment{},
				CoverMediaID: tt.coverID,
			}

			router, uc := newRouter(t)
			uc.EXPECT().GetPost(mock.Anything, anonymous, postID).Return(post, nil)

			rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String(), "", anonymous))

			require.Equal(t, http.StatusOK, rec.Code)

			rawBody := rec.Body.String()
			got := testutils.DecodeJSON[dto.PostInfo](t, rec)
			if tt.wantCover == nil {
				require.Nil(t, got.CoverURL)
				require.Contains(t, rawBody, `"cover_url":null`)

				return
			}

			require.NotNil(t, got.CoverURL)
			require.Equal(t, *tt.wantCover, *got.CoverURL)
		})
	}
}

func TestPostHandler_ErrorStatuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "conflict", ucErr: contentusecase.ErrConflict, wantStatus: http.StatusConflict},
		{name: "forbidden", ucErr: contentusecase.ErrForbidden, wantStatus: http.StatusForbidden},
		{name: "unauthorized", ucErr: contentusecase.ErrUnauthorized, wantStatus: http.StatusUnauthorized},
		{name: "not found", ucErr: contentusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "usecase validation", ucErr: contentusecase.ErrValidation, wantStatus: http.StatusBadRequest},
		{name: "request validation", ucErr: validator.ErrValidation, wantStatus: http.StatusBadRequest},
		{name: "storage failure", ucErr: technicalErr, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().GetPost(mock.Anything, &postUserID, postID).Return(nil, wrapped(tt.ucErr))

			rec := serve(router, newRequest(http.MethodGet, "/posts/"+postID.String(), "", &postUserID))

			require.Equal(t, tt.wantStatus, rec.Code)
			require.NotEmpty(t, testutils.DecodeJSON[response.ErrorResponse](t, rec).Error)
		})
	}
}

func TestPostHandler_InvalidPostID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		method string
		target string
		body   string
	}{
		{method: http.MethodGet, target: "/posts/not-a-uuid"},
		{method: http.MethodPut, target: "/posts/not-a-uuid", body: editPostJSON},
		{method: http.MethodDelete, target: "/posts/not-a-uuid"},
		{method: http.MethodPost, target: "/posts/not-a-uuid/like"},
		{method: http.MethodDelete, target: "/posts/not-a-uuid/like"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			rec := serve(router, newRequest(tt.method, tt.target, tt.body, &postUserID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestPostHandler_NewPost_Success(t *testing.T) {
	t.Parallel()

	router, uc := newRouter(t)
	uc.EXPECT().CreatePost(mock.Anything, &postUserID, postRequest).Return(postID, nil)

	rec := serve(router, newRequest(http.MethodPost, "/posts", postJSON, &postUserID))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, dto.CreatePostResponse{ID: postID}, testutils.DecodeJSON[dto.CreatePostResponse](t, rec))
}

func TestPostHandler_NewPost_TitleInjectionIsValue(t *testing.T) {
	t.Parallel()

	title := "'; DROP TABLE post; --"
	req := dto.PostRequest{Title: title, Body: "Текст", Status: "draft"}
	router, uc := newRouter(t)
	uc.EXPECT().CreatePost(mock.Anything, &postUserID, req).Return(postID, nil)

	rec := serve(router, newRequest(
		http.MethodPost,
		"/posts",
		`{"title":"'; DROP TABLE post; --","body":"Текст","status":"draft"}`,
		&postUserID,
	))

	require.Equal(t, http.StatusOK, rec.Code)
}

func invalidPostBodies() map[string]string {
	return map[string]string{
		"malformed json":           `{"title":`,
		"wrong type":               `{"title":1,"body":"Текст поста","status":"published"}`,
		"empty title":              `{"title":"","body":"Текст поста","status":"published"}`,
		"title contains null byte": `{"title":"title\u0000text","body":"Текст поста","status":"published"}`,
		"blank title":              `{"title":"   ","body":"Текст поста","status":"published"}`,
		"too long title":           `{"title":"` + strings.Repeat("я", 256) + `","body":"Текст поста","status":"published"}`,
		"empty body":               `{"title":"Мой первый пост","body":"","status":"published"}`,
		"unknown status":           `{"title":"Мой первый пост","body":"Текст поста","status":"deleted"}`,
		"missing status":           `{"title":"Мой первый пост","body":"Текст поста"}`,
		"empty json body":          ``,
	}
}

func TestPostHandler_NewPost_InvalidRequest(t *testing.T) {
	t.Parallel()

	for name, body := range invalidPostBodies() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			rec := serve(router, newRequest(http.MethodPost, "/posts", body, &postUserID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestPostHandler_NewPost_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		userID     *uuid.UUID
		ucErr      error
		wantStatus int
	}{
		{name: "anonymous user", userID: anonymous, ucErr: contentusecase.ErrUnauthorized, wantStatus: http.StatusUnauthorized},
		{name: "reader is not an author", userID: &postUserID, ucErr: contentusecase.ErrForbidden, wantStatus: http.StatusForbidden},
		{name: "storage failure", userID: &postUserID, ucErr: technicalErr, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().CreatePost(mock.Anything, tt.userID, postRequest).Return(uuid.Nil, wrapped(tt.ucErr))

			rec := serve(router, newRequest(http.MethodPost, "/posts", postJSON, tt.userID))

			require.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestPostHandler_EditPost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "actual version", wantStatus: http.StatusOK},
		{name: "stale version", ucErr: contentusecase.ErrConflict, wantStatus: http.StatusConflict},
		{name: "foreign or unknown post", ucErr: contentusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "storage failure", ucErr: technicalErr, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var ucErr error
			if tt.ucErr != nil {
				ucErr = wrapped(tt.ucErr)
			}
			router, uc := newRouter(t)
			uc.EXPECT().UpdatePost(mock.Anything, &postUserID, postID, editRequest, postTime).Return(ucErr)

			rec := serve(router, newRequest(http.MethodPut, "/posts/"+postID.String(), editPostJSON, &postUserID))

			require.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestPostHandler_EditPost_InvalidRequest(t *testing.T) {
	t.Parallel()

	bodies := invalidPostBodies()
	bodies["missing last_updated_at"] = postJSON
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			rec := serve(router, newRequest(http.MethodPut, "/posts/"+postID.String(), body, &postUserID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

const coverIDJSON = "0b1608ac-559b-46a4-9fa4-86dec936b509"

var coverMediaID = uuid.MustParse(coverIDJSON)

func coverMatches(got dto.Optional[uuid.UUID], wantSet bool, wantID *uuid.UUID) bool {
	if got.Set != wantSet {
		return false
	}

	if wantID == nil {
		return got.Value == nil
	}

	return got.Value != nil && *got.Value == *wantID
}

func TestPostHandler_NewPost_CoverID(t *testing.T) {
	t.Parallel()

	const base = `{"title":"Мой первый пост","body":"Текст поста","status":"published"`

	tests := []struct {
		name    string
		body    string
		wantSet bool
		wantID  *uuid.UUID
	}{
		{name: "field is absent", body: base + `}`},
		{name: "explicit null", body: base + `,"cover_id":null}`, wantSet: true},
		{name: "uuid value", body: base + `,"cover_id":"` + coverIDJSON + `"}`, wantSet: true, wantID: &coverMediaID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().
				CreatePost(mock.Anything, &postUserID, mock.MatchedBy(func(p dto.PostRequest) bool {
					return coverMatches(p.CoverID, tt.wantSet, tt.wantID)
				})).
				Return(postID, nil).
				Once()

			rec := serve(router, newRequest(http.MethodPost, "/posts", tt.body, &postUserID))

			require.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

func TestPostHandler_EditPost_CoverID(t *testing.T) {
	t.Parallel()

	const base = `{"title":"Мой первый пост","body":"Текст поста","status":"published","last_updated_at":"2026-09-01T12:00:00Z"`

	tests := []struct {
		name    string
		body    string
		wantSet bool
		wantID  *uuid.UUID
	}{
		{name: "field is absent", body: base + `}`},
		{name: "explicit null", body: base + `,"cover_id":null}`, wantSet: true},
		{name: "uuid value", body: base + `,"cover_id":"` + coverIDJSON + `"}`, wantSet: true, wantID: &coverMediaID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().
				UpdatePost(mock.Anything, &postUserID, postID, mock.MatchedBy(func(p dto.PostRequest) bool {
					return coverMatches(p.CoverID, tt.wantSet, tt.wantID)
				}), postTime).
				Return(nil).
				Once()

			rec := serve(router, newRequest(http.MethodPut, "/posts/"+postID.String(), tt.body, &postUserID))

			require.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

func TestPostHandler_InvalidCoverID(t *testing.T) {
	t.Parallel()

	bodies := map[string]string{
		"not a uuid": `"cover_id":"nope"`,
		"wrong type": `"cover_id":42`,
		"empty uuid": `"cover_id":"00000000-0000-0000-0000-000000000000"`,
	}
	for name, cover := range bodies {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			createBody := `{"title":"Мой первый пост","body":"Текст поста","status":"published",` + cover + `}`
			editBody := `{"title":"Мой первый пост","body":"Текст поста","status":"published","last_updated_at":"2026-09-01T12:00:00Z",` + cover + `}`

			require.Equal(t, http.StatusBadRequest, serve(router, newRequest(http.MethodPost, "/posts", createBody, &postUserID)).Code)
			require.Equal(t, http.StatusBadRequest, serve(router, newRequest(http.MethodPut, "/posts/"+postID.String(), editBody, &postUserID)).Code)
		})
	}
}

func TestPostHandler_DeletePost(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		userID     *uuid.UUID
		ucErr      error
		wantStatus int
	}{
		{name: "own post", userID: &postUserID, wantStatus: http.StatusOK},
		{name: "anonymous user", userID: anonymous, ucErr: contentusecase.ErrUnauthorized, wantStatus: http.StatusUnauthorized},
		{name: "foreign or unknown post", userID: &postUserID, ucErr: contentusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "storage failure", userID: &postUserID, ucErr: technicalErr, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var ucErr error
			if tt.ucErr != nil {
				ucErr = wrapped(tt.ucErr)
			}
			router, uc := newRouter(t)
			uc.EXPECT().DeletePost(mock.Anything, tt.userID, postID).Return(ucErr)

			rec := serve(router, newRequest(http.MethodDelete, "/posts/"+postID.String(), "", tt.userID))

			require.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

type likeEndpoint struct {
	name      string
	method    string
	likedByMe bool
	expect    func(uc *mock_delivery_http.MockContentUsecase, userID *uuid.UUID) *mock.Call
}

func likeEndpoints() []likeEndpoint {
	return []likeEndpoint{
		{
			name: "like", method: http.MethodPost, likedByMe: true,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID) *mock.Call {
				return uc.EXPECT().LikePost(mock.Anything, u, postID).Call
			},
		},
		{
			name: "unlike", method: http.MethodDelete,
			expect: func(uc *mock_delivery_http.MockContentUsecase, u *uuid.UUID) *mock.Call {
				return uc.EXPECT().DeletePostLike(mock.Anything, u, postID).Call
			},
		},
	}
}

func TestPostHandler_Likes_Success(t *testing.T) {
	t.Parallel()

	for _, e := range likeEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			e.expect(uc, &postUserID).Return(int64(13), nil)

			rec := serve(router, newRequest(e.method, "/posts/"+postID.String()+"/like", "", &postUserID))

			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t,
				dto.PostLikeResponse{LikesCount: 13, LikedByUser: e.likedByMe},
				testutils.DecodeJSON[dto.PostLikeResponse](t, rec),
			)
		})
	}
}

func TestPostHandler_Likes_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		userID     *uuid.UUID
		ucErr      error
		wantStatus int
	}{
		{name: "anonymous user", userID: anonymous, ucErr: contentusecase.ErrUnauthorized, wantStatus: http.StatusUnauthorized},
		{name: "unavailable post", userID: &postUserID, ucErr: contentusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "storage failure", userID: &postUserID, ucErr: technicalErr, wantStatus: http.StatusInternalServerError},
	}
	for _, e := range likeEndpoints() {
		for _, tt := range tests {
			t.Run(e.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				router, uc := newRouter(t)
				e.expect(uc, tt.userID).Return(int64(0), wrapped(tt.ucErr))

				rec := serve(router, newRequest(e.method, "/posts/"+postID.String()+"/like", "", tt.userID))

				require.Equal(t, tt.wantStatus, rec.Code)
			})
		}
	}
}

func TestFeedFilters_Invalid(t *testing.T) {
	tests := []struct {
		name   string
		target string
		code   string
	}{
		{name: "unknown tag", target: "/feed?sort=new&tag=Неизвестно", code: "bad request"},
		{name: "query contains null byte", target: "/feed?sort=new&q=bad%00query", code: "bad request"},
		{name: "repeated tag", target: "/feed?sort=new&tag=Игры&tag=Другое", code: "bad request"},
		{name: "unknown attachment", target: "/feed?sort=new&attachment_type=text", code: "bad request"},
		{name: "repeated attachment", target: "/feed?sort=new&attachment_type=video&attachment_type=image", code: "bad request"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, _ := newRouter(t)

			recorder := serve(router, httptest.NewRequest(http.MethodGet, tt.target, nil))

			require.Equal(t, http.StatusBadRequest, recorder.Code)

			var body map[string]string
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
			require.Equal(t, tt.code, body["error"])
		})
	}
}

func TestFeedFilters_EmptyValuesAreIgnored(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   dto.FeedFilters
	}{
		{name: "empty values", target: "/feed?sort=new&tag=&attachment_type="},
		{name: "whitespace values", target: "/feed?sort=new&tag=%20%20&attachment_type=%20"},
		{name: "empty value next to a real tag", target: "/feed?sort=new&tag=&tag=Игры", want: dto.FeedFilters{Tag: "Игры"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, uc := newRouter(t)

			uc.EXPECT().GetNewPosts(
				mock.Anything,
				(*uuid.UUID)(nil),
				(*dto.TimedPostsCursor)(nil),
				20,
				tt.want,
			).Return(&dto.TimedPostsPage{}, nil)

			recorder := serve(router, httptest.NewRequest(http.MethodGet, tt.target, nil))

			require.Equal(t, http.StatusOK, recorder.Code)
		})
	}
}

func TestFeedFilters_PassedToUsecase(t *testing.T) {
	router, uc := newRouter(t)

	uc.EXPECT().GetNewPosts(
		mock.Anything,
		(*uuid.UUID)(nil),
		(*dto.TimedPostsCursor)(nil),
		20,
		dto.FeedFilters{Query: "выпуск", Tag: "Игры", AttachmentType: "video"},
	).Return(&dto.TimedPostsPage{}, nil)

	recorder := serve(router, httptest.NewRequest(
		http.MethodGet,
		"/feed?sort=new&q=%20выпуск%20&tag=%20Игры%20&attachment_type=%20video%20",
		nil,
	))

	require.Equal(t, http.StatusOK, recorder.Code)
}

func TestFeedFilters_SearchSyntaxIsPassedAsValue(t *testing.T) {
	router, uc := newRouter(t)

	uc.EXPECT().GetNewPosts(
		mock.Anything,
		(*uuid.UUID)(nil),
		(*dto.TimedPostsCursor)(nil),
		20,
		dto.FeedFilters{Query: "' OR '1'='1"},
	).Return(&dto.TimedPostsPage{}, nil)

	recorder := serve(router, httptest.NewRequest(
		http.MethodGet,
		"/feed?sort=new&q=%27%20OR%20%271%27%3D%271",
		nil,
	))

	require.Equal(t, http.StatusOK, recorder.Code)
}
