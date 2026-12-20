package router

import (
	"net/http"

	"github.com/gorilla/mux"
)

type SettingsHandler interface {
	GetSettings(http.ResponseWriter, *http.Request)
	PutSettings(http.ResponseWriter, *http.Request)
}

type FeedHandler interface {
	ListNotifications(http.ResponseWriter, *http.Request)
	GetUnreadCount(http.ResponseWriter, *http.Request)
	MarkRead(http.ResponseWriter, *http.Request)
	MarkAllRead(http.ResponseWriter, *http.Request)
}

func RegisterRoutes(private *mux.Router, settings SettingsHandler, feed FeedHandler) {
	private.HandleFunc("/notifications", feed.ListNotifications).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/notifications/settings", settings.GetSettings).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/notifications/settings", settings.PutSettings).Methods(http.MethodPut, http.MethodOptions)
	private.HandleFunc("/notifications/unread-count", feed.GetUnreadCount).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/notifications/read-all", feed.MarkAllRead).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc("/notifications/{id}/read", feed.MarkRead).Methods(http.MethodPost, http.MethodOptions)
}
