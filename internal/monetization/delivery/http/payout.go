package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
)

type PayoutHandler struct {
	uc        MonetizationUsecase
	validator *validator.Validator
	logger    *slog.Logger
}

func NewPayoutHandler(uc MonetizationUsecase, v *validator.Validator, logger *slog.Logger) *PayoutHandler {
	return &PayoutHandler{uc: uc, validator: v, logger: logger}
}

// @Summary Настройки привязки карты для выплат автору
// @Description Возвращает account_id для виджета выплат, маску сохранённой карты и ставку комиссии Posty.
// @Tags payouts
// @Produce json
// @Security CookieAuth
// @Success 200 {object} dto.PayoutSettings
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/payout-settings [get]
func (h *PayoutHandler) GetPayoutSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := util.GetUserIDFromContext(r.Context())
	if id == nil || *id == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	result, err := h.uc.GetPayoutSettings(r.Context(), *id)
	if err != nil {
		handleError(r.Context(), h.logger, w, "get payout settings", err)
		return
	}
	if result == nil {
		handleError(r.Context(), h.logger, w, "get payout response", errors.New("empty payout response"))
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

// @Summary Привязка карты автора для выплат
// @Description Принимает payout_token из виджета ЮKassa и явное согласие на выплаты. Полный номер карты и CVV передавать не нужно. Запрос выполняется после создания профиля автора.
// @Tags payouts
// @Accept json
// @Security CookieAuth
// @Param request body dto.BindPayoutMethodRequest true "Токен виджета, последние четыре цифры, тип карты и consent=true"
// @Success 204 "Карта привязана"
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Failure 503 {object} response.ErrorResponse
// @Router /profile/me/payout-method [put]
func (h *PayoutHandler) BindPayoutMethod(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := util.GetUserIDFromContext(r.Context())
	if id == nil || *id == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	var req dto.BindPayoutMethodRequest
	if err := response.DecodeJSON(w, r, &req); err != nil {
		response.ErrorBadRequest(w)
		return
	}
	if err := req.Validate(h.validator); err != nil {
		handleError(r.Context(), h.logger, w, "validate payout method", err)
		return
	}
	if err := h.uc.BindPayoutMethod(r.Context(), *id, req); err != nil {
		handleError(r.Context(), h.logger, w, "bind payout method", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary Отвязка карты и отзыв согласия на будущие выплаты
// @Description Не отменяет уже запрошенные выплаты. Для новых запросов потребуется привязать карту.
// @Tags payouts
// @Security CookieAuth
// @Success 204 "Карта отвязана"
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/payout-method [delete]
func (h *PayoutHandler) RevokePayoutMethod(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := util.GetUserIDFromContext(r.Context())
	if id == nil || *id == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	if err := h.uc.RevokePayoutMethod(r.Context(), *id); err != nil {
		handleError(r.Context(), h.logger, w, "revoke payout method", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// @Summary Последние выплаты текущего автора
// @Description Возвращает последние запросы на вывод, их суммы и локальные статусы. Комиссия удерживается при начислении дохода, при выводе повторно не удерживается. Токены карт не возвращаются.
// @Tags payouts
// @Produce json
// @Security CookieAuth
// @Param limit query int false "Количество записей; значения вне диапазона 1–50 заменяются на 20" default(20)
// @Success 200 {object} dto.PayoutListResponse
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/payouts [get]
func (h *PayoutHandler) GetAuthorPayouts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := util.GetUserIDFromContext(r.Context())
	if id == nil || *id == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			response.ErrorBadRequest(w)
			return
		}
		limit = parsed
	}
	result, err := h.uc.GetAuthorPayouts(r.Context(), *id, limit)
	if err != nil {
		handleError(r.Context(), h.logger, w, "get author payouts", err)
		return
	}
	if result == nil {
		handleError(r.Context(), h.logger, w, "get payout response", errors.New("empty payout response"))
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

// @Summary Баланс текущего автора
// @Description Суммы в копейках: доступно к выводу и успешно выплачено. Доход начисляется после подтверждения оплаты за вычетом комиссии Posty.
// @Tags payouts
// @Produce json
// @Security CookieAuth
// @Success 200 {object} dto.AuthorBalance
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /profile/me/balance [get]
func (h *PayoutHandler) GetAuthorBalance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := util.GetUserIDFromContext(r.Context())
	if id == nil || *id == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	result, err := h.uc.GetAuthorBalance(r.Context(), *id)
	if err != nil {
		handleError(r.Context(), h.logger, w, "get author balance", err)
		return
	}
	if result == nil {
		handleError(r.Context(), h.logger, w, "get author balance", errors.New("empty author balance"))
		return
	}
	response.WriteJSON(w, http.StatusOK, result)
}

// @Summary Запрос выплаты автору
// @Description Резервирует выбранную сумму с баланса. request_key — UUID, который сохраняется при повторе запроса. Выплата выполняется фоновым обработчиком. Лимит одной выплаты на карту: от 500 до 50000000 копеек.
// @Tags payouts
// @Accept json
// @Produce json
// @Security CookieAuth
// @Param request body dto.CreatePayoutRequest true "Сумма в копейках и ключ идемпотентности"
// @Success 202 {object} dto.PayoutResponse
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 409 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Failure 503 {object} response.ErrorResponse
// @Router /profile/me/payouts [post]
func (h *PayoutHandler) CreateAuthorPayout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := util.GetUserIDFromContext(r.Context())
	if id == nil || *id == uuid.Nil {
		response.ErrorUnauthorized(w)
		return
	}
	var req dto.CreatePayoutRequest
	if err := response.DecodeJSON(w, r, &req); err != nil {
		response.ErrorBadRequest(w)
		return
	}
	if err := req.Validate(h.validator); err != nil {
		handleError(r.Context(), h.logger, w, "validate author payout", err)
		return
	}
	result, err := h.uc.CreateAuthorPayout(r.Context(), *id, req)
	if err != nil {
		handleError(r.Context(), h.logger, w, "request author payout", err)
		return
	}
	if result == nil {
		handleError(r.Context(), h.logger, w, "request author payout", errors.New("empty author payout"))
		return
	}
	response.WriteJSON(w, http.StatusAccepted, result)
}
