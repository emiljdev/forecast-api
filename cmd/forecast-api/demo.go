package main

import (
	"context"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

type demoSource struct{}

// Series returns synthetic hourly predictions for the next seven days.
func (demoSource) Series(context.Context, weather.Location) (weather.Series, error) {
	checkedAt := time.Now().UTC()
	publishedAt := checkedAt.Truncate(time.Hour)

	// Include the hours on both sides of the seven-day window.
	points := make([]weather.Point, weather.EventWindow/time.Hour+2)
	for i := range points {
		points[i] = weather.Point{
			Time:         publishedAt.Add(time.Duration(i) * time.Hour),
			TemperatureC: 17,
			WindSpeedMPS: 2,
		}
	}

	return weather.NewSeries(publishedAt, checkedAt, points), nil
}
