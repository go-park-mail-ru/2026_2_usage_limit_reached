package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	identityclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/identity"
	monetizationclient "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/clients/monetization"
	contenthttp "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/delivery/http"
	contentuc "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/middleware"
	identitypb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/identity/v1"
	monetizationpb "github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/proto/monetization/v1"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type readinessIdentity struct {
	identitypb.UnimplementedIdentityServiceServer
	id string
}

func (s *readinessIdentity) VerifyToken(_ context.Context, req *identitypb.VerifyTokenRequest) (*identitypb.VerifyTokenResponse, error) {
	if req.GetToken() != "test" {
		return nil, status.Error(codes.Unauthenticated, "invalid token")
	}

	return &identitypb.VerifyTokenResponse{UserId: s.id}, nil
}

func (s *readinessIdentity) GetUsers(_ context.Context, req *identitypb.GetUsersRequest) (*identitypb.GetUsersResponse, error) {
	ids := req.GetIds()
	if len(ids) != 1 || ids[0] != s.id {
		return nil, status.Error(codes.InvalidArgument, "invalid author")
	}

	return &identitypb.GetUsersResponse{Users: []*identitypb.UserInfo{
		{Id: s.id, AuthorCreatedAt: timestamppb.New(time.Now().Add(-time.Hour))},
	}}, nil
}

type readinessMonetization struct {
	monetizationpb.UnimplementedMonetizationServiceServer
	id    string
	calls atomic.Int32
}

func (s *readinessMonetization) GetPostStatistics(_ context.Context, req *monetizationpb.GetPostStatisticsRequest) (*monetizationpb.GetPostStatisticsResponse, error) {
	if req.GetAuthorId() != s.id || req.GetSortBy() != "donations_desc" || len(req.GetPostIds()) != 0 {
		return nil, status.Error(codes.InvalidArgument, "invalid statistics request")
	}

	if s.calls.Add(1) == 1 {
		return nil, status.Error(codes.Unavailable, "not ready")
	}

	return &monetizationpb.GetPostStatisticsResponse{}, nil
}

func readinessGRPC(t *testing.T, register func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	register(server)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	t.Cleanup(func() { _ = listener.Close() })

	conn, err := grpc.NewClient("passthrough:///readiness", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestWarmContentDependenciesGRPC(t *testing.T) {
	t.Parallel()
	id := uuid.NewString()
	money := &readinessMonetization{id: id}
	identityConn := readinessGRPC(t, func(s *grpc.Server) {
		identitypb.RegisterIdentityServiceServer(s, &readinessIdentity{id: id})
	})
	moneyConn := readinessGRPC(t, func(s *grpc.Server) {
		monetizationpb.RegisterMonetizationServiceServer(s, money)
	})
	require.Equal(t, connectivity.Idle, identityConn.GetState())
	require.Equal(t, connectivity.Idle, moneyConn.GetState())

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	identity := identityclient.New(identityConn, time.Second, logger)
	monetization := monetizationclient.New(moneyConn, time.Second, logger)
	v, err := validator.NewValidator(validator.DefaultConfig())
	require.NoError(t, err)
	uc := contentuc.New(nil, identity, monetization, nil, v, v.MediaLimits(), nil, logger)
	stats := contenthttp.NewStatisticsHandler(uc, v, logger, "")
	mux := http.NewServeMux()
	mux.Handle("GET /profile/me/statistics/posts", middleware.AuthMiddleware(identity)(http.HandlerFunc(stats.GetPostStatistics)))

	r := newRunner(t.TempDir())
	r.client.Transport = httpStub(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Result(), nil
	})
	require.NoError(t, r.warmContentDependencies(t.Context(), fakeTargets(t)))
	require.Equal(t, int32(2), money.calls.Load())
	require.Equal(t, connectivity.Ready, identityConn.GetState())
	require.Equal(t, connectivity.Ready, moneyConn.GetState())
}
