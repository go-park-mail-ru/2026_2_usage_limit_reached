package app

import (
	"context"
	"fmt"
	outboxworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/outbox_worker/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/rabbitmq"
	"log/slog"
	"os/signal"
	"syscall"

	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	monetizationconfig "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/config"
	monetizationgrpc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/grpc"
	monetizationhttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http"
	httprouter "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http/router"
	monetizationrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/repository"
	monetizationuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	providermock "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider/mock"
	yookassaprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider/yookassa"
	paymentworker "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_worker"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/grpcserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/interceptors"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/gorilla/mux"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func Run(configPath string) error {
	cfg, err := monetizationconfig.Load(configPath)
	if err != nil {
		return fmt.Errorf("config load error: %w", err)
	}

	appLogger := logger.New(cfg.Log)
	metricsCollector := metrics.New()

	postgresClient, err := postgres.NewClient(cfg.Postgres)
	if err != nil {
		return fmt.Errorf("database pool initialization error: %w", err)
	}
	defer postgresClient.Close()

	valid, err := validator.NewValidator(cfg.Validation)
	if err != nil {
		return fmt.Errorf("validator initialization error: %w", err)
	}

	monetizationRepo := monetizationrepo.NewMonetizationRepository(postgresClient, appLogger, cfg.Monetization.Payouts.CommissionBPS)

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

	paymentProvider, err := newPaymentProvider(cfg.Monetization.Providers, appLogger, monetizationRepo)
	if err != nil {
		return fmt.Errorf("payment provider initialization error: %w", err)
	}

	monetizationUc := monetizationuc.New(
		monetizationRepo,
		monetizationRepo,
		paymentProvider,
		identityClient,
		valid,
	)

	client, err := yookassaprovider.NewClient(paymentprovider.YooKassaConfig{
		APIURL:    cfg.Monetization.Payouts.APIURL,
		ShopID:    cfg.Monetization.Payouts.GatewayID,
		SecretKey: cfg.Monetization.Payouts.SecretKey,
		Timeout:   cfg.Monetization.Payouts.Timeout,
	}, appLogger, monetizationRepo)
	if err != nil {
		return fmt.Errorf("payout gateway initialization: %w", err)
	}
	payoutGateway := yookassaprovider.NewPayoutProvider(client)
	monetizationUc.ConfigurePayouts(monetizationRepo, payoutGateway, cfg.Monetization.Payouts)

	csrfManager := csrf.NewManager(cfg.CSRF)

	router := mux.NewRouter()
	router.Use(
		middleware.RecoverMiddleware(appLogger),
		middleware.AccessLogMiddleware(appLogger),
	)
	metricsCollector.UseHTTP(router)
	router.Use(middleware.CORSMiddleware(cfg.CORS))

	httprouter.RegisterWebhookRoutes(router, monetizationhttp.NewYooKassaWebhookHandler(monetizationUc, valid, appLogger))

	public := router.NewRoute().Subrouter()
	public.Use(middleware.OptionalAuthMiddleware(identityClient), middleware.CSRFMiddleware(csrfManager))

	private := router.NewRoute().Subrouter()
	private.Use(middleware.AuthMiddleware(identityClient), middleware.CSRFMiddleware(csrfManager))

	httprouter.RegisterRoutes(
		public,
		private,
		httprouter.Router{
			Statistics:   monetizationhttp.NewStatisticsHandler(monetizationUc, valid, appLogger),
			Payout:       monetizationhttp.NewPayoutHandler(monetizationUc, valid, appLogger),
			Payment:      monetizationhttp.NewPaymentHandler(monetizationUc, appLogger),
			Donation:     monetizationhttp.NewDonationHandler(monetizationUc, valid, appLogger),
			Subscription: monetizationhttp.NewSubscriptionHandler(monetizationUc, valid, appLogger),
		},
	)

	httpSrv, err := httpserver.New(cfg.Monetization.HTTP, appLogger)
	if err != nil {
		return fmt.Errorf("http server initialization error: %w", err)
	}

	metricsRouter := mux.NewRouter()
	metricsRouter.Handle(cfg.Metrics.Path, metricsCollector.Handler())
	metricsHTTPCfg := cfg.Monetization.HTTP
	metricsHTTPCfg.Port = cfg.Metrics.Port

	metricsSrv, err := httpserver.New(metricsHTTPCfg, appLogger)
	if err != nil {
		return fmt.Errorf("metrics server initialization error: %w", err)
	}

	monetizationHandler := monetizationgrpc.NewHandler(monetizationUc, appLogger)
	grpcApp := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			interceptors.UnaryRecovery(appLogger),
			interceptors.UnaryLogging(appLogger),
			metricsCollector.UnaryServerInterceptor(),
		),
	)
	monetizationpb.RegisterMonetizationServiceServer(grpcApp, monetizationHandler)

	grpcSrv, err := grpcserver.New(cfg.Monetization.GRPC, appLogger, grpcApp)
	if err != nil {
		return fmt.Errorf("grpc server initialization error: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return httpSrv.Run(gctx, router)
	})

	g.Go(func() error {
		return grpcSrv.Run(gctx)
	})

	g.Go(func() error {
		return metricsSrv.Run(gctx, metricsRouter)
	})

	g.Go(func() error {
		paymentworker.RunPaymentWorker(gctx, monetizationUc, cfg.Monetization.PaymentWorker, appLogger)
		return nil
	})

	g.Go(func() error {
		publisher := rabbitmq.NewPublisher(cfg.RabbitMQ, "domain.events")
		defer publisher.Close()

		repo := outboxworker.NewOutboxStore(postgresClient.Pool, monetizationrepo.OutboxTable)
		worker := outboxworker.NewPublishWorker(repo, "monetization", publisher, cfg.Monetization.OutboxWorker, appLogger)
		worker.Run(gctx)

		return nil
	})

	return g.Wait()
}

func newPaymentProvider(cfg paymentprovider.ProvidersConfig, logger *slog.Logger, search yookassaprovider.SearchStore) (paymentprovider.Provider, error) {
	switch cfg.Active {
	case "", "mock":
		return providermock.NewMockProvider(), nil
	case "yookassa":
		client, err := yookassaprovider.NewClient(cfg.YooKassa, logger, search)
		if err != nil {
			return nil, fmt.Errorf("initialize YooKassa client: %w", err)
		}
		return yookassaprovider.NewProvider(client, cfg.YooKassa.ReturnURL), nil
	default:
		return nil, fmt.Errorf("unsupported active payment provider %q", cfg.Active)
	}
}
