package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

type testFeedUsecase struct {
	request      dto.FeedRequest
	readID       uuid.UUID
	readCategory string
	readErr      error
}

func (u *testFeedUsecase) ListNotifications(_ context.Context, req dto.FeedRequest) (*dto.FeedPage, error) {
	u.request = req
	return &dto.FeedPage{Items: []*dto.NotificationResponse{}, UnreadCount: 2}, nil
}

func (u *testFeedUsecase) GetUnreadCount(context.Context, uuid.UUID) (*dto.UnreadCountResponse, error) {
	return &dto.UnreadCountResponse{UnreadCount: 2}, nil
}

func (u *testFeedUsecase) MarkRead(_ context.Context, _ uuid.UUID, id uuid.UUID, category string) (*dto.ReadNotificationResponse, error) {
	u.readID = id
	u.readCategory = category
	if u.readErr != nil {
		return nil, u.readErr
	}
	return &dto.ReadNotificationResponse{ReadAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), UnreadCount: 2}, nil
}

func TestMarkReadHTTP(t *testing.T) {
	uc := &testFeedUsecase{}
	manager := csrf.NewManager(csrf.CSRFConfig{Secret: strings.Repeat("s", 32), ContextTTL: 1})
	token, err := manager.Token(csrf.AuthBinding("test-session"))
	require.NoError(t, err)
	router := mux.NewRouter()
	router.Use(middleware.AuthMiddleware(tokenVerifier{id: uuid.New()}), middleware.CSRFMiddleware(manager))
	router.HandleFunc("/notifications/{id}/read", NewFeedHandler(uc, nil).MarkRead).Methods(http.MethodPost)
	id := uuid.New()
	req := httptest.NewRequest(http.MethodPost, "/notifications/"+id.String()+"/read?category=comments", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-token", Value: "test-session"})
	req.Header.Set(middleware.CSRFHeaderName, token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, id, uc.readID)
	require.Equal(t, "comments", uc.readCategory)
	require.JSONEq(t, `{"read_at":"2026-12-01T00:00:00Z","unread_count":2}`, w.Body.String())

	uc.readErr = usecase.ErrNotificationNotFound
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.JSONEq(t, `{"error":"notification_not_found"}`, w.Body.String())

	req.Header.Del(middleware.CSRFHeaderName)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
}

func (u *testFeedUsecase) MarkAllRead(context.Context, uuid.UUID, string) (*dto.ReadAllNotificationsResponse, error) {
	return &dto.ReadAllNotificationsResponse{}, nil
}

func TestListNotificationsHTTP(t *testing.T) {
	uc := &testFeedUsecase{}
	handler := middleware.AuthMiddleware(tokenVerifier{id: uuid.New()})(http.HandlerFunc(NewFeedHandler(uc, nil).ListNotifications))
	req := httptest.NewRequest(http.MethodGet, "/notifications?status=unread&category=comments", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-token", Value: "test"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.JSONEq(t, `{"items":[],"next_cursor":null,"unread_count":2}`, w.Body.String())
	require.Equal(t, "unread", uc.request.Status)
	require.Equal(t, "comments", uc.request.Category)

	req = httptest.NewRequest(http.MethodGet, "/notifications?status=all&status=unread", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-token", Value: "test"})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.JSONEq(t, `{"error":"invalid_filter"}`, w.Body.String())
}
