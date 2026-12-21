package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/authn"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/jwt"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

type settingsStore struct {
	value *models.Settings
	saved bool
}

func (s *settingsStore) GetSettings(context.Context, uuid.UUID) (*models.Settings, error) {
	return s.value, nil
}

func (s *settingsStore) SaveSettings(_ context.Context, _ uuid.UUID, value *models.Settings) error {
	s.value, s.saved = value, true
	return nil
}

type eventTransactor struct{}

func (eventTransactor) WithinTx(context.Context, func(usecase.EventTx) error) error { return nil }

type tokenVerifier struct{ id uuid.UUID }

func (v tokenVerifier) VerifyToken(context.Context, string) (*authn.User, error) {
	return &authn.User{ID: v.id}, nil
}

const fullSettings = `{"new_posts":{"enabled":false,"scope":"all"},"comments":{"enabled":false,"on_my_posts":false,"replies_to_me":false},"likes":{"on_my_posts":false,"on_my_comments":false},"new_subscribers":false,"donations":false}`

func settingsRouter(t *testing.T, store *settingsStore) (*mux.Router, string) {
	t.Helper()
	manager := csrf.NewManager(csrf.CSRFConfig{Secret: strings.Repeat("s", 32), ContextTTL: 1})
	token, err := manager.Token(csrf.AuthBinding("test-session"))
	require.NoError(t, err)
	uc := usecase.New(eventTransactor{}, store, nil, nil, nil, nil, nil)
	router := mux.NewRouter()
	private := router.NewRoute().Subrouter()
	private.Use(middleware.AuthMiddleware(tokenVerifier{id: uuid.New()}), middleware.CSRFMiddleware(manager))
	h := NewSettingsHandler(uc, nil)
	private.HandleFunc("/notifications/settings", h.GetSettings).Methods(http.MethodGet)
	private.HandleFunc("/notifications/settings", h.PutSettings).Methods(http.MethodPut)
	return router, token
}

func performSettingsRequest(router http.Handler, method, body, token string, withSession bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/notifications/settings", strings.NewReader(body))
	if withSession {
		req.AddCookie(&http.Cookie{Name: jwt.CookieName, Value: "test-session"})
	}
	if token != "" {
		req.Header.Set(middleware.CSRFHeaderName, token)
	}
	w := httptest.NewRecorder()
	middleware.PrivateNoStoreMiddleware(router).ServeHTTP(w, req)
	return w
}

func TestSettingsHTTPFullFalseAndDefault(t *testing.T) {
	store := &settingsStore{value: models.DefaultSettings()}
	router, token := settingsRouter(t, store)

	got := performSettingsRequest(router, http.MethodGet, "", "", true)
	require.Equal(t, http.StatusOK, got.Code)
	require.JSONEq(t, `{"new_posts":{"enabled":true,"scope":"accessible"},"comments":{"enabled":true,"on_my_posts":true,"replies_to_me":true},"likes":{"on_my_posts":true,"on_my_comments":true},"new_subscribers":true,"donations":true}`, got.Body.String())

	got = performSettingsRequest(router, http.MethodPut, fullSettings, token, true)
	require.Equal(t, http.StatusOK, got.Code)
	require.JSONEq(t, fullSettings, got.Body.String())
	require.True(t, store.saved)
	require.False(t, store.value.CommentsEnabled)
	require.Equal(t, models.NewPostsScopeAll, store.value.NewPostsScope)
	require.Equal(t, "private, no-store", got.Header().Get("Cache-Control"))
}

func TestSettingsHTTPValidationAndMiddleware(t *testing.T) {
	tests := []struct {
		name, body, token string
		session           bool
		status            int
		code              string
	}{
		{"missing field", `{"new_posts":{"enabled":false,"scope":"all"}}`, "valid", true, 400, "invalid_notification_settings"},
		{"null boolean", strings.Replace(fullSettings, `"donations":false`, `"donations":null`, 1), "valid", true, 400, "invalid_notification_settings"},
		{"missing nested field", strings.Replace(fullSettings, `"on_my_comments":false`, `"on_my_comments_missing":false`, 1), "valid", true, 400, "invalid_notification_settings"},
		{"wrong field type", strings.Replace(fullSettings, `"donations":false`, `"donations":"false"`, 1), "valid", true, 400, "invalid_notification_settings"},
		{"invalid scope", strings.Replace(fullSettings, `"scope":"all"`, `"scope":"some"`, 1), "valid", true, 400, "invalid_notification_settings"},
		{"missing csrf", fullSettings, "", true, 403, "csrf_failed"},
		{"missing session", fullSettings, "valid", false, 401, "unauthorized"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &settingsStore{value: models.DefaultSettings()}
			router, validToken := settingsRouter(t, store)
			if tt.token == "valid" {
				tt.token = validToken
			}
			got := performSettingsRequest(router, http.MethodPut, tt.body, tt.token, tt.session)
			require.Equal(t, tt.status, got.Code)
			var payload map[string]string
			require.NoError(t, json.Unmarshal(got.Body.Bytes(), &payload))
			require.Equal(t, tt.code, payload["error"])
			require.Equal(t, "private, no-store", got.Header().Get("Cache-Control"))
			require.False(t, store.saved)
		})
	}
}

func TestPrivateNoStoreIncludesUnknownRoute(t *testing.T) {
	router, _ := settingsRouter(t, &settingsStore{value: models.DefaultSettings()})
	req := httptest.NewRequest(http.MethodGet, "/missing", nil)
	w := httptest.NewRecorder()
	middleware.PrivateNoStoreMiddleware(router).ServeHTTP(w, req)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
}
