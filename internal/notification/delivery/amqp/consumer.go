package amqp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	contentcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/content"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/backoff"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/messaging"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	eventsQueue      = "notification.events"
	retryExchange    = "notification.retry"
	retryRoutingKey  = "notification.retry"
	reconnectInitial = time.Second
	reconnectMax     = time.Minute
	reconnectStable  = time.Minute
	handleTimeout    = 5 * time.Second
	shutdownTimeout  = 30 * time.Second
	retryCountHeader = "notification-retry-count"
)

type Config struct {
	MaxRetries int `mapstructure:"max_retries"`
	Workers    int `mapstructure:"workers"`
}

func DefaultConfig() Config { return Config{MaxRetries: 100, Workers: 4} }

func (c Config) Validate() error {
	if c.Workers < 1 || c.Workers > 65535 {
		return fmt.Errorf("notification consumer: workers must be between 1 and 65535, got %d", c.Workers)
	}
	if c.MaxRetries < 0 || int64(c.MaxRetries) > 2147483647 {
		return fmt.Errorf("notification consumer: max_retries must be between 0 and 2147483647, got %d", c.MaxRetries)
	}
	return nil
}

type retryPublisher interface {
	Publish(context.Context, messaging.PublishRequest) error
	Close()
}

type NotificationUsecase interface {
	ProcessEvent(ctx context.Context, event *dto.EventInput) error
}

type Consumer struct {
	cfg            rabbitmq.RabbitMQConfig
	usecase        NotificationUsecase
	retryPublisher retryPublisher
	retryMu        sync.Mutex
	workers        int
	maxRetries     int
	logger         *slog.Logger
}

func NewConsumer(cfg rabbitmq.RabbitMQConfig, consumerCfg Config, uc NotificationUsecase, logger *slog.Logger) *Consumer {
	if logger == nil {
		logger = slog.Default()
	}

	return &Consumer{
		cfg:            cfg,
		usecase:        uc,
		retryPublisher: rabbitmq.NewPublisher(cfg, retryExchange),
		maxRetries:     consumerCfg.MaxRetries,
		workers:        consumerCfg.Workers,
		logger:         logger,
	}
}

func (c *Consumer) Run(ctx context.Context) {
	defer c.retryPublisher.Close()

	failures := 0
	for ctx.Err() == nil {
		err, connectedFor := c.consume(ctx)
		if ctx.Err() != nil {
			if err != nil {
				c.logger.WarnContext(ctx, "notification consumer stopped with unfinished work", "error", err)
			}
			return
		}

		delay, nextFailures := reconnectBackoff(failures, connectedFor)
		failures = nextFailures
		c.logger.ErrorContext(ctx, "notification consumer disconnected", "error", err, "retry_in", delay)

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func reconnectBackoff(failures int, connectedFor time.Duration) (time.Duration, int) {
	if connectedFor >= reconnectStable {
		failures = 0
	}
	
	delay := backoff.Exponential(failures, reconnectInitial, reconnectMax)
	if delay < reconnectMax {
		failures++
	}

	return delay, failures
}

func (c *Consumer) consume(ctx context.Context) (error, time.Duration) {
	broker, err := rabbitmq.NewClient(c.cfg)
	if err != nil {
		return err, 0
	}

	intakeCtx, stopIntake := context.WithCancel(ctx)
	defer stopIntake()

	setupClosed := make(chan struct{})
	stopSetupClose := context.AfterFunc(intakeCtx, func() {
		_ = broker.Close()
		close(setupClosed)
	})

	deliveries, disconnected, err := broker.Consume(intakeCtx, eventsQueue, c.workers)
	if !stopSetupClose() {
		<-setupClosed
		return nil, 0
	}
	if err != nil {
		_ = broker.Close()
		return err, 0
	}

	session := consumerSession{deliveries: deliveries, disconnected: disconnected, close: broker.Close}
	return c.runWorkers(intakeCtx, stopIntake, session, shutdownTimeout)
}

type consumerSession struct {
	deliveries   <-chan amqp.Delivery
	disconnected <-chan *amqp.Error
	close        func() error
}

func (c *Consumer) runWorkers(intakeCtx context.Context, stopIntake context.CancelFunc, session consumerSession, grace time.Duration) (error, time.Duration) {
	started := time.Now()
	workCtx, cancelWork := context.WithCancel(context.WithoutCancel(intakeCtx))
	defer cancelWork()

	var workers sync.WaitGroup
	failed := make(chan error, 1)
	for range c.workers {
		workers.Go(func() {
			c.runWorker(intakeCtx, workCtx, session.deliveries, failed)
		})
	}

	done := make(chan struct{})
	go func() {
		workers.Wait()
		close(done)
	}()

	var err error
	var drain bool
	select {
	case err = <-failed:
		drain = true
	case cause := <-session.disconnected:
		err = disconnectError(cause)
	case <-intakeCtx.Done():
		drain = true
	}

	connectedFor := time.Since(started)
	stopIntake()
	if drain {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-done:
			select {
			case workerErr := <-failed:
				err = errors.Join(err, workerErr)
			default:
			}
		case cause := <-session.disconnected:
			err = disconnectError(cause)
		case <-timer.C:
			err = errors.Join(err, errors.New("notification consumer shutdown deadline exceeded"))
		}
	}

	cancelWork()
	_ = session.close()
	<-done
	return err, connectedFor
}

func (c *Consumer) runWorker(intakeCtx, workCtx context.Context, deliveries <-chan amqp.Delivery, failed chan<- error) {
	for {
		select {
		case <-intakeCtx.Done():
			return
		case delivery, ok := <-deliveries:
			if intakeCtx.Err() != nil {
				return
			}

			if !ok {
				c.reportWorkerError(failed, errors.New("notification deliveries closed"))
				return
			}

			err := c.processDelivery(workCtx, delivery)
			if err == nil {
				continue
			}

			c.reportWorkerError(failed, err)
			return
		}
	}
}

func (c *Consumer) reportWorkerError(failed chan<- error, err error) {
	select {
	case failed <- err:
	default:
	}
}

func disconnectError(cause *amqp.Error) error {
	if cause == nil {
		return errors.New("notification consumer channel closed")
	}
	return fmt.Errorf("notification consumer channel closed: %w", cause)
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

	handleCtx := ctx
	cancel := func() {}
	if _, isPublication := event.Payload.(*contentcontract.PostPublished); !isPublication {
		handleCtx, cancel = context.WithTimeout(ctx, handleTimeout)
	}
	err = c.usecase.ProcessEvent(handleCtx, event)
	cancel()

	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
		return delivery.Ack(false)
	case errors.Is(err, models.ErrInvalidEvent):
		c.logger.WarnContext(ctx, "invalid notification event", "event_id", event.ID, "error", err)
		return delivery.Nack(false, false)
	}

	c.logger.ErrorContext(ctx, "notification event processing failed", "event_id", event.ID, "error", err)

	count, countErr := retryCount(delivery.Headers)
	if countErr != nil {
		c.logger.WarnContext(ctx, "invalid notification retry count", "event_id", event.ID, "error", countErr)
		return delivery.Nack(false, false)
	}
	if count >= c.maxRetries {
		c.logger.ErrorContext(ctx, "notification retries exhausted", "event_id", event.ID, "retries", count)
		return delivery.Nack(false, false)
	}
	headers := make(amqp.Table, len(delivery.Headers)+1)
	for key, value := range delivery.Headers {
		headers[key] = value
	}
	headers[retryCountHeader] = int32(count + 1)

	if err := c.publishRetry(ctx, messaging.PublishRequest{Key: retryRoutingKey, ID: event.ID.String(), Body: delivery.Body, Headers: headers}); err != nil {
		return fmt.Errorf("publish retry for %s: %w", event.ID, err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	return delivery.Ack(false)
}

func (c *Consumer) publishRetry(ctx context.Context, req messaging.PublishRequest) error {
	c.retryMu.Lock()
	defer c.retryMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	return c.retryPublisher.Publish(ctx, req)
}

func retryCount(headers amqp.Table) (int, error) {
	value, ok := headers[retryCountHeader]
	if !ok {
		return 0, nil
	}
	count, ok := value.(int32)
	if !ok || count < 0 {
		return 0, fmt.Errorf("invalid %s header", retryCountHeader)
	}
	return int(count), nil
}
