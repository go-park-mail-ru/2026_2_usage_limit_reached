package app

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	contentclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/content"
	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	"github.com/gorilla/mux"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/config"
	amqpdelivery "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/amqp"
	notificationhttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/http"
	httprouter "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/delivery/http/router"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/repository"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/stream"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/worker"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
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

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	g, ctx := errgroup.WithContext(ctx)

	db, err := postgres.NewClient(cfg.Postgres)
	if err != nil {
		return fmt.Errorf("database pool initialization error: %w", err)
	}
	defer db.Close()

	notificationRepo := repository.NewRepository(db, appLogger)
	collector := metrics.New()

	identityConn, err := grpc.NewClient(cfg.Identity.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(collector.UnaryClientInterceptor()),
	)
	if err != nil {
		return fmt.Errorf("identity client initialization error: %w", err)
	}
	defer func() {
		if err := identityConn.Close(); err != nil {
			appLogger.Warn("close identity connection", "error", err)
		}
	}()

	identityClient := identityclient.New(identityConn, cfg.Identity.Timeout, appLogger)

	contentConn, err := grpc.NewClient(cfg.Content.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(collector.UnaryClientInterceptor()),
	)
	if err != nil {
		return fmt.Errorf("content client initialization error: %w", err)
	}
	defer func() {
		if err := contentConn.Close(); err != nil {
			appLogger.Warn("close content connection", "error", err)
		}
	}()

	contentClient := contentclient.New(contentConn, cfg.Content.Timeout, appLogger)
	hub := stream.New(cfg.Notification.Stream)
	notificationUC := usecase.New(notificationRepo, notificationRepo, notificationRepo, identityClient, contentClient, notificationRepo, hub)
	publicationCleanup := worker.NewPublicationCleanup(notificationRepo, contentClient, appLogger)
	notificationConsumer := amqpdelivery.NewConsumer(cfg.RabbitMQ, cfg.Notification.Consumer, notificationUC, appLogger)
	csrfManager := csrf.NewManager(cfg.CSRF)

	router := mux.NewRouter()
	router.Use(middleware.RecoverMiddleware(appLogger), middleware.AccessLogMiddleware(appLogger))
	collector.UseHTTP(router)
	router.Use(middleware.CORSMiddleware(cfg.CORS))
	private := router.NewRoute().Subrouter()
	private.Use(middleware.AuthMiddleware(identityClient), middleware.CSRFMiddleware(csrfManager))
	private.HandleFunc("/notifications/stream", notificationhttp.NewStreamHandler(hub, ctx.Done()).Stream).Methods("GET", "OPTIONS")
	httprouter.RegisterRoutes(private,
		notificationhttp.NewSettingsHandler(notificationUC, appLogger),
		notificationhttp.NewFeedHandler(notificationUC, appLogger),
	)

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

	g.Go(func() error { return httpSrv.Run(ctx, middleware.PrivateNoStoreMiddleware(router)) })
	g.Go(func() error { return metricsSrv.Run(ctx, metricsRouter) })

	g.Go(func() error {
		notificationConsumer.Run(ctx)

		return nil
	})

	g.Go(func() error {
		publicationCleanup.Run(ctx)

		return nil
	})

	return g.Wait()
}
