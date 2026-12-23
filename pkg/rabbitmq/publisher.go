package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"
	amqp "github.com/rabbitmq/amqp091-go"
)

type Publisher struct {
	cfg      RabbitMQConfig
	exchange string
	client   *Client
	channel  *amqp.Channel
	confirms <-chan amqp.Confirmation
	returns  <-chan amqp.Return
}

func NewPublisher(cfg RabbitMQConfig, exchange string) *Publisher {
	return &Publisher{cfg: cfg, exchange: exchange}
}

func (p *Publisher) connect(ctx context.Context) error {
	client, err := newClient(ctx, p.cfg)
	if err != nil {
		return err
	}

	stop := client.interruptOnCancel(ctx)
	defer stop()

	ch, err := client.conn.Channel()
	if err != nil {
		client.abort()
		return fmt.Errorf("open channel: %w", err)
	}
	if err := ch.Confirm(false); err != nil {
		client.abort()
		return fmt.Errorf("enable publisher confirms: %w", err)
	}

	p.client = client
	p.channel = ch
	p.confirms = ch.NotifyPublish(make(chan amqp.Confirmation, p.cfg.NotifyBufferSize))
	p.returns = ch.NotifyReturn(make(chan amqp.Return, p.cfg.NotifyBufferSize))
	return nil
}

func (p *Publisher) Close() {
	if p.client != nil {
		if err := p.client.Close(); err != nil {
			slog.Warn("close rabbitmq publisher", "error", err)
		}
		p.client = nil
	}
}

func (p *Publisher) discard() {
	if p.client != nil {
		p.client.abort()
		p.client = nil
	}
}

func (p *Publisher) Publish(ctx context.Context, req messaging.PublishRequest) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}

	if p.client == nil || p.channel.IsClosed() {
		p.discard()
		if err := p.connect(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}

	stop := p.client.interruptOnCancel(ctx)
	defer stop()

	err := p.channel.PublishWithContext(ctx, p.exchange, req.Key, true, false, amqp.Publishing{
		Headers:      amqp.Table(req.Headers),
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    req.ID,
		Body:         req.Body,
	})
	if err == nil {
		err = p.waitConfirm(ctx)
	}

	if err != nil {
		p.discard()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	return err
}

func (p *Publisher) waitConfirm(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case confirm, ok := <-p.confirms:
		if !ok {
			return amqp.ErrClosed
		}

		if !confirm.Ack {
			return errors.New("rabbitmq: publish nack")
		}
	}

	select {
	case ret, ok := <-p.returns:
		if !ok {
			return amqp.ErrClosed
		}

		return fmt.Errorf("rabbitmq: returned message: %s", ret.ReplyText)
	default:
		return nil
	}
}
