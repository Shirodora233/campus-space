package obs

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	HTTPRequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests handled by microservice.",
		},
		[]string{"service", "method", "path", "status"},
	)

	HTTPRequestDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency histogram in seconds.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5},
		},
		[]string{"service", "method", "path"},
	)
)

func PodName() string {
	if host, err := os.Hostname(); err == nil && host != "" {
		return host
	}
	return "local-pod"
}

func LogJSON(service, level, msg string, fields map[string]any) {
	entry := map[string]any{
		"ts":      time.Now().UTC().Format(time.RFC3339Nano),
		"level":   level,
		"service": service,
		"pod":     PodName(),
		"msg":     msg,
	}
	for k, v := range fields {
		entry[k] = v
	}
	b, _ := json.Marshal(entry)
	os.Stdout.Write(append(b, '\n'))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func Instrument(service, routeLabel string, next http.HandlerFunc) http.HandlerFunc {
	pod := PodName()
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("X-Pod-Name", pod)
		w.Header().Set("X-Service-Name", service)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)

		dur := time.Since(start)
		HTTPRequestsTotal.WithLabelValues(service, r.Method, routeLabel, strconv.Itoa(rec.status)).Inc()
		HTTPRequestDuration.WithLabelValues(service, r.Method, routeLabel).Observe(dur.Seconds())

		if routeLabel != "/healthz" && routeLabel != "/metrics" {
			LogJSON(service, "INFO", "http_request", map[string]any{
				"method":     r.Method,
				"path":       r.URL.Path,
				"route":      routeLabel,
				"status":     rec.status,
				"latency_ms": float64(dur.Microseconds()) / 1000.0,
			})
		}
	}
}

func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func MetricsHandler() http.Handler {
	return promhttp.Handler()
}
