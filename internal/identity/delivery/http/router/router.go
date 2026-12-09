package router

import (
	"net/http"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/gorilla/mux"
)

type AuthHandler interface {
	Register(w http.ResponseWriter, r *http.Request)
	Login(w http.ResponseWriter, r *http.Request)
	Logout(w http.ResponseWriter, r *http.Request)
}

type ProfileHandler interface {
	GetMe(w http.ResponseWriter, r *http.Request)
	GetPublicProfile(w http.ResponseWriter, r *http.Request)
	UpdateMyProfile(w http.ResponseWriter, r *http.Request)
	UploadAvatar(w http.ResponseWriter, r *http.Request)
	DeleteAvatar(w http.ResponseWriter, r *http.Request)
}

type CSRFHandler interface {
	GetToken(w http.ResponseWriter, r *http.Request)
}

type AuthorHandler interface {
	SearchAuthors(w http.ResponseWriter, r *http.Request)
	BecomeAuthor(w http.ResponseWriter, r *http.Request)
}

type Router struct {
	Auth    AuthHandler
	Profile ProfileHandler
	CSRF    CSRFHandler
	Author  AuthorHandler
}

func RegisterRoutes(public *mux.Router, private *mux.Router, deps Router, requestTimeout, fileTransferTimeout time.Duration) {
	register(public, "/signup", requestTimeout, deps.Auth.Register, http.MethodPost, http.MethodOptions)
	register(public, "/login", requestTimeout, deps.Auth.Login, http.MethodPost, http.MethodOptions)
	register(public, "/csrf", requestTimeout, deps.CSRF.GetToken, http.MethodGet, http.MethodOptions)
	register(public, "/users/{username}", requestTimeout, deps.Profile.GetPublicProfile, http.MethodGet, http.MethodOptions)
	register(public, "/authors", requestTimeout, deps.Author.SearchAuthors, http.MethodGet, http.MethodOptions)

	register(private, "/logout", requestTimeout, deps.Auth.Logout, http.MethodPost, http.MethodOptions)
	register(private, "/profile/me", requestTimeout, deps.Profile.GetMe, http.MethodGet, http.MethodOptions)
	register(private, "/profile/me", requestTimeout, deps.Profile.UpdateMyProfile, http.MethodPut, http.MethodOptions)
	register(private, "/profile/me/avatar", fileTransferTimeout, deps.Profile.UploadAvatar, http.MethodPut, http.MethodOptions)
	register(private, "/profile/me/avatar", requestTimeout, deps.Profile.DeleteAvatar, http.MethodDelete, http.MethodOptions)
	register(private, "/authors", requestTimeout, deps.Author.BecomeAuthor, http.MethodPost, http.MethodOptions)
}

func register(router *mux.Router, path string, timeout time.Duration, handler http.HandlerFunc, methods ...string) {
	router.Handle(path, middleware.WithContextTimeout(timeout, handler)).Methods(methods...)
}
