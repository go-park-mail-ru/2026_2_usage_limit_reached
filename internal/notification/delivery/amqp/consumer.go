package amqp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	eventsQueue     = "notification.events"
	retryExchange   = "notification.retry"
	retryRoutingKey = "notification.retry"
	reconnectDelay  = 3 * time.Second
	handleTimeout   = 5 * time.Second
)

type NotificationUsecase interface {
	ProcessEvent(ctx context.Context, event *dto.EventInput) error
}

type Consumer struct {
	cfg            rabbitmq.RabbitMQConfig
	usecase        NotificationUsecase
	retryPublisher *rabbitmq.Publisher
	logger         *slog.Logger
}

func NewConsumer(cfg rabbitmq.RabbitMQConfig, uc NotificationUsecase, logger *slog.Logger) *Consumer {
	return &Consumer{
		cfg:            cfg,
		usecase:        uc,
		retryPublisher: rabbitmq.NewPublisher(cfg, retryExchange),
		logger:         logger,
	}
}

func (c *Consumer) Run(ctx context.Context) {
	defer c.retryPublisher.Close()

	for ctx.Err() == nil {
		err := c.consume(ctx)
		if ctx.Err() != nil {
			return
		}

		c.logger.ErrorContext(ctx, "notification consumer disconnected", "error", err)

		select {
		case <-ctx.Done():
			return
		case <-time.After(reconnectDelay):
		}
	}
}

func (c *Consumer) consume(ctx context.Context) error {
	broker, err := rabbitmq.NewClient(c.cfg)
	if err != nil {
		return err
	}
	defer broker.Close()

	deliveries, err := broker.Consume(ctx, eventsQueue)
	if err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("notification deliveries closed")
			}

			if err := c.processDelivery(ctx, delivery); err != nil {
				return err
			}
		}
	}
}

func (c *Consumer) processDelivery(ctx context.Context, delivery amqp.Delivery) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	event, err := decodeEvent(delivery.Body)
	if err != nil {
		c.logger.WarnContext(ctx, "invalid notification message", "message_id", delivery.MessageId, "error", err)
		return delivery.Nack(false, false)
	}

	handleCtx, cancel := context.WithTimeout(ctx, handleTimeout)
	err = c.usecase.ProcessEvent(handleCtx, event)

	cancel()

	switch {
	case err == nil:
		return delivery.Ack(false)
	case errors.Is(err, models.ErrInvalidEvent):
		c.logger.WarnContext(ctx, "invalid notification event", "event_id", event.ID, "error", err)
		return delivery.Nack(false, false)
	case ctx.Err() != nil:
		return ctx.Err()
	}

	c.logger.ErrorContext(ctx, "notification event processing failed", "event_id", event.ID, "error", err)

	if err := c.retryPublisher.Publish(ctx, retryRoutingKey, event.ID.String(), delivery.Body); err != nil {
		return fmt.Errorf("publish retry for %s: %w", event.ID, err)
	}

	return delivery.Ack(false)
}
