package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

type forecastResponse struct {
	TemperatureC float64   `json:"air_temperature_c"`
	WindSpeedMPS float64   `json:"wind_speed_m_s"`
	ForecastAt   time.Time `json:"forecast_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	CheckedAt    time.Time `json:"checked_at"`
	Attribution  string    `json:"attribution"`
}

type errorResponse struct {
	Message string `json:"error"`
	Code    string `json:"code"`
}

func (h forecastEndpoint) writeForecast(w http.ResponseWriter, forecast weather.Forecast) {
	writeJSON(w, http.StatusOK, forecastResponse{
		TemperatureC: forecast.TemperatureC,
		WindSpeedMPS: forecast.WindSpeedMPS,
		ForecastAt:   forecast.Time,
		UpdatedAt:    forecast.UpdatedAt,
		CheckedAt:    forecast.CheckedAt,
		Attribution:  h.attribution,
	})
}

func writeForecastError(w http.ResponseWriter, err error, start time.Time) {
	switch {
	case errors.Is(err, weather.ErrInvalidLocation):
		writeError(w, http.StatusBadRequest, "invalid_request", weather.ErrInvalidLocation.Error())
	case errors.Is(err, weather.ErrOutsideWindow):
		writeError(w, http.StatusBadRequest, "invalid_request", weather.ErrOutsideWindow.Error())
	case errors.Is(err, weather.ErrNoForecast):
		writeError(w, http.StatusNotFound, "no_forecast", weather.ErrNoForecast.Error())
	case errors.Is(err, weather.ErrStale):
		writeError(w, http.StatusNotFound, "recheck_pending", weather.ErrStale.Error())
	default:
		setRetryAfter(w, err, start)
		writeError(w, http.StatusServiceUnavailable, "forecast_unavailable", "forecast temporarily unavailable")
	}
}

func setRetryAfter(w http.ResponseWriter, err error, start time.Time) {
	retry, ok := errors.AsType[*weather.RetryError](err)
	if !ok {
		return
	}

	now := time.Now()
	seconds := math.Ceil(retry.At.Sub(now).Seconds())
	if seconds > 0 && seconds <= start.Sub(now).Seconds() {
		w.Header().Set("Retry-After", strconv.Itoa(int(seconds)))
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("write weather response", "error", err)
	}
}
