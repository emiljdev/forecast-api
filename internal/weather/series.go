package weather

import (
	"errors"
	"slices"
	"time"
)

const MaxCheckAge = 2 * time.Hour

var (
	ErrStale      = errors.New("forecast has not been checked in the last two hours")
	ErrNoForecast = errors.New("no forecast near the event start")
)

type Point struct {
	Time         time.Time
	TemperatureC float64
	WindSpeedMPS float64
}

type Forecast struct {
	Point
	UpdatedAt time.Time
	CheckedAt time.Time
}

type Series struct {
	UpdatedAt time.Time
	CheckedAt time.Time
	points    []Point
}

// NewSeries copies the predictions and records publication and check times.
func NewSeries(updatedAt, checkedAt time.Time, points []Point) Series {
	return Series{
		UpdatedAt: updatedAt.UTC(),
		CheckedAt: checkedAt.UTC(),
		points:    slices.Clone(points),
	}
}

// Nearest picks the closest forecast within three hours. Earlier wins ties.
func (s Series) Nearest(at time.Time) (Forecast, error) {
	if !s.Fresh() {
		return Forecast{}, ErrStale
	}

	point, ok := s.nearestPoint(at)
	if !ok {
		return Forecast{}, ErrNoForecast
	}

	return Forecast{
		Point:     point,
		UpdatedAt: s.UpdatedAt,
		CheckedAt: s.CheckedAt,
	}, nil
}

// Fresh reports whether the source confirmed the data in the last two hours.
func (s Series) Fresh() bool {
	age := time.Since(s.CheckedAt)
	return age >= 0 && age <= MaxCheckAge
}

func (s Series) nearestPoint(at time.Time) (Point, bool) {
	if len(s.points) == 0 {
		return Point{}, false
	}

	closest := s.points[0]
	bestDistance := closest.Time.Sub(at).Abs()
	for _, point := range s.points[1:] {
		distance := point.Time.Sub(at).Abs()
		if distance < bestDistance || (distance == bestDistance && point.Time.Before(closest.Time)) {
			closest, bestDistance = point, distance
		}
	}

	return closest, bestDistance <= 3*time.Hour
}
