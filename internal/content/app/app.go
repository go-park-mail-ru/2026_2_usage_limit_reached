package app

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	monetizationclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/monetization"
	contentconfig "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/config"
	contentgrpc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/grpc"
	contenthttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	httprouter "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http/router"
	contentrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/repository"
	contentuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	outboxworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/outbox_worker/postgres"
	postexpirationworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/post_expiration_worker"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/grpcserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/interceptors"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	contentpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/content/v1"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/s3"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/sanitizer"
	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func Run(configPath string) error {
	cfg, err := contentconfig.Load(configPath)
	if err != nil {
		return fmt.Errorf("config load error: %w", err)
	}

	appLogger := logger.New(cfg.Log)
	metricsCollector := metrics.New()

	valid, err := validator.NewValidator(cfg.Validation)
	if err != nil {
		return fmt.Errorf("validator initialization error: %w", err)
	}

	postgresClient, err := postgres.NewClient(cfg.Postgres)
	if err != nil {
		return fmt.Errorf("database pool initialization error: %w", err)
	}
	defer postgresClient.Close()

	postRepo := contentrepo.NewRepository(postgresClient, appLogger)
	postSanitizer, err := sanitizer.NewSanitizer(cfg.Sanitizer)
	if err != nil {
		return fmt.Errorf("sanitizer initialization error: %w", err)
	}

	s3Client, err := s3.NewClient(cfg.S3)
	if err != nil {
		return fmt.Errorf("s3 client initialization error: %w", err)
	}

	identityConn, err := grpc.NewClient(
		cfg.Identity.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(metricsCollector.UnaryClientInterceptor()),
	)
	if err != nil {
		return fmt.Errorf("identity client initialization error: %w", err)
	}
	defer func() { _ = identityConn.Close() }()

	identityClient := identityclient.New(identityConn, cfg.Identity.Timeout, appLogger)

	monetizationConn, err := grpc.NewClient(
		cfg.Monetization.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(metricsCollector.UnaryClientInterceptor()),
	)
	if err != nil {
		return fmt.Errorf("monetization client initialization error: %w", err)
	}
	defer func() { _ = monetizationConn.Close() }()

	invalidRecipientsMetric := prometheus.NewCounter(prometheus.CounterOpts{
		Name: "monetization_audience_invalid_recipients_total",
		Help: "Total invalid publication audience recipients skipped by the monetization client.",
	})
	if err := metricsCollector.RegisterCollector(invalidRecipientsMetric); err != nil {
		return fmt.Errorf("register invalid audience recipients metric: %w", err)
	}
	monetizationClient := monetizationclient.New(monetizationConn, cfg.Monetization.Timeout, appLogger, monetizationclient.WithInvalidRecipientsMetric(invalidRecipientsMetric))

	mediaLimits := valid.MediaLimits()
	contentUc := contentuc.New(postRepo, identityClient, monetizationClient, postSanitizer, valid, mediaLimits, s3Client, appLogger)
	grpcApp := grpc.NewServer(grpc.ChainUnaryInterceptor(
		interceptors.UnaryRecovery(appLogger),
		interceptors.UnaryLogging(appLogger),
		metricsCollector.UnaryServerInterceptor(),
	))
	contentpb.RegisterContentServiceServer(grpcApp, contentgrpc.NewHandler(contentUc, appLogger))
	grpcSrv, err := grpcserver.New(cfg.Content.GRPC, appLogger, grpcApp)
	if err != nil {
		return fmt.Errorf("grpc server initialization error: %w", err)
	}

	csrfManager := csrf.NewManager(cfg.CSRF)

	router := mux.NewRouter()
	router.Use(
		middleware.RecoverMiddleware(appLogger),
		middleware.AccessLogMiddleware(appLogger),
	)
	metricsCollector.UseHTTP(router)
	router.Use(middleware.CORSMiddleware(cfg.CORS))

	public := router.NewRoute().Subrouter()
	public.Use(middleware.OptionalAuthMiddleware(identityClient), middleware.CSRFMiddleware(csrfManager))

	private := router.NewRoute().Subrouter()
	private.Use(middleware.AuthMiddleware(identityClient), middleware.CSRFMiddleware(csrfManager))

	httprouter.RegisterRoutes(public, private, httprouter.Router{
		Post:        contenthttp.NewPostHandler(contentUc, valid, appLogger, cfg.S3.PublicPath),
		Attachments: contenthttp.NewAttachmentsHandler(contentUc, valid, appLogger, cfg.S3.PublicPath),
		Statistics:  contenthttp.NewStatisticsHandler(contentUc, valid, appLogger, cfg.S3.PublicPath),
	})

	httpSrv, err := httpserver.New(cfg.Content.HTTP, appLogger)
	if err != nil {
		return fmt.Errorf("http content server initialization error: %w", err)
	}

	metricsRouter := mux.NewRouter()
	metricsRouter.Handle(cfg.Metrics.Path, metricsCollector.Handler())
	metricsHTTPCfg := cfg.Content.HTTP
	metricsHTTPCfg.Port = cfg.Metrics.Port

	metricsSrv, err := httpserver.New(metricsHTTPCfg, appLogger)
	if err != nil {
		return fmt.Errorf("metrics server initialization error: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return grpcSrv.Run(gctx) })
	g.Go(func() error {
		return httpSrv.Run(gctx, router)
	})

	g.Go(func() error {
		return metricsSrv.Run(gctx, metricsRouter)
	})

	g.Go(func() error {
		postexpirationworker.RunExpirationWorker(gctx, postRepo, appLogger)
		return nil
	})

	g.Go(func() error {
		publisher := rabbitmq.NewPublisher(cfg.RabbitMQ, "domain.events")
		defer publisher.Close()

		repo := outboxworker.NewOutboxStore(postgresClient.Pool, "content_event_outbox")
		worker := outboxworker.NewPublishWorker(repo, "content", publisher, cfg.Content.OutboxWorker, appLogger)
		worker.Run(gctx)

		return nil
	})

	return g.Wait()
}
