package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/gorilla/mux"
)

func (m *Metrics) HTTP() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m.observeHTTP(routePath(r), next, w, r)
		})
	}
}

func (m *Metrics) UseHTTP(router *mux.Router) {
	notFoundHandler := router.NotFoundHandler
	if notFoundHandler == nil {
		notFoundHandler = http.NotFoundHandler()
	}
	router.NotFoundHandler = m.wrapHTTPHandler("unmatched", notFoundHandler)

	methodNotAllowedHandler := router.MethodNotAllowedHandler
	if methodNotAllowedHandler == nil {
		methodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusMethodNotAllowed)
		})
	}
	router.MethodNotAllowedHandler = m.wrapHTTPHandler("method_not_allowed", methodNotAllowedHandler)

	router.Use(m.HTTP())
}

func (m *Metrics) wrapHTTPHandler(path string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.observeHTTP(path, next, w, r)
	})
}

func routePath(r *http.Request) string {
	route := mux.CurrentRoute(r)
	if route == nil {
		return "unmatched"
	}

	path, err := route.GetPathTemplate()
	if err != nil || path == "" {
		return "unmatched"
	}

	return path
}

func (m *Metrics) observeHTTP(path string, next http.Handler, w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	var response httpsnoop.Metrics

	defer func() {
		recovered := recover()

		status := response.Code
		duration := response.Duration

		if recovered != nil {
			status = http.StatusInternalServerError
			duration = time.Since(start)
		}

		if status == 0 {
			status = http.StatusOK
		}

		m.httpRequestsTotal.WithLabelValues(
			r.Method,
			path,
			strconv.Itoa(status),
		).Inc()

		m.httpRequestDuration.WithLabelValues(
			r.Method,
			path,
		).Observe(duration.Seconds())

		if recovered != nil {
			panic(recovered)
		}
	}()

	response = httpsnoop.CaptureMetrics(next, w, r)
}
