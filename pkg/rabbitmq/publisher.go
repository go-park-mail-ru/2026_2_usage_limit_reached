package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"time"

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

func (p *Publisher) connect() error {
	client, err := NewClient(p.cfg)
	if err != nil {
		return err
	}

	ch, err := client.conn.Channel()
	if err != nil {
		client.Close()
		return fmt.Errorf("open channel: %w", err)
	}

	if err := ch.Confirm(false); err != nil {
		client.Close()
		return fmt.Errorf("enable publisher confirms: %w", err)
	}

	p.client = client
	p.channel = ch
	p.confirms = ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	p.returns = ch.NotifyReturn(make(chan amqp.Return, 1))

	return nil
}

func (p *Publisher) Close() {
	if p.client != nil {
		p.client.Close()
		p.client = nil
	}
}

func (p *Publisher) Publish(ctx context.Context, key, id string, body []byte) error {
	if p.client == nil || p.channel.IsClosed() {
		p.Close()

		if err := p.connect(); err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	err := p.channel.PublishWithContext(ctx, p.exchange, key, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    id,
		Body:         body,
	})
	if err == nil {
		err = p.waitConfirm(ctx)
	}

	if err != nil {
		p.Close()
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
