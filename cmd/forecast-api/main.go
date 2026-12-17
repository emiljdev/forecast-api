package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/emiljdev/forecast-api/internal/api"
	"github.com/emiljdev/forecast-api/internal/metno"
)

const metAttribution = "Weather data from MET Norway, selected from Locationforecast (CC BY 4.0, https://creativecommons.org/licenses/by/4.0/)"

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	demo := flag.Bool("demo", false, "use synthetic weather without contacting MET")
	flag.Parse()

	if flag.NArg() != 0 {
		slog.Error("unexpected positional argument", "argument", flag.Arg(0))
		flag.Usage()
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *addr, *demo)
	stop()

	if err != nil {
		slog.Error("forecast-api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, addr string, demo bool) error {
	server := newServer(addr)
	if demo {
		server.Handler = api.New(demoSource{}, "Synthetic demo data")
	} else {
		client, err := metno.New(os.Getenv("MET_CONTACT"), http.DefaultTransport)
		if err != nil {
			return fmt.Errorf("configure MET_CONTACT: %w", err)
		}
		defer client.Close()

		server.Handler = api.New(client, metAttribution)
	}

	slog.Info("starting forecast-api", "addr", addr, "demo", demo)
	return serve(ctx, server)
}

func newServer(addr string) *http.Server {
	return &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
