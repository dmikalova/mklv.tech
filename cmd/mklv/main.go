// Command mklv serves mklv.tech, and warms the other Cloud Run services.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dmikalova/mklv.tech/internal/server"
	"github.com/dmikalova/mklv.tech/internal/warm"
)

const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 60 * time.Second
	shutdownTimeout   = 8 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("mklv stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	port := cmp.Or(os.Getenv("PORT"), "8080")
	srv := &http.Server{
		Addr: ":" + port,
		Handler: server.New(server.Options{
			Warmer: warm.New(warm.Config{
				Project: os.Getenv("GCP_PROJECT_ID"),
				Region:  os.Getenv("GCP_REGION"),
				Logger:  log,
			}),
			Logger: log,
		}),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
	}

	errs := make(chan error, 1)

	go func() {
		log.Info("listening", "port", port)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()

	select {
	case err := <-errs:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}

	return nil
}
