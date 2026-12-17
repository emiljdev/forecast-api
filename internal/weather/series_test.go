package weather_test

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestSeriesSelectsNearestPointAndPrefersEarlierOnTies(t *testing.T) {
	now := time.Now().UTC()
	earlier := weather.Point{Time: now, TemperatureC: 2}
	later := weather.Point{Time: now.Add(6 * time.Hour), TemperatureC: 8}
	series := weather.NewSeries(now, now, []weather.Point{later, earlier})

	for _, tc := range []struct {
		offset time.Duration
		want   weather.Point
	}{
		{time.Hour, earlier},
		{3 * time.Hour, earlier},
		{3*time.Hour + time.Second, later},
		{9 * time.Hour, later},
	} {
		got, err := series.Nearest(now.Add(tc.offset))
		if err != nil {
			t.Fatalf("selection at +%v: %v", tc.offset, err)
		}

		if got.Point != tc.want {
			t.Errorf("at +%v got %+v, want %+v", tc.offset, got.Point, tc.want)
		}
	}
}

func TestSeriesRequiresAPointWithinThreeHours(t *testing.T) {
	now := time.Now()
	start := now.Add(3*time.Hour + time.Nanosecond)

	for _, points := range [][]weather.Point{
		nil,
		{{Time: now}},
	} {
		series := weather.NewSeries(now, now, points)
		if _, err := series.Nearest(start); !errors.Is(err, weather.ErrNoForecast) {
			t.Errorf("points %v: got %v, want no forecast", points, err)
		}
	}
}

func TestSeriesIsFreshThroughTwoHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		checked := time.Now().UTC()
		published := checked.Add(-4 * time.Hour)
		start := checked.Add(6 * time.Hour)
		series := weather.NewSeries(published, checked, []weather.Point{{Time: start}})

		time.Sleep(2 * time.Hour)
		got, err := series.Nearest(start)
		if err != nil {
			t.Fatalf("forecast should still be available at two hours: %v", err)
		}

		if !got.UpdatedAt.Equal(published) || !got.CheckedAt.Equal(checked) {
			t.Errorf("want publication at %v and check at %v, got %+v", published, checked, got)
		}

		time.Sleep(time.Nanosecond)
		if _, err := series.Nearest(start); !errors.Is(err, weather.ErrStale) {
			t.Errorf("after two hours got %v, want stale forecast", err)
		}
	})
}
