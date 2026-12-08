// Command server is the composition root entrypoint for the AutoFlow Go HTTP/SSE server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/autoflow/autoflow-go/internal/server"
	"github.com/autoflow/autoflow-go/internal/storage"
)

const (
	defaultDatabasePath = "autoflow-go.db"
	defaultListenAddr   = "127.0.0.1:3000"
	shutdownTimeout     = 10 * time.Second
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: parseLogLevel(os.Getenv("LOG_LEVEL")),
	})))

	if err := run(context.Background()); err != nil {
		slog.Error("autoflow-server exited with error", "error", err)
		os.Exit(1)
	}
}

func run(parentCtx context.Context) error {
	dsn := normalizeDatabaseDSN(os.Getenv("DATABASE_URL"))
	addr := resolveListenAddr(os.Getenv("AUTOFLOW_ADDR"))

	store, err := storage.Open(parentCtx, dsn)
	if err != nil {
		return fmt.Errorf("open sqlite %q: %w", dsn, err)
	}
	defer func() {
		if closeErr := store.Close(); closeErr != nil {
			slog.Error("failed to close sqlite storage", "error", closeErr)
		}
	}()

	cleaned, err := store.Executions().CleanupStaleExecutions(parentCtx)
	if err != nil {
		return fmt.Errorf("cleanup stale executions: %w", err)
	}
	if cleaned > 0 {
		slog.Info("marked interrupted executions as failed on startup", "cleaned", cleaned)
	}

	state := server.NewAppState(store)
	router := server.NewRouter(state)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %q: %w", addr, err)
	}

	srv := &http.Server{
		Addr:              listener.Addr().String(),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	sigCtx, stop := signal.NotifyContext(parentCtx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	serveErrCh := make(chan error, 1)
	go func() {
		slog.Info("autoflow-server listening", "addr", srv.Addr, "database", dsn)
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrCh <- err
			return
		}
		serveErrCh <- nil
	}()

	select {
	case err := <-serveErrCh:
		state.Shutdown()
		return err
	case <-sigCtx.Done():
		slog.Info("shutdown signal received, stopping autoflow-server")
		// Cancel active runs first so live SSE connections emit terminal events and close promptly.
		state.CancelAll()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			state.Wait()
			return fmt.Errorf("graceful http shutdown: %w", err)
		}

		state.Wait()
		if err := <-serveErrCh; err != nil {
			return err
		}
		return nil
	}
}

func normalizeDatabaseDSN(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultDatabasePath
	}
	if trimmed == "sqlite::memory:" {
		return ":memory:"
	}

	trimmed = strings.TrimPrefix(trimmed, "sqlite://")
	if trimmed == "" {
		return defaultDatabasePath
	}

	base, query, hasQuery := strings.Cut(trimmed, "?")
	if !hasQuery {
		return base
	}

	values, err := url.ParseQuery(query)
	if err != nil {
		cleaned := strings.TrimSuffix(trimmed, "?mode=rwc")
		if cleaned == "" {
			return defaultDatabasePath
		}
		return cleaned
	}

	if strings.EqualFold(values.Get("mode"), "rwc") {
		values.Del("mode")
	}
	if len(values) == 0 {
		if base == "" {
			return defaultDatabasePath
		}
		return base
	}
	return base + "?" + values.Encode()
}

func resolveListenAddr(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return defaultListenAddr
	}
	return trimmed
}

func parseLogLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
