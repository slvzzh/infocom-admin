package main
import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

//go:embed static/*
var staticFS embed.FS

var (
	httpRequests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total number of HTTP requests.",
	}, []string{"method", "path", "status"})

	httpErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_errors_total",
		Help: "Total number of HTTP 5xx errors.",
	}, []string{"path"})

	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request duration in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "path"})
)

// ---------- Structured JSON logging ----------

type logEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
	TraceID string `json:"trace_id,omitempty"`
	SpanID  string `json:"span_id,omitempty"`
	Extra   any    `json:"extra,omitempty"`
}

func logJSON(ctx context.Context, level, msg string, extra any) {
	entry := logEntry{
		Time:    time.Now().UTC().Format(time.RFC3339Nano),
		Level:   level,
		Message: msg,
		Extra:   extra,
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		entry.TraceID = sc.TraceID().String()
		entry.SpanID = sc.SpanID().String()
	}
	b, _ := json.Marshal(entry)
	fmt.Fprintln(os.Stdout, string(b))
}

// ---------- OpenTelemetry tracing ----------

func initTracer(ctx context.Context) (*sdktrace.TracerProvider, error) {
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint == "" {
		endpoint = "jaeger:4317"
	}
	exp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, err
	}
	res, _ := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName("lab-service"),
			semconv.ServiceVersion("1.0.0"),
		),
	)
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	return tp, nil
}

// ---------- Handlers ----------

func htmlHandler(w http.ResponseWriter, r *http.Request) {
	data, err := staticFS.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func errorHandler(w http.ResponseWriter, r *http.Request) {
	span := trace.SpanFromContext(r.Context())

	span.SetStatus(codes.Error, "simulated internal error")

	span.RecordError(errors.New("simulated error"))
	logJSON(r.Context(), "error", "simulated error triggered", nil)
	http.Error(w, "internal server error (simulated)", http.StatusInternalServerError)
}

func delayHandler(w http.ResponseWriter, r *http.Request) {
	d := 1 + rand.Intn(3)
	ctx, span := otel.Tracer("lab-service").Start(r.Context(), "slow-dependency")
	defer span.End()
	span.SetAttributes(attribute.Int("delay.seconds", d))
	logJSON(ctx, "info", "simulating delay", map[string]int{"seconds": d})
	time.Sleep(time.Duration(d) * time.Second)
	_, _ = w.Write([]byte(fmt.Sprintf("delayed %d seconds\n", d)))
}

func loadHandler(w http.ResponseWriter, r *http.Request) {
	n := 50
	logJSON(r.Context(), "info", "starting load burst", map[string]int{"requests": n})
	client := &http.Client{Timeout: 5 * time.Second}
	for i := 0; i < n; i++ {
		go func() {
			req, _ := http.NewRequestWithContext(r.Context(), "GET", "http://localhost:8080/delay", nil)
			_, err := client.Do(req)
			if err != nil {
				logJSON(r.Context(), "warn", "load request failed", map[string]string{"err": err.Error()})
			}
		}()
	}
	_, _ = w.Write([]byte(fmt.Sprintf("fired %d requests\n", n)))
}

// ---------- Middleware ----------

func metricsMiddleware(next http.Handler, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rw, r)
		dur := time.Since(start).Seconds()
		status := fmt.Sprintf("%d", rw.status)
		httpRequests.WithLabelValues(r.Method, path, status).Inc()
		httpDuration.WithLabelValues(r.Method, path).Observe(dur)
		if rw.status >= 500 {
			httpErrors.WithLabelValues(path).Inc()
		}
		logJSON(r.Context(), "info", "request completed", map[string]any{
			"method": r.Method, "path": path, "status": rw.status,
			"duration_s": dur,
		})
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

// ---------- main ----------

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	tp, err := initTracer(ctx)
	if err != nil {
		log.Fatalf("tracer init: %v", err)
	}
	defer func() { _ = tp.Shutdown(context.Background()) }()

	mux := http.NewServeMux()
	mux.Handle("/", metricsMiddleware(http.HandlerFunc(htmlHandler), "/"))
	mux.Handle("/error", metricsMiddleware(http.HandlerFunc(errorHandler), "/error"))
	mux.Handle("/delay", metricsMiddleware(http.HandlerFunc(delayHandler), "/delay"))
	mux.Handle("/load", metricsMiddleware(http.HandlerFunc(loadHandler), "/load"))
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	// OTel HTTP instrumentation — оборачивает весь mux.
	handler := otelhttp.NewHandler(mux, "http.server")

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logJSON(ctx, "info", "server starting", map[string]string{"addr": srv.Addr})
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	_ = srv.Shutdown(shutdownCtx)
	logJSON(context.Background(), "info", "server stopped", nil)
}
