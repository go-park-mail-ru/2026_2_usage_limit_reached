package router

import (
	"net/http"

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
	PostLikes(w http.ResponseWriter, r *http.Request)
	CommentLikes(w http.ResponseWriter, r *http.Request)
	LikePost(w http.ResponseWriter, r *http.Request)
	UnlikePost(w http.ResponseWriter, r *http.Request)
	Comments(w http.ResponseWriter, r *http.Request)
	CommentContext(w http.ResponseWriter, r *http.Request)
	CommentReplies(w http.ResponseWriter, r *http.Request)
	LikeComment(w http.ResponseWriter, r *http.Request)
	UnlikeComment(w http.ResponseWriter, r *http.Request)
	EditComment(w http.ResponseWriter, r *http.Request)
	DeleteComment(w http.ResponseWriter, r *http.Request)
	NewComment(w http.ResponseWriter, r *http.Request)
}

type AttachmentsHandler interface {
	UploadAttachment(w http.ResponseWriter, r *http.Request)
	GetAttachment(w http.ResponseWriter, r *http.Request)
}

type StatisticsHandler interface {
	GetPostStatistics(w http.ResponseWriter, r *http.Request)
	AddPostView(w http.ResponseWriter, r *http.Request)
}

type Router struct {
	Post        PostHandler
	Attachments AttachmentsHandler
	Statistics  StatisticsHandler
}

const (
	postCommentsPath = "/posts/{id}/comments"
	commentPath      = "/comments/{id}"
	commentLikePath  = commentPath + "/like"
)

func RegisterRoutes(public *mux.Router, private *mux.Router, deps Router) {
	public.Handle("/posts/{id}/likes", middleware.PrivateNoStoreMiddleware(http.HandlerFunc(deps.Post.PostLikes))).Methods(http.MethodGet, http.MethodOptions)
	public.Handle(postCommentsPath+"/{comment_id}/likes", middleware.PrivateNoStoreMiddleware(http.HandlerFunc(deps.Post.CommentLikes))).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc(postCommentsPath, deps.Post.Comments).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc(postCommentsPath+"/{comment_id}/replies", deps.Post.CommentReplies).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc(postCommentsPath+"/{comment_id}/context", deps.Post.CommentContext).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc("/feed", deps.Post.Feed).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc("/posts/{id}", deps.Post.ViewPost).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc("/users/{username}/posts", deps.Post.UserPosts).Methods(http.MethodGet, http.MethodOptions)
	public.HandleFunc("/attachments/{id}", deps.Attachments.GetAttachment).Methods(http.MethodGet, http.MethodHead, http.MethodOptions)

	private.HandleFunc("/profile/me/posts", deps.Post.MyPosts).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/profile/me/drafts", deps.Post.MyDrafts).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/posts", deps.Post.NewPost).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc("/posts/{id}", deps.Post.EditPost).Methods(http.MethodPut, http.MethodOptions)
	private.HandleFunc("/posts/{id}", deps.Post.DeletePost).Methods(http.MethodDelete, http.MethodOptions)
	private.HandleFunc("/posts/{id}/like", deps.Post.LikePost).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc("/posts/{id}/like", deps.Post.UnlikePost).Methods(http.MethodDelete, http.MethodOptions)
	private.HandleFunc(postCommentsPath, deps.Post.NewComment).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc(commentLikePath, deps.Post.LikeComment).Methods(http.MethodPost, http.MethodOptions)
	private.HandleFunc(commentLikePath, deps.Post.UnlikeComment).Methods(http.MethodDelete, http.MethodOptions)
	private.HandleFunc(commentPath, deps.Post.EditComment).Methods(http.MethodPut, http.MethodOptions)
	private.HandleFunc(commentPath, deps.Post.DeleteComment).Methods(http.MethodDelete, http.MethodOptions)
	private.HandleFunc("/attachments", deps.Attachments.UploadAttachment).Methods(http.MethodPost, http.MethodOptions)

	private.HandleFunc("/profile/me/statistics/posts", deps.Statistics.GetPostStatistics).Methods(http.MethodGet, http.MethodOptions)
	private.HandleFunc("/posts/{id}/views", deps.Statistics.AddPostView).Methods(http.MethodPost, http.MethodOptions)
}
