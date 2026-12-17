package weather_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestInvalidLocationsSkipForecastLookup(t *testing.T) {
	for _, location := range []weather.Location{
		{Latitude: math.NaN()},
		{Longitude: math.Inf(-1)},
		{Latitude: 91},
		{Longitude: 181},
	} {
		event := weather.Event{Location: location, Start: time.Now().Add(time.Hour)}
		_, err := event.ForecastAtStart(t.Context(), unexpectedSource{t})
		if !errors.Is(err, weather.ErrInvalidLocation) {
			t.Errorf("location %v: got %v, want invalid location", location, err)
		}
	}
}

func TestCanceledContextSkipsForecastLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	event := weather.Event{Start: time.Now().Add(time.Hour)}
	_, err := event.ForecastAtStart(ctx, unexpectedSource{t})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want cancellation", err)
	}
}

type unexpectedSource struct {
	t *testing.T
}

func (s unexpectedSource) Series(_ context.Context, location weather.Location) (weather.Series, error) {
	s.t.Errorf("unexpected forecast lookup for %v", location)
	return weather.Series{}, nil
}
