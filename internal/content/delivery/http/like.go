package handlers

import (
	"fmt"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
)

// PostLikes возвращает список пользователей, лайкнувших пост.
// @Tags posts
// @Produce json
// @Param id path string true "ID поста"
// @Param cursor query string false "Курсор следующей порции"
// @Success 200 {object} dto.LikesResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный ID или курсор"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост не найден"
// @Router /posts/{id}/likes [get]
func (h *PostHandler) PostLikes(w http.ResponseWriter, r *http.Request) {
	h.listLikes(w, r, false)
}

// CommentLikes возвращает список пользователей, лайкнувших комментарий.
// @Tags posts
// @Produce json
// @Param id path string true "ID поста"
// @Param comment_id path string true "ID комментария"
// @Param cursor query string false "Курсор следующей порции"
// @Success 200 {object} dto.LikesResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный ID или курсор"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост или комментарий не найден"
// @Router /posts/{id}/comments/{comment_id}/likes [get]
func (h *PostHandler) CommentLikes(w http.ResponseWriter, r *http.Request) {
	h.listLikes(w, r, true)
}

func (h *PostHandler) listLikes(w http.ResponseWriter, r *http.Request, comment bool) {
	const action = "list likes"

	ctx := r.Context()

	postID, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	target := dto.LikeTarget{PostID: postID}
	if comment {
		target.CommentID, err = pathUUID(r, "comment_id")
		if err != nil {
			handleError(ctx, h.logger, w, action, err)
			return
		}
	}

	cur, err := likesCursorCodec.Decode(r.URL.Query().Get(cursorField))
	if err != nil {
		handleError(ctx, h.logger, w, action, fmt.Errorf("decode likes cursor: %w: %w", usecase.ErrInvalidCursor, err))
		return
	}

	var viewerID *uuid.UUID
	if user, ok := middleware.UserInfoFromContext(ctx); ok {
		viewerID = &user.ID
	}

	page, err := h.uc.ListLikes(ctx, viewerID, target, cur)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	next, err := likesCursorCodec.Encode(page.Next)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	response.WriteJSON(w, http.StatusOK, dto.LikesResponse{Items: page.Items, NextCursor: next})
}
