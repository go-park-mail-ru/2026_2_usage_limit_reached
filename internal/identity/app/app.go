package app

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"

	monetizationclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/monetization"
	identityconfig "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/config"
	identitygrpc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/delivery/grpc"
	identityhttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/delivery/http"
	httprouter "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/delivery/http/router"
	identityrepo "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/repository"
	identityuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/identity/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/csrf"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/grpcserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/httpserver"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/interceptors"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/jwt"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/logger"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/metrics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	identitypb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/identity/v1"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/s3"
	"github.com/gorilla/mux"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func Run(configPath string) error {
	cfg, err := identityconfig.Load(configPath)
	if err != nil {
		return fmt.Errorf("config load error: %w", err)
	}

	appLogger := logger.New(cfg.Log)
	metricsCollector := metrics.New()

	tokens, err := jwt.NewJWTManager(cfg.JWT)
	if err != nil {
		return fmt.Errorf("token manager initialization error: %w", err)
	}

	postgresClient, err := postgres.NewClient(cfg.Postgres)
	if err != nil {
		return fmt.Errorf("database pool initialization error: %w", err)
	}
	defer postgresClient.Close()

	s3Client, err := s3.NewClient(cfg.S3)
	if err != nil {
		return fmt.Errorf("s3 client initialization error: %w", err)
	}

	repo := identityrepo.NewRepository(postgresClient, appLogger)

	valid, err := validator.NewValidator(cfg.Validation)
	if err != nil {
		return fmt.Errorf("validator initialization error: %w", err)
	}

	monetizationConn, err := grpc.NewClient(
		cfg.Monetization.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithChainUnaryInterceptor(metricsCollector.UnaryClientInterceptor()),
	)
	if err != nil {
		return fmt.Errorf("monetization client initialization error: %w", err)
	}
	defer func() { _ = monetizationConn.Close() }()

	monetizationClient := monetizationclient.New(monetizationConn, cfg.Monetization.Timeout, appLogger)
	identityUc := identityuc.New(repo, tokens, s3Client, cfg.S3.PublicPath, monetizationClient, appLogger)

	grpcApp := grpc.NewServer(
		grpc.ChainUnaryInterceptor(
			interceptors.UnaryRecovery(appLogger),
			interceptors.UnaryLogging(appLogger),
			metricsCollector.UnaryServerInterceptor(),
		),
	)
	identitypb.RegisterIdentityServiceServer(grpcApp, identitygrpc.NewHandler(identityUc, appLogger))

	grpcSrv, err := grpcserver.New(cfg.Identity.GRPC, appLogger, grpcApp)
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
	public.Use(middleware.OptionalAuthMiddleware(identityUc), middleware.CSRFMiddleware(csrfManager))

	private := router.NewRoute().Subrouter()
	private.Use(middleware.AuthMiddleware(identityUc), middleware.CSRFMiddleware(csrfManager))

	httprouter.RegisterRoutes(public, private, httprouter.Router{
		Auth:    identityhttp.NewAuthHandler(identityUc, valid, appLogger),
		Profile: identityhttp.NewProfileHandler(identityUc, valid, appLogger),
		CSRF:    identityhttp.NewCSRFHandler(csrfManager, appLogger),
		Author:  identityhttp.NewAuthorHandler(identityUc, valid, appLogger),
	})

	httpSrv, err := httpserver.New(cfg.Identity.HTTP, appLogger)
	if err != nil {
		return fmt.Errorf("http server initialization error: %w", err)
	}

	metricsRouter := mux.NewRouter()
	metricsRouter.Handle(cfg.Metrics.Path, metricsCollector.Handler())
	metricsHTTPCfg := cfg.Identity.HTTP
	metricsHTTPCfg.Port = cfg.Metrics.Port

	metricsSrv, err := httpserver.New(metricsHTTPCfg, appLogger)
	if err != nil {
		return fmt.Errorf("metrics server initialization error: %w", err)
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

	return g.Wait()
}
