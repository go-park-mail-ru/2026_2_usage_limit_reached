package handlers

import (
	"fmt"
	"net/http"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
)

const (
	heartbeatMessage            = ": heartbeat\n\n"
	notificationsChangedMessage = "event: notifications_changed\n" +
		"data: {}\n\n"
)

type StreamSubscriber interface {
	Subscribe(uuid.UUID) (<-chan struct{}, func(), bool)
}

type StreamHandler struct {
	subscriber StreamSubscriber
	shutdown   <-chan struct{}
}

func NewStreamHandler(subscriber StreamSubscriber, shutdown <-chan struct{}) *StreamHandler {
	return &StreamHandler{subscriber: subscriber, shutdown: shutdown}
}

func (h *StreamHandler) Stream(w http.ResponseWriter, r *http.Request) {
	user, ok := middleware.UserInfoFromContext(r.Context())
	if !ok || user == nil {
		response.ErrorUnauthorized(w)
		return
	}

	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
		response.ErrorInternal(w)
		return
	}

	events, unsubscribe, ok := h.subscriber.Subscribe(user.ID)
	if !ok {
		response.ErrorTooManyRequests(w)
		return
	}
	defer unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	if err := controller.Flush(); err != nil {
		return
	}
	if err := controller.SetWriteDeadline(time.Time{}); err != nil {
		return
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	lifetime := time.NewTimer(30 * time.Minute)
	defer lifetime.Stop()

	for {
		var message string
		select {
		case <-r.Context().Done():
			return
		case <-h.shutdown:
			return
		case <-lifetime.C:
			return
		case <-heartbeat.C:
			message = heartbeatMessage
		case <-events:
			message = notificationsChangedMessage
		}

		if err := controller.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return
		}
		if _, err := fmt.Fprint(w, message); err != nil {
			return
		}
		if err := controller.Flush(); err != nil {
			return
		}
		if err := controller.SetWriteDeadline(time.Time{}); err != nil {
			return
		}
	}
}
