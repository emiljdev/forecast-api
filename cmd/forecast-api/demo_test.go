package main

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestDemoCoversBothEndsOfTheEventWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(45 * time.Minute)
		now := time.Now().UTC()
		for _, start := range []time.Time{now, now.Add(7 * 24 * time.Hour)} {
			event := weather.Event{Start: start}
			got, err := event.ForecastAtStart(t.Context(), demoSource{})
			if err != nil {
				t.Fatalf("event at %v: %v", start, err)
			}

			want := start.Round(time.Hour)
			if !got.Time.Equal(want) || got.TemperatureC != 17 || got.WindSpeedMPS != 2 {
				t.Errorf("event at %v: got %+v, want 17 °C and 2 m/s at %v", start, got.Point, want)
			}
		}
	})
}
