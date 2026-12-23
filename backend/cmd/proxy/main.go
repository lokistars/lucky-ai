package main

import (
	"context"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/lokistars/lucky-ai/backend/internal/config"
	"github.com/lokistars/lucky-ai/backend/internal/server"
	"github.com/lokistars/lucky-ai/backend/internal/store"
)

func main() {
	var cfgPath string
	flag.StringVar(&cfgPath, "config", "config.toml", "path to the TOML config file")
	flag.Parse()

	if v := os.Getenv("CONFIG_PATH"); v != "" {
		cfgPath = v
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		slog.Error("load config", "path", cfgPath, "error", err)
		os.Exit(1)
	}

	dbPath := cfg.Storage.DBPath()
	if dir := filepath.Dir(dbPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			slog.Error("create data dir", "dir", dir, "error", err)
			os.Exit(1)
		}
	}
	st, err := store.Open(dbPath)
	if err != nil {
		slog.Error("open settings store", "path", dbPath, "error", err)
		os.Exit(1)
	}
	defer st.Close()

	srv, err := server.NewWithStore(cfg, st)
	if err != nil {
		slog.Error("init server", "error", err)
		os.Exit(1)
	}

	if srv.ProviderCount() == 0 {
		slog.Warn("no enabled providers: add one via the web UI (or /admin/providers) before the gateway can serve models", "db", dbPath)
	}

	logger := srv.Logger()
	slog.SetDefault(logger)

	ln, err := net.Listen("tcp", cfg.Server.Listen)
	if err != nil {
		logger.Error("listen", "addr", cfg.Server.Listen, "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("lucky-ai listening",
		"addr", cfg.Server.Listen,
		"providers", srv.ProviderCount(),
		"log_level", strings.ToLower(cfg.Log.SlogLevel().String()),
	)

	shutdownErr := serve(ctx, ln, srv.Handler(), cfg.Server.Drain(), logger, srv.BeginShutdown)

	if shutdownErr != nil {
		logger.Error("server stopped", "error", shutdownErr)
		os.Exit(1)
	}
	logger.Info("shutdown complete")
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler, drain time.Duration, logger *slog.Logger, onShutdown ...func()) error {
	httpSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- httpSrv.Serve(ln) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	logger.Info("shutting down", "drain", drain.String())

	for _, fn := range onShutdown {
		if fn != nil {
			fn()
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), drain)
	defer cancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("drain window expired, closing remaining connections", "error", err)
		_ = httpSrv.Close()
	}
	return nil
}
