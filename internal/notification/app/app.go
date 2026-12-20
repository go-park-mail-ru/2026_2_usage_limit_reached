package app

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	"github.com/gorilla/mux"
	"golang.org/x/sync/errgroup"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/config"
	amqpdelivery "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/amqp"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/repository"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
)

func Run(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return fmt.Errorf("config load error: %w", err)
	}

	appLogger := logger.New(cfg.Log)

	db, err := postgres.NewClient(cfg.Postgres)
	if err != nil {
		return fmt.Errorf("database pool initialization error: %w", err)
	}
	defer db.Close()

	notificationRepo := repository.NewRepository(db)
	notificationUC := usecase.New(notificationRepo)
	notificationConsumer := amqpdelivery.NewConsumer(cfg.RabbitMQ, notificationUC, appLogger)

	collector := metrics.New()

	router := mux.NewRouter()
	router.Use(middleware.RecoverMiddleware(appLogger), middleware.AccessLogMiddleware(appLogger))
	collector.UseHTTP(router)

	httpSrv, err := httpserver.New(cfg.Notification.HTTP, appLogger)
	if err != nil {
		return fmt.Errorf("http server initialization error: %w", err)
	}

	metricsRouter := mux.NewRouter()
	metricsRouter.Handle(cfg.Metrics.Path, collector.Handler())
	metricsConfig := cfg.Notification.HTTP
	metricsConfig.Port = cfg.Metrics.Port

	metricsSrv, err := httpserver.New(metricsConfig, appLogger)
	if err != nil {
		return fmt.Errorf("metrics server initialization error: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return httpSrv.Run(ctx, router) })
	g.Go(func() error { return metricsSrv.Run(ctx, metricsRouter) })

	g.Go(func() error {
		notificationConsumer.Run(ctx)

		return nil
	})

	return g.Wait()
}
