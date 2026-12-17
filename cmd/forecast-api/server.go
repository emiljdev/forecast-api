package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

func serve(ctx context.Context, server *http.Server) error {
	stopped := make(chan error, 1)
	go func() {
		stopped <- server.ListenAndServe()
	}()

	select {
	case err := <-stopped:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdown); err != nil {
		return fmt.Errorf("drain requests: %w", err)
	}

	if err := <-stopped; !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}
