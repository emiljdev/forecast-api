package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/emiljdev/forecast-api/internal/api"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	flag.Parse()

	if flag.NArg() != 0 {
		slog.Error("unexpected positional argument", "argument", flag.Arg(0))
		flag.Usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *addr)
	stop()

	if err != nil {
		slog.Error("forecast-api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, addr string) error {
	server := &http.Server{
		Addr:              addr,
		Handler:           api.New(demoSource{}, "Synthetic demo data"),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	slog.Info("starting forecast-api with synthetic weather", "addr", addr)

	return serve(ctx, server)
}
