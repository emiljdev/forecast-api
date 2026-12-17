package api

import (
	"context"
	"net/http"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

type forecastEndpoint struct {
	source      weather.Source
	attribution string
}

// New serves GET /v1/weather using the supplied source and attribution.
func New(source weather.Source, attribution string) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /v1/weather", forecastEndpoint{source: source, attribution: attribution})

	return mux
}

// ServeHTTP returns weather at the requested event start.
func (h forecastEndpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	event, err := parseEvent(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	forecast, err := event.ForecastAtStart(ctx, h.source)
	if r.Context().Err() != nil {
		return
	}

	if err != nil {
		writeForecastError(w, err, event.Start)
		return
	}

	h.writeForecast(w, forecast)
}
