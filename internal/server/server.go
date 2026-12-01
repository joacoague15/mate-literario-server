// Package server runs the HTTP API: routing, middleware, and graceful shutdown.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/api"
)

const (
	readyTimeout    = 2 * time.Second
	shutdownTimeout = 10 * time.Second
)

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Server is the HTTP API server.
type Server struct {
	logger     *slog.Logger
	db         Pinger
	httpServer *http.Server
}

// New builds a server that listens on the given port. allowedOrigins lists
// the origins whose browser pages may call the API. register, when not nil,
// adds the domain routes; the catch-all 404 is registered after it.
func New(port int, logger *slog.Logger, db Pinger, allowedOrigins []string, register func(*http.ServeMux)) *Server {
	s := &Server{logger: logger, db: db}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	if register != nil {
		register(mux)
	}
	mux.HandleFunc("/", handleNotFound)

	// Outermost first: recovery, request id, request logging, CORS, then
	// routes. CORS sits inside the others so a preflight gets a request id
	// and a log line, and an error response keeps its CORS headers.
	handler := recoverPanic(logger, requestID(logRequests(logger, cors(allowedOrigins, mux))))

	s.httpServer = &http.Server{
		Addr:              ":" + strconv.Itoa(port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	return s
}

// Run serves requests until ctx is cancelled, then shuts down gracefully.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.httpServer.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.httpServer.Addr, err)
	}
	s.logger.Info("listening", "addr", ln.Addr().String())

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- s.httpServer.Serve(ln)
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	s.logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	s.logger.Info("stopped")
	return nil
}

type statusBody struct {
	Status string `json:"status"`
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	api.WriteJSON(w, http.StatusOK, statusBody{Status: "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		s.logger.Warn("readiness check failed", "error", err.Error(), "request_id", w.Header().Get(api.RequestIDHeader))
		api.WriteError(w, http.StatusServiceUnavailable, "not_ready", "database unavailable")
		return
	}
	api.WriteJSON(w, http.StatusOK, statusBody{Status: "ok"})
}

func handleNotFound(w http.ResponseWriter, _ *http.Request) {
	api.WriteError(w, http.StatusNotFound, "not_found", "not found")
}
