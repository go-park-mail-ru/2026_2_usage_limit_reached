package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		config  Config
		wantErr bool
	}{
		{name: "valid", config: DefaultConfig()},
		{name: "valid custom", config: Config{Port: "9101", Path: "/custom"}},
		{name: "empty port", config: Config{Port: "", Path: "/metrics"}, wantErr: true},
		{name: "invalid port", config: Config{Port: "70000", Path: "/metrics"}, wantErr: true},
		{name: "empty path", config: Config{Port: "9101", Path: ""}, wantErr: true},
		{name: "relative path", config: Config{Port: "9101", Path: "metrics"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.config.Validate()
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestHandlerExposesGoMetrics(t *testing.T) {
	t.Parallel()

	m := New()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()

	m.Handler().ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "go_goroutines")
}

func TestHTTPUseHTTPRouteTemplate(t *testing.T) {
	t.Parallel()

	m := New()
	router := mux.NewRouter()
	m.UseHTTP(router)

	api := router.NewRoute().Subrouter()
	api.HandleFunc("/posts/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}).Methods(http.MethodGet)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/posts/123", nil))

	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, float64(1), testutil.ToFloat64(
		m.httpRequestsTotal.WithLabelValues(http.MethodGet, "/posts/{id}", "201"),
	))
	require.Positive(t, testutil.CollectAndCount(m.httpRequestDuration, "http_request_duration_seconds"))
}

func TestHTTPUseHTTPNotFound(t *testing.T) {
	t.Parallel()

	m := New()
	router := mux.NewRouter()
	m.UseHTTP(router)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/unknown", nil))

	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, float64(1), testutil.ToFloat64(
		m.httpRequestsTotal.WithLabelValues(http.MethodGet, "unmatched", "404"),
	))
}

func TestHTTPUseHTTPMethodNotAllowed(t *testing.T) {
	t.Parallel()

	m := New()
	router := mux.NewRouter()
	m.UseHTTP(router)
	router.HandleFunc("/posts", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}).Methods(http.MethodGet)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/posts", nil))

	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	require.Equal(t, float64(1), testutil.ToFloat64(
		m.httpRequestsTotal.WithLabelValues(http.MethodPost, "method_not_allowed", "405"),
	))
}

func TestHTTPUseHTTPPanicIsRecorded(t *testing.T) {
	t.Parallel()

	m := New()
	router := mux.NewRouter()
	m.UseHTTP(router)
	router.HandleFunc("/panic", func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}).Methods(http.MethodGet)

	require.Panics(t, func() {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/panic", nil))
	})

	require.Equal(t, float64(1), testutil.ToFloat64(
		m.httpRequestsTotal.WithLabelValues(http.MethodGet, "/panic", "500"),
	))
}

func TestUnaryServerInterceptorRecordsCode(t *testing.T) {
	t.Parallel()

	m := New()
	interceptor := m.UnaryServerInterceptor()

	_, err := interceptor(
		context.Background(),
		nil,
		&grpc.UnaryServerInfo{FullMethod: "/test.Service/Method"},
		func(context.Context, any) (any, error) {
			return nil, status.Error(codes.NotFound, "missing")
		},
	)
	require.Error(t, err)

	require.Equal(t, float64(1), testutil.ToFloat64(
		m.grpcServerRequestsTotal.WithLabelValues("/test.Service/Method", "unary", "NotFound"),
	))
}

func TestUnaryClientInterceptorRecordsCode(t *testing.T) {
	t.Parallel()

	m := New()
	interceptor := m.UnaryClientInterceptor()

	err := interceptor(
		context.Background(),
		"/test.Service/Method",
		nil,
		nil,
		nil,
		func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
			return status.Error(codes.Unavailable, "down")
		},
	)
	require.Error(t, err)

	require.Equal(t, float64(1), testutil.ToFloat64(
		m.grpcClientRequestsTotal.WithLabelValues("/test.Service/Method", "unary", "Unavailable"),
	))
}

func TestUnaryServerInterceptorRecordsPanic(t *testing.T) {
	t.Parallel()

	m := New()
	interceptor := m.UnaryServerInterceptor()

	require.Panics(t, func() {
		_, _ = interceptor(
			context.Background(),
			nil,
			&grpc.UnaryServerInfo{FullMethod: "/test.Service/Panic"},
			func(context.Context, any) (any, error) {
				panic("boom")
			},
		)
	})

	require.Equal(t, float64(1), testutil.ToFloat64(
		m.grpcServerRequestsTotal.WithLabelValues("/test.Service/Panic", "unary", "Internal"),
	))
}
