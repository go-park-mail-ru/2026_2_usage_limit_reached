package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/feed"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const pathKeyID = "id"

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
	const action = "create comment"

	ctx := r.Context()
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		handleError(ctx, h.logger, w, action, errors.New("missing or invalid user id in context"))
		return
	}

	postID, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, fmt.Errorf("invalid post id: %w", err))
		return
	}

	var req dto.CreateCommentRequest
	if err := response.DecodeJSON(w, r, &req); err != nil {
		handleError(ctx, h.logger, w, action, fmt.Errorf("invalid request body: %w: %w", validator.ErrValidation, err))
		return
	}

	comment, err := h.uc.CreateComment(ctx, userID, postID, req)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	response.WriteJSON(w, http.StatusCreated, comment)
}

// Comments возвращает корневые комментарии поста.
// @Summary Получить комментарии поста
// @Description Для следующей порции передайте next_cursor в cursor. Значение null означает конец списка. Ответ всегда содержит total_count с числом живых комментариев всех уровней. Каждая строка содержит replies_count, can_edit и can_delete, а корневые строки — thread_replies_count с числом живых ответов всей ветки.
// @Tags posts
// @Produce json
// @Param id path string true "ID поста" Format(uuid)
// @Param sort query string false "Сортировка, по умолчанию new" Enums(new, old, popular)
// @Param limit query integer false "Размер порции"
// @Param cursor query string false "Курсор следующей порции"
// @Success 200 {object} dto.RootCommentsPageResponse
// @Failure 400 {object} response.ErrorResponse "Некорректные параметры или курсор"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост не найден"
// @Failure 409 {object} response.ErrorResponse "Изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка доступа временно недоступна"
// @Router /posts/{id}/comments [get]
func (h *PostHandler) Comments(w http.ResponseWriter, r *http.Request) {
	const action = "list comments"

	ctx := r.Context()
	postID, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	params, rawCursor := h.commentListParams(ctx, r, postID, nil)

	var page *dto.CommentPage[string]
	switch params.Sort {
	case sortByNew:
		page, err = loadCommentPage(ctx, params, rawCursor, TimedCommentsCursor, h.uc.GetNewComments, timedCursorScope)
	case sortByOld:
		page, err = loadCommentPage(ctx, params, rawCursor, TimedCommentsCursor, h.uc.GetOldComments, timedCursorScope)
	case sortByPopular:
		page, err = loadCommentPage(ctx, params, rawCursor, PopularCommentsCursor, h.uc.GetPopularComments, popularCursorScope)
	default:
		err = fmt.Errorf("invalid comment sort: %w", validator.ErrValidation)
	}

	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	resp := dto.CommentsPageResponse{Items: page.Items, NextCursor: page.Next}
	if page.TotalCount != nil {
		response.WriteJSON(w, http.StatusOK, dto.RootCommentsPageResponse{
			CommentsPageResponse: resp,
			TotalCount:           *page.TotalCount,
		})

		return
	}

	response.WriteJSON(w, http.StatusOK, resp)
}

// CommentReplies возвращает ветку ответов на комментарий плоским списком в порядке DFS.
// @Summary Получить ветку ответов на комментарий
// @Description Возвращает все ответы ветки на любых уровнях в порядке обхода в глубину: родитель идёт раньше потомков, сортировка применяется к ответам одного родителя. Сам комментарий comment_id в items не входит. Для следующей порции передайте next_cursor в cursor. Значение null означает конец списка. Каждая строка содержит replies_count, can_edit и can_delete.
// @Tags posts
// @Produce json
// @Param id path string true "ID поста" Format(uuid)
// @Param comment_id path string true "ID корневого комментария ветки" Format(uuid)
// @Param sort query string false "Сортировка, по умолчанию new" Enums(new, old, popular)
// @Param limit query integer false "Размер порции"
// @Param cursor query string false "Курсор следующей порции"
// @Success 200 {object} dto.CommentsPageResponse
// @Failure 400 {object} response.ErrorResponse "Некорректные параметры или курсор"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост или комментарий не найден"
// @Failure 409 {object} response.ErrorResponse "Изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка доступа временно недоступна"
// @Router /posts/{id}/comments/{comment_id}/replies [get]
func (h *PostHandler) CommentReplies(w http.ResponseWriter, r *http.Request) {
	const action = "list comment replies"

	ctx := r.Context()
	commentID, err := pathUUID(r, "comment_id")
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	postID, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	params, rawCursor := h.commentListParams(ctx, r, postID, &commentID)

	var page *dto.CommentPage[string]
	switch params.Sort {
	case sortByNew:
		page, err = loadCommentPage(ctx, params, rawCursor, CommentBranchCursor, h.uc.GetNewCommentReplies, branchCursorScope)
	case sortByOld:
		page, err = loadCommentPage(ctx, params, rawCursor, CommentBranchCursor, h.uc.GetOldCommentReplies, branchCursorScope)
	case sortByPopular:
		page, err = loadCommentPage(ctx, params, rawCursor, CommentBranchCursor, h.uc.GetPopularCommentReplies, branchCursorScope)
	default:
		err = fmt.Errorf("invalid comment sort: %w", validator.ErrValidation)
	}

	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	response.WriteJSON(w, http.StatusOK, dto.CommentsPageResponse{Items: page.Items, NextCursor: page.Next})
}

func (h *PostHandler) commentListParams(ctx context.Context, r *http.Request, postID uuid.UUID, parentID *uuid.UUID) (dto.CommentListParams, string) {
	query := r.URL.Query()
	sort := query.Get(sortField)
	if sort == "" {
		sort = sortByNew
	}

	return dto.CommentListParams{
		ViewerID: util.GetUserIDFromContext(ctx),
		PostID:   postID,
		ParentID: parentID,
		Sort:     sort,
		Limit:    feed.ParseLimit(query.Get(limitField), h.validator.DefaultFeedLimit(), h.validator.MaxFeedLimit()),
	}, query.Get(cursorField)
}

func pathUUID(r *http.Request, key string) (uuid.UUID, error) {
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
	const action = "edit comment"

	ctx := r.Context()
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		handleError(ctx, h.logger, w, action, errors.New("missing or invalid user id in context"))
		return
	}

	id, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	var req dto.UpdateCommentRequest
	if err := response.DecodeJSON(w, r, &req); err != nil {
		handleError(ctx, h.logger, w, action, fmt.Errorf("invalid request body: %w: %w", validator.ErrValidation, err))
		return
	}

	comment, err := h.uc.UpdateComment(ctx, userID, id, req)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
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
	const action = "delete comment"

	ctx := r.Context()
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		handleError(ctx, h.logger, w, action, errors.New("missing or invalid user id in context"))
		return
	}

	id, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	if err := h.uc.DeleteComment(ctx, userID, id); err != nil {
		handleError(ctx, h.logger, w, action, err)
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
	const action = "like comment"

	ctx := r.Context()
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		handleError(ctx, h.logger, w, action, errors.New("missing or invalid user id in context"))
		return
	}

	id, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	count, err := h.uc.LikeComment(ctx, userID, id)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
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
	const action = "unlike comment"

	ctx := r.Context()
	userID := util.GetUserIDFromContext(ctx)
	if userID == nil || *userID == uuid.Nil {
		handleError(ctx, h.logger, w, action, errors.New("missing or invalid user id in context"))
		return
	}

	id, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	count, err := h.uc.DeleteCommentLike(ctx, userID, id)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	response.WriteJSON(w, http.StatusOK, dto.CommentLikeResponse{
		LikesCount: count,
		LikedByMe:  false,
	})
}

// CommentContext возвращает комментарий и цепочку его родителей.
// @Summary Получить контекст комментария
// @Tags posts
// @Produce json
// @Param id path string true "ID поста" Format(uuid)
// @Param comment_id path string true "ID комментария" Format(uuid)
// @Success 200 {object} dto.CommentContextResponse
// @Failure 400 {object} response.ErrorResponse "Некорректный ID"
// @Failure 403 {object} response.ErrorResponse "Нет доступа к посту"
// @Failure 404 {object} response.ErrorResponse "Пост или комментарий не найден"
// @Failure 409 {object} response.ErrorResponse "Изменился доступ к посту"
// @Failure 500 {object} response.ErrorResponse "Внутренняя ошибка сервера"
// @Failure 503 {object} response.ErrorResponse "Проверка доступа временно недоступна"
// @Router /posts/{id}/comments/{comment_id}/context [get]
func (h *PostHandler) CommentContext(w http.ResponseWriter, r *http.Request) {
	const action = "get comment context"

	ctx := r.Context()
	postID, err := pathUUID(r, pathKeyID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	commentID, err := pathUUID(r, "comment_id")
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	result, err := h.uc.GetCommentContext(ctx, util.GetUserIDFromContext(ctx), postID, commentID)
	if err != nil {
		handleError(ctx, h.logger, w, action, err)
		return
	}

	response.WriteJSON(w, http.StatusOK, result)
}
