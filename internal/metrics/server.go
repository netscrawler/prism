package metrics

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Server обслуживает метрики Prometheus и проверку состояния приложения.
type Server struct {
	// srv — HTTP-сервер метрик и проверки состояния.
	srv *http.Server
	// log записывает ошибки сервера.
	log *slog.Logger
}

// NewServer создаёт сервер с маршрутами /metrics, /healthz и /readyz.
func NewServer(
	addr string,
	checkReady func(context.Context) error,
	log *slog.Logger,
) *Server {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())

	writeOK := func(w http.ResponseWriter, r *http.Request) {
		if _, err := w.Write([]byte("ok")); err != nil {
			log.ErrorContext(
				r.Context(),
				"write health response",
				slog.Any("error", err),
			)
		}
	}

	mux.HandleFunc("GET /healthz", writeOK)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := checkReady(ctx); err != nil || ctx.Err() != nil {
			http.Error(w, "not ready", http.StatusServiceUnavailable)

			return
		}

		writeOK(w, r)
	})

	return &Server{
		srv: &http.Server{
			Addr:              addr,
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
		},
		log: log,
	}
}

// Start запускает HTTP-сервер метрик в фоновой горутине.
func (s *Server) Start() {
	go func() {
		if err := s.srv.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			s.log.Error("metrics server stopped", slog.Any("error", err))
		}
	}()
}

// Shutdown останавливает сервер метрик с учётом контекста.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.Shutdown(ctx)
}
