package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

const shutdownTimeout = 10 * time.Second

type serverSpec struct {
	name   string
	server *http.Server
}

// serveServers starts every configured HTTP server and waits for either
// cancellation or a server failure. All servers are then shut down gracefully
// within shutdownTimeout.
func serveServers(ctx context.Context, logger *slog.Logger, servers ...serverSpec) error {
	if logger == nil {
		logger = slog.Default()
	}

	errCh := make(chan error, len(servers))
	for _, spec := range servers {
		logger.Info("starting HTTP server", "server", spec.name, "addr", spec.server.Addr)
		go func(spec serverSpec) {
			err := spec.server.ListenAndServe()
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			}
			errCh <- err
		}(spec)
	}

	var serveErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-errCh:
		if err != nil {
			serveErr = fmt.Errorf("HTTP server failed: %w", err)
			logger.Error("HTTP server failed", "error", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	var wg sync.WaitGroup
	shutdownErrs := make(chan error, len(servers))
	for _, spec := range servers {
		wg.Add(1)
		go func(spec serverSpec) {
			defer wg.Done()
			if err := spec.server.Shutdown(shutdownCtx); err != nil {
				shutdownErrs <- fmt.Errorf("%s server shutdown: %w", spec.name, err)
				return
			}
			logger.Info("HTTP server stopped", "server", spec.name)
		}(spec)
	}
	wg.Wait()
	close(shutdownErrs)

	var shutdownErrList []error
	for err := range shutdownErrs {
		shutdownErrList = append(shutdownErrList, err)
		logger.Error("HTTP server shutdown failed", "error", err)
	}

	return errors.Join(serveErr, errors.Join(shutdownErrList...))
}
