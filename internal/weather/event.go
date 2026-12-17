package weather

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

const EventWindow = 7 * 24 * time.Hour

var (
	ErrInvalidLocation = errors.New("invalid latitude or longitude")
	ErrOutsideWindow   = errors.New("event must start within the next seven days")
)

type Location struct {
	Latitude  float64
	Longitude float64
}

type Event struct {
	Location Location
	Start    time.Time
}

type Source interface {
	Series(ctx context.Context, location Location) (Series, error)
}

type RetryError struct {
	Err error
	At  time.Time
}

// Error explains why the forecast is unavailable.
func (e *RetryError) Error() string {
	return e.Err.Error()
}

// Unwrap returns the cause of the failed lookup.
func (e *RetryError) Unwrap() error {
	return e.Err
}

// Valid reports whether both coordinates are finite and in range.
func (l Location) Valid() bool {
	return math.Abs(l.Latitude) <= 90 && math.Abs(l.Longitude) <= 180
}

// ForecastAtStart returns weather for an event in the next seven days.
func (e Event) ForecastAtStart(ctx context.Context, source Source) (Forecast, error) {
	if err := ctx.Err(); err != nil {
		return Forecast{}, err
	}

	if !e.Location.Valid() {
		return Forecast{}, ErrInvalidLocation
	}

	untilStart := time.Until(e.Start)
	if untilStart < 0 || untilStart > EventWindow {
		return Forecast{}, ErrOutsideWindow
	}

	series, err := source.Series(ctx, e.Location)
	if err != nil {
		return Forecast{}, fmt.Errorf("get weather series: %w", err)
	}

	return series.Nearest(e.Start)
}
