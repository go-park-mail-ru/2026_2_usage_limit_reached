package amqp

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/amqp/mock_delivery_amqp"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const testMessage = `{"event_id":"00000000-0000-4000-8000-000000000001","source":"content","type":"comment_created","occurred_at":"2026-12-15T09:00:00Z","payload":{}}`

func TestProcessDeliveryRetries(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		count                      any
		usecaseErr, publishErr     error
		wantCalls                  int
		wantAck, wantNack, wantErr bool
		next                       int32
	}{
		{name: "first failure", usecaseErr: errors.New("database"), wantCalls: 1, wantAck: true, next: 1},
		{name: "last retry scheduled", count: int32(99), usecaseErr: errors.New("database"), wantCalls: 1, wantAck: true, next: 100},
		{name: "retries exhausted", count: int32(100), usecaseErr: errors.New("database"), wantNack: true},
		{name: "invalid event", usecaseErr: models.ErrInvalidEvent, wantNack: true},
		{name: "invalid count", count: "bad", usecaseErr: errors.New("database"), wantNack: true},
		{name: "publish fails", usecaseErr: errors.New("database"), publishErr: errors.New("broker"), wantCalls: 1, wantErr: true, next: 1},
		{name: "success", wantAck: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ack := NewMockAcknowledger(t)
			pub := mock_delivery_amqp.NewMockRetryPublisher(t)
			uc := mock_delivery_amqp.NewMockNotificationUsecase(t)
			uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).Return(tc.usecaseErr).Once()
			if tc.wantAck {
				ack.EXPECT().Ack(uint64(0), false).Return(nil).Once()
			}
			if tc.wantNack {
				ack.EXPECT().Nack(uint64(0), false, false).Return(nil).Once()
			}
			if tc.wantCalls == 1 {
				pub.EXPECT().Publish(mock.Anything, mock.MatchedBy(func(req messaging.PublishRequest) bool {
					return req.Key == retryRoutingKey && req.ID == "00000000-0000-4000-8000-000000000001" &&
						string(req.Body) == testMessage && req.Headers["other"] == "kept" && req.Headers[retryCountHeader] == tc.next
				})).Return(tc.publishErr).Once()
			}
			c := Consumer{usecase: uc, retryPublisher: pub, maxRetries: 100, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			headers := amqp.Table{"other": "kept"}
			if tc.count != nil {
				headers[retryCountHeader] = tc.count
			}
			err := c.processDelivery(t.Context(), amqp.Delivery{Acknowledger: ack, Body: []byte(testMessage), Headers: headers})
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
