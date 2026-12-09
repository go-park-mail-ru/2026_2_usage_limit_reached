package router

import (
	"net/http"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/gorilla/mux"
)

type PostHandler interface {
	Feed(w http.ResponseWriter, r *http.Request)
	UserPosts(w http.ResponseWriter, r *http.Request)
	MyPosts(w http.ResponseWriter, r *http.Request)
	MyDrafts(w http.ResponseWriter, r *http.Request)
	ViewPost(w http.ResponseWriter, r *http.Request)
	NewPost(w http.ResponseWriter, r *http.Request)
	EditPost(w http.ResponseWriter, r *http.Request)
	DeletePost(w http.ResponseWriter, r *http.Request)
	LikePost(w http.ResponseWriter, r *http.Request)
	UnlikePost(w http.ResponseWriter, r *http.Request)
}

type AttachmentsHandler interface {
	UploadAttachment(w http.ResponseWriter, r *http.Request)
	GetAttachment(w http.ResponseWriter, r *http.Request)
}

type Router struct {
	Post        PostHandler
	Attachments AttachmentsHandler
}

func RegisterRoutes(public *mux.Router, private *mux.Router, deps Router, requestTimeout, fileTransferTimeout time.Duration) {
	register(public, "/feed", requestTimeout, deps.Post.Feed, http.MethodGet, http.MethodOptions)
	register(public, "/posts/{id}", requestTimeout, deps.Post.ViewPost, http.MethodGet, http.MethodOptions)
	register(public, "/users/{username}/posts", requestTimeout, deps.Post.UserPosts, http.MethodGet, http.MethodOptions)
	register(public, "/attachments/{id}", fileTransferTimeout, deps.Attachments.GetAttachment, http.MethodGet, http.MethodHead, http.MethodOptions)

	register(private, "/profile/me/posts", requestTimeout, deps.Post.MyPosts, http.MethodGet, http.MethodOptions)
	register(private, "/profile/me/drafts", requestTimeout, deps.Post.MyDrafts, http.MethodGet, http.MethodOptions)
	register(private, "/posts", requestTimeout, deps.Post.NewPost, http.MethodPost, http.MethodOptions)
	register(private, "/posts/{id}", requestTimeout, deps.Post.EditPost, http.MethodPut, http.MethodOptions)
	register(private, "/posts/{id}", requestTimeout, deps.Post.DeletePost, http.MethodDelete, http.MethodOptions)
	register(private, "/posts/{id}/like", requestTimeout, deps.Post.LikePost, http.MethodPost, http.MethodOptions)
	register(private, "/posts/{id}/like", requestTimeout, deps.Post.UnlikePost, http.MethodDelete, http.MethodOptions)
	register(private, "/attachments", fileTransferTimeout, deps.Attachments.UploadAttachment, http.MethodPost, http.MethodOptions)
}

func register(router *mux.Router, path string, timeout time.Duration, handler http.HandlerFunc, methods ...string) {
	router.Handle(path, middleware.WithContextTimeout(timeout, handler)).Methods(methods...)
}
