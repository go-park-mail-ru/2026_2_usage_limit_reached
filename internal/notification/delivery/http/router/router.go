package router

import (
	"net/http"

	"github.com/gorilla/mux"
)

type SettingsHandler interface {
	GetSettings(http.ResponseWriter, *http.Request)
	PutSettings(http.ResponseWriter, *http.Request)
}

func RegisterRoutes(private *mux.Router, settings SettingsHandler) {
	private.HandleFunc("/notifications/settings", settings.GetSettings).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/notifications/settings", settings.PutSettings).Methods(http.MethodPut, http.MethodOptions)
}
