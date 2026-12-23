package amqp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/amqp/mock_delivery_amqp"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const testMessage = `{"event_id":"00000000-0000-4000-8000-000000000001","source":"content","type":"comment_created","occurred_at":"2026-12-15T09:00:00Z","payload":{}}`

func TestProcessDeliveryRetries(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		count                          any
		usecaseErr, publishErr, ackErr error
		wantCalls                      int
		wantAck, wantNack, wantErr     bool
		next                           int32
	}{
		{name: "first failure", usecaseErr: errors.New("database"), wantCalls: 1, wantAck: true, next: 1},
		{name: "last retry scheduled", count: int32(99), usecaseErr: errors.New("database"), wantCalls: 1, wantAck: true, next: 100},
		{name: "retries exhausted", count: int32(100), usecaseErr: errors.New("database"), wantNack: true},
		{name: "invalid event", usecaseErr: models.ErrInvalidEvent, wantNack: true},
		{name: "invalid count", count: "bad", usecaseErr: errors.New("database"), wantNack: true},
		{name: "publish fails", usecaseErr: errors.New("database"), publishErr: errors.New("broker"), wantCalls: 1, wantErr: true, next: 1},
		{name: "success", wantAck: true},
		{name: "ack lost after successful retry publish", usecaseErr: errors.New("database"), wantCalls: 1, wantAck: true, wantErr: true, ackErr: amqp.ErrClosed, next: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ack := mock_delivery_amqp.NewMockAcknowledger(t)
			pub := mock_delivery_amqp.NewMockRetryPublisher(t)
			uc := mock_delivery_amqp.NewMockNotificationUsecase(t)
			uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).Return(tc.usecaseErr).Once()
			if tc.wantAck {
				ack.EXPECT().Ack(uint64(0), false).Return(tc.ackErr).Once()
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

func TestWorkersDrainActiveDeliveries(t *testing.T) {
	intake, stop := context.WithCancel(t.Context())
	defer stop()

	ack := mock_delivery_amqp.NewMockAcknowledger(t)
	uc := mock_delivery_amqp.NewMockNotificationUsecase(t)
	started := make(chan context.Context, 4)
	release := make(chan struct{})
	uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ *dto.EventInput) error {
			started <- ctx
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}).Times(4)
	for tag := uint64(1); tag <= 4; tag++ {
		ack.EXPECT().Ack(tag, false).Return(nil).Once()
	}

	deliveries := make(chan amqp.Delivery, 5)
	for tag := uint64(1); tag <= 4; tag++ {
		deliveries <- amqp.Delivery{Acknowledger: ack, DeliveryTag: tag, Body: []byte(testMessage)}
	}
	c := Consumer{workers: 4, usecase: uc}
	done := make(chan error, 1)
	go func() {
		_, err := c.runWorkers(intake, stop, consumerSession{deliveries: deliveries, close: func() error { return nil }}, time.Second)
		done <- err
	}()
	active := make([]context.Context, 0, 4)
	for range 4 {
		select {
		case ctx := <-started:
			active = append(active, ctx)
		case <-time.After(time.Second):
			t.Fatal("expected four active workers")
		}
	}
	stop()
	deliveries <- amqp.Delivery{Acknowledger: ack, DeliveryTag: 5, Body: []byte(testMessage)}
	for _, ctx := range active {
		require.NoError(t, ctx.Err())
	}
	close(release)
	require.NoError(t, <-done)
}

func TestWorkersLeaveRetryUnackedOnShutdownOrDisconnect(t *testing.T) {
	for _, disconnect := range []bool{false, true} {
		name := "shutdown deadline"
		if disconnect {
			name = "connection lost"
		}
		t.Run(name, func(t *testing.T) {
			intake, stop := context.WithCancel(t.Context())
			defer stop()

			ack := mock_delivery_amqp.NewMockAcknowledger(t)
			uc := mock_delivery_amqp.NewMockNotificationUsecase(t)
			pub := mock_delivery_amqp.NewMockRetryPublisher(t)
			uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).Return(errors.New("database")).Once()
			publishing := make(chan struct{})
			pub.EXPECT().Publish(mock.Anything, mock.Anything).
				RunAndReturn(func(ctx context.Context, _ messaging.PublishRequest) error {
					close(publishing)
					<-ctx.Done()
					return ctx.Err()
				}).Once()

			deliveries := make(chan amqp.Delivery, 1)
			deliveries <- amqp.Delivery{Acknowledger: ack, Body: []byte(testMessage)}
			disconnected := make(chan *amqp.Error, 1)
			c := Consumer{workers: 4, usecase: uc, retryPublisher: pub, maxRetries: 100, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			done := make(chan error, 1)
			brokerClosed := make(chan struct{})
			go func() {
				_, err := c.runWorkers(intake, stop, consumerSession{deliveries: deliveries, disconnected: disconnected, close: func() error {
					close(brokerClosed)
					return nil
				}}, 0)
				done <- err
			}()
			select {
			case <-publishing:
			case <-time.After(time.Second):
				t.Fatal("expected retry publication")
			}
			if disconnect {
				disconnected <- &amqp.Error{Reason: "connection lost"}
			} else {
				stop()
			}
			require.Error(t, <-done)
			select {
			case <-brokerClosed:
			default:
				t.Fatal("consumer connection was not closed")
			}
		})
	}
}

func TestNewConsumerLogger(t *testing.T) {
	cfg := DefaultConfig()
	consumer := NewConsumer(rabbitmq.DefaultConfig(), cfg, nil, nil)
	require.Same(t, slog.Default(), consumer.logger)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	consumer = NewConsumer(rabbitmq.DefaultConfig(), cfg, nil, logger)
	require.Same(t, logger, consumer.logger)
}

func TestWorkersDrainAfterRetryPublishFails(t *testing.T) {
	intake, stop := context.WithCancel(t.Context())
	defer stop()

	ack := mock_delivery_amqp.NewMockAcknowledger(t)
	uc := mock_delivery_amqp.NewMockNotificationUsecase(t)
	pub := mock_delivery_amqp.NewMockRetryPublisher(t)
	active := make(chan struct{})
	uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ *dto.EventInput) error {
			close(active)
			<-intake.Done()
			return ctx.Err()
		}).Once()
	uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).Return(errors.New("database")).Once()
	pub.EXPECT().Publish(mock.Anything, mock.Anything).Return(errors.New("retry broker unavailable")).Once()
	ack.EXPECT().Ack(uint64(1), false).Return(nil).Once()

	deliveries := make(chan amqp.Delivery)
	c := Consumer{workers: 2, usecase: uc, retryPublisher: pub, maxRetries: 100, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	done := make(chan error, 1)
	go func() {
		_, err := c.runWorkers(intake, stop, consumerSession{deliveries: deliveries, close: func() error { return nil }}, time.Second)
		done <- err
	}()
	deliveries <- amqp.Delivery{Acknowledger: ack, DeliveryTag: 1, Body: []byte(testMessage)}
	select {
	case <-active:
	case <-time.After(time.Second):
		t.Fatal("expected an active delivery")
	}
	deliveries <- amqp.Delivery{Acknowledger: ack, DeliveryTag: 2, Body: []byte(testMessage)}
	require.ErrorContains(t, <-done, "publish retry")
}

func TestWorkersCloseBrokerBeforeWaitingForCancelledHandler(t *testing.T) {
	intake, stop := context.WithCancel(t.Context())
	defer stop()

	ack := mock_delivery_amqp.NewMockAcknowledger(t)
	uc := mock_delivery_amqp.NewMockNotificationUsecase(t)
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	uc.EXPECT().ProcessEvent(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ *dto.EventInput) error {
			close(started)
			<-ctx.Done()
			close(cancelled)
			<-release
			return ctx.Err()
		}).Once()

	deliveries := make(chan amqp.Delivery, 1)
	deliveries <- amqp.Delivery{Acknowledger: ack, Body: []byte(testMessage)}
	brokerClosed := make(chan struct{})
	done := make(chan error, 1)
	c := Consumer{workers: 1, usecase: uc}
	go func() {
		_, err := c.runWorkers(intake, stop, consumerSession{deliveries: deliveries, close: func() error {
			close(brokerClosed)
			return nil
		}}, 0)
		done <- err
	}()

	for _, step := range []<-chan struct{}{started, cancelled, brokerClosed} {
		select {
		case <-step:
		case <-time.After(time.Second):
			t.Fatal("worker shutdown did not reach expected step")
		}
		if step == started {
			stop()
		}
	}
	select {
	case err := <-done:
		t.Fatalf("consumer returned before the handler exited: %v", err)
	default:
	}
	release <- struct{}{}
	require.ErrorContains(t, <-done, "shutdown deadline exceeded")
}

func TestReconnectBackoff(t *testing.T) {
	failures := 0
	for _, want := range []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 32 * time.Second, time.Minute, time.Minute,
	} {
		delay, next := reconnectBackoff(failures, 0)
		require.Equal(t, want, delay)
		failures = next
	}
	delay, next := reconnectBackoff(failures, time.Minute-time.Nanosecond)
	require.Equal(t, time.Minute, delay)
	require.Equal(t, failures, next)

	delay, next = reconnectBackoff(failures, time.Minute)
	require.Equal(t, time.Second, delay)
	require.Equal(t, 1, next)
}

func TestConsumerStopsDuringReconnectWait(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	pub := mock_delivery_amqp.NewMockRetryPublisher(t)
	pub.EXPECT().Close().Once()
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()
	c := Consumer{retryPublisher: pub, logger: slog.New(slog.NewTextHandler(writer, nil))}
	done := make(chan struct{})
	go func() {
		c.Run(ctx)
		close(done)
	}()
	logged := make(chan struct{})
	go func() {
		_, _ = bufio.NewReader(reader).ReadString('\n')
		close(logged)
	}()
	select {
	case <-logged:
	case <-time.After(time.Second):
		t.Fatal("consumer did not attempt to connect")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("consumer did not stop after cancellation")
	}
}
