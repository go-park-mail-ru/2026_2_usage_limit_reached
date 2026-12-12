package handlers

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
)

type YooKassaWebhookHandler struct {
	uc        MonetizationUsecase
	validator *validator.Validator
	logger    *slog.Logger
}

func NewYooKassaWebhookHandler(uc MonetizationUsecase, v *validator.Validator, logger *slog.Logger) *YooKassaWebhookHandler {
	return &YooKassaWebhookHandler{uc: uc, validator: v, logger: logger}
}

// @Summary Обработка уведомлений ЮKassa
// @Description Принимает payment.succeeded и payment.canceled без пользовательской сессии и CSRF-токена. Проверяет актуальный платёж через API ЮKassa. Возвращает HTTP 200 без тела после commit или для уже обработанного события; ошибки не подтверждают доставку уведомления.
// @Tags payments
// @Accept json
// @Param webhook body dto.YooKassaWebhook true "Уведомление ЮKassa: type=notification, event=payment.succeeded или payment.canceled, object.id — ID платежа провайдера"
// @Success 200 "Уведомление обработано или уже было обработано; тело ответа отсутствует"
// @Failure 400 {object} response.ErrorResponse "Некорректное уведомление или результат проверки платежа"
// @Failure 404 {object} response.ErrorResponse "Заказ или связанный объект не найден"
// @Failure 409 {object} response.ErrorResponse "Конфликт события с подтверждённым состоянием платежа"
// @Failure 500 {object} response.ErrorResponse "Ошибка API провайдера, зависимого сервиса или БД"
// @Router /webhooks/yookassa [post]
func (h *YooKassaWebhookHandler) HandleYooKassaWebhook(w http.ResponseWriter, r *http.Request) {
	var webhook dto.YooKassaWebhook
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&webhook); err != nil {
		response.ErrorBadRequest(w)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		response.ErrorBadRequest(w)
		return
	}
	if err := webhook.Validate(h.validator); err != nil {
		handleError(r.Context(), h.logger, w, "validate YooKassa webhook", err)
		return
	}
	if err := h.uc.HandleYooKassaWebhook(r.Context(), webhook.Event, webhook.Object.ID); err != nil {
		handleError(r.Context(), h.logger, w, "handle YooKassa webhook", err)
		return
	}
	w.WriteHeader(http.StatusOK)
}
