package metrics

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (m *Metrics) UnaryServerInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()

		defer func() {
			recovered := recover()
			code := status.Code(err)

			if recovered != nil {
				code = codes.Internal
			}

			m.observeGRPCServer(info.FullMethod, "unary", code, time.Since(start))

			if recovered != nil {
				panic(recovered)
			}
		}()

		return handler(ctx, req)
	}
}

func (m *Metrics) UnaryClientInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) (err error) {
		start := time.Now()

		defer func() {
			recovered := recover()
			code := status.Code(err)

			if recovered != nil {
				code = codes.Internal
			}

			m.observeGRPCClient(method, "unary", code, time.Since(start))

			if recovered != nil {
				panic(recovered)
			}
		}()

		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

func (m *Metrics) observeGRPCServer(method, rpcType string, code codes.Code, duration time.Duration) {
	m.grpcServerRequestsTotal.WithLabelValues(
		method,
		rpcType,
		code.String(),
	).Inc()

	m.grpcServerRequestDuration.WithLabelValues(
		method,
		rpcType,
	).Observe(duration.Seconds())
}

func (m *Metrics) observeGRPCClient(method, rpcType string, code codes.Code, duration time.Duration) {
	m.grpcClientRequestsTotal.WithLabelValues(
		method,
		rpcType,
		code.String(),
	).Inc()

	m.grpcClientRequestDuration.WithLabelValues(
		method,
		rpcType,
	).Observe(duration.Seconds())
}
