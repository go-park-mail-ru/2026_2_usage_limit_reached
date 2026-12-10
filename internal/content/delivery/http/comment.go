package handlers

import (
	"context"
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

// Comments возвращает корневые комментарии поста.
// @Summary Получить комментарии поста
// @Description Для следующей порции передайте next_cursor в cursor. Значение null означает конец списка.
// @Tags posts
// @Produce json
// @Param id path string true "ID поста" Format(uuid)
// @Param sort query string false "Сортировка, по умолчанию new" Enums(new, old, popular)
// @Param limit query integer false "Размер порции"
// @Param cursor query string false "Курсор следующей порции"
// @Success 200 {object} dto.CommentsPageResponse
// @Failure 400 {object} response.ErrorResponse "Некорректные параметры или курсор"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост не найден"
// @Failure 409 {object} response.ErrorResponse "Изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка доступа временно недоступна"
// @Router /posts/{id}/comments [get]
func (h *PostHandler) Comments(w http.ResponseWriter, r *http.Request) {
	h.listComments(w, r, nil)
}

// CommentReplies возвращает прямые ответы на комментарий.
// @Summary Получить ответы на комментарий
// @Description У каждого родительского комментария свой курсор. Для следующей порции передайте next_cursor в cursor. Значение null означает конец списка.
// @Tags posts
// @Produce json
// @Param id path string true "ID поста" Format(uuid)
// @Param comment_id path string true "ID родительского комментария" Format(uuid)
// @Param sort query string false "Сортировка, по умолчанию new" Enums(new, old, popular)
// @Param limit query integer false "Размер порции"
// @Param cursor query string false "Курсор следующей порции"
// @Success 200 {object} dto.CommentsPageResponse
// @Failure 400 {object} response.ErrorResponse "Некорректные параметры или курсор"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост или родительский комментарий не найден"
// @Failure 409 {object} response.ErrorResponse "Изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка доступа временно недоступна"
// @Router /posts/{id}/comments/{comment_id}/replies [get]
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
	sort := query.Get(sortField)
	limit := feed.ParseLimit(query.Get(limitField), h.validator.DefaultFeedLimit(), h.validator.MaxFeedLimit())
	rawCursor := query.Get(cursorField)
	params := dto.CommentListParams{ViewerID: h.getUserIDFromContext(ctx), PostID: postID, ParentID: parentID, Limit: limit}

	var resp *dto.CommentsPageResponse
	switch sort {
	case "", sortByNew:
		resp, err = h.timedComments(ctx, params, rawCursor, h.uc.GetNewComments)
	case sortByOld:
		resp, err = h.timedComments(ctx, params, rawCursor, h.uc.GetOldComments)
	case sortByPopular:
		resp, err = h.popularComments(ctx, params, rawCursor)
	default:
		err = fmt.Errorf("invalid comment sort: %w", validator.ErrValidation)
	}

	if err != nil {
		handleError(ctx, h.logger, w, "list comments", err)
		return
	}

	response.WriteJSON(w, http.StatusOK, resp)
}

type timedCommentsFetcher func(context.Context, dto.CommentListParams, *dto.TimedCommentsCursor) (*feed.Page[dto.CommentItem, dto.TimedCommentsCursor], error)

func (h *PostHandler) timedComments(ctx context.Context, params dto.CommentListParams, rawCursor string, getComments timedCommentsFetcher) (*dto.CommentsPageResponse, error) {
	cur, err := TimedCommentsCursor.Decode(rawCursor)
	if err != nil {
		return nil, fmt.Errorf("decode comment cursor: %w: %w", validator.ErrValidation, err)
	}

	if cur != nil && !matchesCommentCursor(cur.PostID, cur.ParentID, params.PostID, params.ParentID) {
		return nil, fmt.Errorf("cursor does not match comment list: %w", validator.ErrValidation)
	}

	page, err := getComments(ctx, params, cur)
	if err != nil {
		return nil, err
	}

	next, err := TimedCommentsCursor.Encode(page.Next)
	if err != nil {
		return nil, fmt.Errorf("encode comment cursor: %w", err)
	}

	return &dto.CommentsPageResponse{Items: page.Items, NextCursor: next}, nil
}

func (h *PostHandler) popularComments(ctx context.Context, params dto.CommentListParams, rawCursor string) (*dto.CommentsPageResponse, error) {
	cur, err := PopularCommentsCursor.Decode(rawCursor)
	if err != nil {
		return nil, fmt.Errorf("decode comment cursor: %w: %w", validator.ErrValidation, err)
	}

	if cur != nil && !matchesCommentCursor(cur.PostID, cur.ParentID, params.PostID, params.ParentID) {
		return nil, fmt.Errorf("cursor does not match comment list: %w", validator.ErrValidation)
	}

	page, err := h.uc.GetPopularComments(ctx, params, cur)
	if err != nil {
		return nil, err
	}

	next, err := PopularCommentsCursor.Encode(page.Next)
	if err != nil {
		return nil, fmt.Errorf("encode comment cursor: %w", err)
	}

	return &dto.CommentsPageResponse{Items: page.Items, NextCursor: next}, nil
}

func matchesCommentCursor(cursorPostID uuid.UUID, cursorParentID *uuid.UUID, postID uuid.UUID, parentID *uuid.UUID) bool {
	if cursorPostID != postID {
		return false
	}

	if parentID == nil {
		return cursorParentID == nil
	}

	return cursorParentID != nil && *cursorParentID == *parentID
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
