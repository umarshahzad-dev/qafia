package platform

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds a dedicated Prometheus registry and HTTP instrumentation collectors.
type Metrics struct {
	Registry        *prometheus.Registry
	RequestsTotal   *prometheus.CounterVec
	RequestDuration *prometheus.HistogramVec
}

// NewMetrics constructs an isolated Prometheus registry with Qafia HTTP metrics.
func NewMetrics() *Metrics {
	reg := prometheus.NewRegistry()

	requestsTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "qafia_http_requests_total",
			Help: "Total number of HTTP requests handled by Qafia API.",
		},
		[]string{"method", "path", "status"},
	)

	requestDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "qafia_http_request_duration_seconds",
			Help:    "HTTP request latency distribution in seconds.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "path", "status"},
	)

	reg.MustRegister(requestsTotal, requestDuration)

	return &Metrics{
		Registry:        reg,
		RequestsTotal:   requestsTotal,
		RequestDuration: requestDuration,
	}
}

// Middleware records request count and duration using matched chi route patterns.
func (m *Metrics) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}

			routePath := "unmatched"
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				if pat := rctx.RoutePattern(); pat != "" {
					routePath = pat
				}
			}

			statusStr := strconv.Itoa(status)
			m.RequestsTotal.WithLabelValues(r.Method, routePath, statusStr).Inc()
			m.RequestDuration.WithLabelValues(r.Method, routePath, statusStr).Observe(time.Since(start).Seconds())
		})
	}
}

// Handler returns the Prometheus exposition HTTP handler for the dedicated registry.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}
