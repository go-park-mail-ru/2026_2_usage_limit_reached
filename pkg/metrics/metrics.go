package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	registry *prometheus.Registry

	httpRequestsTotal   *prometheus.CounterVec
	httpRequestDuration *prometheus.HistogramVec

	grpcServerRequestsTotal   *prometheus.CounterVec
	grpcServerRequestDuration *prometheus.HistogramVec

	grpcClientRequestsTotal   *prometheus.CounterVec
	grpcClientRequestDuration *prometheus.HistogramVec
}

func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),

		httpRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "http_requests_total",
				Help: "Total number of completed HTTP requests.",
			},
			[]string{"method", "path", "status"},
		),

		httpRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "http_request_duration_seconds",
				Help:    "HTTP request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "path"},
		),

		grpcServerRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "grpc_server_requests_total",
				Help: "Total number of completed incoming gRPC requests.",
			},
			[]string{"method", "type", "code"},
		),

		grpcServerRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "grpc_server_request_duration_seconds",
				Help:    "Incoming gRPC request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "type"},
		),

		grpcClientRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "grpc_client_requests_total",
				Help: "Total number of completed outgoing gRPC requests.",
			},
			[]string{"method", "type", "code"},
		),

		grpcClientRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "grpc_client_request_duration_seconds",
				Help:    "Outgoing gRPC request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "type"},
		),
	}

	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),

		m.httpRequestsTotal,
		m.httpRequestDuration,

		m.grpcServerRequestsTotal,
		m.grpcServerRequestDuration,

		m.grpcClientRequestsTotal,
		m.grpcClientRequestDuration,
	)

	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

func (m *Metrics) RegisterCollector(collector prometheus.Collector) error {
	return m.registry.Register(collector)
}
