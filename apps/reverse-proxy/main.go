package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	rpcRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rpc_requests_total",
		Help: "Total JSON-RPC requests by method",
	}, []string{"method"})

	rpcLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "rpc_request_duration_seconds",
		Help:    "Upstream request latency by method and status.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2, 5},
	}, []string{"method", "status"})

	upstreamErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "rpc_upstream_errors_total",
		Help: "Errors from upstream, by reason",
	}, []string{"reason"})
)

func main() {
	upstreamRaw := getenv("UPSTREAM_URL", "http://localhost:18545")
	listenAddr := getenv("LISTEN_ADDR", ":8080")
	metricsAddr := getenv("METRICS_ADDR", ":9100")

	target, err := url.Parse(upstreamRaw)
	if err != nil {
		log.Fatalf("invalid UPSTREAM_URL=%q: %v", upstreamRaw, err)
	}

	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		upstreamErrors.WithLabelValues("transport").Inc()
		log.Printf("upstream error: %v", err)
		http.Error(w, "upstream error", http.StatusBadGateway)
	}

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	apiMux.Handle("/", instrumented(proxy))

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())

	go func() {
		log.Printf("metrics on %s", metricsAddr)
		log.Fatal(http.ListenAndServe(metricsAddr, metricsMux))
	}()

	log.Printf("rpc proxy on %s -> %s", listenAddr, target)
	log.Fatal(http.ListenAndServe(listenAddr, apiMux))
}

// instrumented wraps a handler: parse JSON-RPC method, record counters/latency.
func instrumented(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := "unknown"
		if r.Method == http.MethodPost && r.Body != nil {
			body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			_ = r.Body.Close()
			if err == nil {
				var parsed struct {
					Method string `json:"method"`
				}
				if json.Unmarshal(body, &parsed) == nil && parsed.Method != "" {
					method = parsed.Method
				}
				// 다 읽었으니 downstream 프록시를 위해 복원
				r.Body = io.NopCloser(bytes.NewBuffer(body))
				r.ContentLength = int64(len(body))
			}
		}
		rpcRequests.WithLabelValues(method).Inc()

		rec := &statusRecorder{ResponseWriter: w, status: 200}
		start := time.Now()
		next.ServeHTTP(rec, r)
		
		rpcLatency.WithLabelValues(method, strconv.Itoa(rec.status)).Observe(time.Since(start).Seconds())
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}