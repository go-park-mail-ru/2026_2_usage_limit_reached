package handlers

import (
	"fmt"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// NewComment создаёт корневой комментарий или ответ.
// @Summary Создать комментарий
// @Tags posts
// @Accept json
// @Produce json
// @Security CookieAuth
// @Param X-CSRF-Token header string true "CSRF-токен из GET /csrf"
// @Param id path string true "ID поста" Format(uuid)
// @Param request body dto.CreateCommentRequest true "Комментарий"
// @Success 201 {object} dto.CommentResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный запрос"
// @Failure 401 {object} response.ErrorResponse "Пользователь не авторизован"
// @Failure 403 {object} response.ErrorResponse "Недостаточный уровень подписки или неверный CSRF-токен"
// @Failure 404 {object} response.ErrorResponse "Публикация или родительский комментарий не найдены"
// @Failure 409 {object} response.ErrorResponse "Родительский комментарий удалён"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка сессии или подписки временно недоступна"
// @Router /posts/{id}/comments [post]
func (h *PostHandler) NewComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	postID, err := commentPathID(r, "id")
	if err != nil {
		handleError(ctx, h.logger, w, "create comment", fmt.Errorf("invalid post id: %w", err))
		return
	}

	defer r.Body.Close()

	var req dto.CreateCommentRequest
	if err := response.DecodeJSON(w, r, &req); err != nil {
		handleError(ctx, h.logger, w, "create comment", fmt.Errorf("invalid request body: %w: %w", validator.ErrValidation, err))
		return
	}

	userID := h.getUserIDFromContext(ctx)
	comment, err := h.uc.CreateComment(ctx, userID, postID, req)
	if err != nil {
		handleError(ctx, h.logger, w, "create comment", err)
		return
	}

	response.WriteJSON(w, http.StatusCreated, comment)
}

func (h *PostHandler) Comments(w http.ResponseWriter, r *http.Request) {
	h.listComments(w, r, nil)
}

func (h *PostHandler) CommentReplies(w http.ResponseWriter, r *http.Request) {
	id, err := commentPathID(r, "comment_id")
	if err != nil {
		handleError(r.Context(), h.logger, w, "list comment replies", err)
		return
	}

	h.listComments(w, r, &id)
}

func (h *PostHandler) listComments(w http.ResponseWriter, r *http.Request, parentID *uuid.UUID) {
	ctx := r.Context()
	postID, err := commentPathID(r, "id")
	if err != nil {
		handleError(ctx, h.logger, w, "list comments", err)
		return
	}

	query := r.URL.Query()
	cur, err := CommentCursor.Decode(query.Get(cursorField))
	if err != nil {
		handleError(ctx, h.logger, w, "decode comment cursor", fmt.Errorf("%w: %w", validator.ErrValidation, err))
		return
	}

	if cur != nil && !matchesCommentCursor(cur, postID, parentID) {
		handleError(ctx, h.logger, w, "list comments", fmt.Errorf("cursor does not match comment list: %w", validator.ErrValidation))
		return
	}

	limit := feed.ParseLimit(query.Get(limitField), h.validator.DefaultFeedLimit(), h.validator.MaxFeedLimit())
	page, err := h.uc.GetComments(ctx, h.getUserIDFromContext(ctx), postID, parentID, cur, limit)
	if err != nil {
		handleError(ctx, h.logger, w, "list comments", err)
		return
	}

	next, err := CommentCursor.Encode(page.Next)
	if err != nil {
		handleError(ctx, h.logger, w, "encode comment cursor", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, dto.CommentsPageResponse{Items: page.Items, NextCursor: next})
}

func matchesCommentCursor(cur *dto.CommentCursor, postID uuid.UUID, parentID *uuid.UUID) bool {
	if cur.PostID != postID {
		return false
	}

	if parentID == nil {
		return cur.ParentID == nil
	}

	return cur.ParentID != nil && *cur.ParentID == *parentID
}

func commentPathID(r *http.Request, key string) (uuid.UUID, error) {
	id, err := uuid.Parse(mux.Vars(r)[key])
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s: %w: %w", key, validator.ErrValidation, err)
	}

	if id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%s must not be empty: %w", key, validator.ErrValidation)
	}

	return id, nil
}

// EditComment изменяет текст своего комментария.
// @Summary Изменить комментарий
// @Tags posts
// @Accept json
// @Produce json
// @Security CookieAuth
// @Param X-CSRF-Token header string true "CSRF-токен из GET /csrf"
// @Param id path string true "ID комментария" Format(uuid)
// @Param request body dto.UpdateCommentRequest true "Новый текст и версия комментария"
// @Success 200 {object} dto.CommentResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный запрос"
// @Failure 401 {object} response.ErrorResponse "Пользователь не авторизован"
// @Failure 403 {object} response.ErrorResponse "Недоступный пост или неверный CSRF-токен"
// @Failure 404 {object} response.ErrorResponse "Комментарий или пост не найден"
// @Failure 409 {object} response.ErrorResponse "Комментарий изменён, удалён или изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка сессии или подписки временно недоступна"
// @Router /comments/{id} [put]
func (h *PostHandler) EditComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := commentPathID(r, "id")
	if err != nil {
		handleError(ctx, h.logger, w, "edit comment", err)
		return
	}

	defer r.Body.Close()

	var req dto.UpdateCommentRequest
	if err := response.DecodeJSON(w, r, &req); err != nil {
		handleError(ctx, h.logger, w, "edit comment", fmt.Errorf("invalid request body: %w: %w", validator.ErrValidation, err))
		return
	}

	comment, err := h.uc.UpdateComment(ctx, h.getUserIDFromContext(ctx), id, req)
	if err != nil {
		handleError(ctx, h.logger, w, "edit comment", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, comment)
}

// DeleteComment помечает свой комментарий удалённым.
// @Summary Удалить комментарий
// @Produce json
// @Tags posts
// @Security CookieAuth
// @Param X-CSRF-Token header string true "CSRF-токен из GET /csrf"
// @Param id path string true "ID комментария" Format(uuid)
// @Success 200 "Комментарий удалён"
// @Failure 400 {object} response.ErrorResponse "Некорректный ID комментария"
// @Failure 401 {object} response.ErrorResponse "Пользователь не авторизован"
// @Failure 403 {object} response.ErrorResponse "Неверный CSRF-токен"
// @Failure 404 {object} response.ErrorResponse "Комментарий не найден"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка сессии временно недоступна"
// @Router /comments/{id} [delete]
func (h *PostHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := commentPathID(r, "id")
	if err != nil {
		handleError(ctx, h.logger, w, "delete comment", err)
		return
	}

	if err := h.uc.DeleteComment(ctx, h.getUserIDFromContext(ctx), id); err != nil {
		handleError(ctx, h.logger, w, "delete comment", err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// LikeComment добавляет лайк к комментарию.
// @Summary Поставить лайк комментарию
// @Tags posts
// @Produce json
// @Security CookieAuth
// @Param X-CSRF-Token header string true "CSRF-токен из GET /csrf"
// @Param id path string true "ID комментария" Format(uuid)
// @Success 200 {object} dto.CommentLikeResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный ID комментария"
// @Failure 401 {object} response.ErrorResponse "Пользователь не авторизован"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту или неверный CSRF-токен"
// @Failure 404 {object} response.ErrorResponse "Комментарий или пост не найден"
// @Failure 409 {object} response.ErrorResponse "Изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка сессии или подписки временно недоступна"
// @Router /comments/{id}/like [post]
func (h *PostHandler) LikeComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := commentPathID(r, "id")
	if err != nil {
		handleError(ctx, h.logger, w, "like comment", err)
		return
	}

	count, err := h.uc.LikeComment(ctx, h.getUserIDFromContext(ctx), id)
	if err != nil {
		handleError(ctx, h.logger, w, "like comment", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, dto.CommentLikeResponse{
		LikesCount: count,
		LikedByMe:  true,
	})
}

// UnlikeComment снимает лайк с комментария.
// @Summary Снять лайк с комментария
// @Tags posts
// @Produce json
// @Security CookieAuth
// @Param X-CSRF-Token header string true "CSRF-токен из GET /csrf"
// @Param id path string true "ID комментария" Format(uuid)
// @Success 200 {object} dto.CommentLikeResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный ID комментария"
// @Failure 401 {object} response.ErrorResponse "Пользователь не авторизован"
// @Failure 403 {object} response.ErrorResponse "Неверный CSRF-токен"
// @Failure 404 {object} response.ErrorResponse "Комментарий не найден"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка сессии временно недоступна"
// @Router /comments/{id}/like [delete]
func (h *PostHandler) UnlikeComment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := commentPathID(r, "id")
	if err != nil {
		handleError(ctx, h.logger, w, "unlike comment", err)
		return
	}

	count, err := h.uc.DeleteCommentLike(ctx, h.getUserIDFromContext(ctx), id)
	if err != nil {
		handleError(ctx, h.logger, w, "unlike comment", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, dto.CommentLikeResponse{
		LikesCount: count,
		LikedByMe:  false,
	})
}
