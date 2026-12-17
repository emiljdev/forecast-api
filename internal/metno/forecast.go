package metno

import (
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

type forecastDocument struct {
	Properties struct {
		Meta struct {
			UpdatedAt time.Time `json:"updated_at"`
			Units     struct {
				Temperature string `json:"air_temperature"`
				WindSpeed   string `json:"wind_speed"`
			} `json:"units"`
		} `json:"meta"`
		TimeSeries []forecastStep `json:"timeseries"`
	} `json:"properties"`
}

type forecastStep struct {
	Time time.Time `json:"time"`
	Data struct {
		Instant struct {
			Details struct {
				Temperature *float64 `json:"air_temperature"`
				WindSpeed   *float64 `json:"wind_speed"`
			} `json:"details"`
		} `json:"instant"`
	} `json:"data"`
}

func decodeSeries(body io.Reader, checkedAt time.Time) (weather.Series, error) {
	document, err := readForecast(body)
	if err != nil {
		return weather.Series{}, err
	}

	if err := document.validateMetadata(checkedAt); err != nil {
		return weather.Series{}, err
	}

	points := document.measurements()
	if len(points) == 0 {
		return weather.Series{}, errors.New("missing forecast measurements")
	}

	return weather.NewSeries(document.Properties.Meta.UpdatedAt, checkedAt, points), nil
}

func readForecast(body io.Reader) (forecastDocument, error) {
	const maxBytes = 2 << 20

	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return forecastDocument{}, err
	}

	if len(data) > maxBytes {
		return forecastDocument{}, errors.New("forecast exceeds 2 MiB")
	}

	document := forecastDocument{}
	err = json.Unmarshal(data, &document)

	return document, err
}

func (d forecastDocument) validateMetadata(checkedAt time.Time) error {
	meta := d.Properties.Meta
	units := meta.Units
	switch {
	case meta.UpdatedAt.IsZero() || meta.UpdatedAt.After(checkedAt):
		return errors.New("invalid forecast update time")
	case units.Temperature != "" && units.Temperature != "celsius":
		return errors.New("unexpected temperature unit")
	case units.WindSpeed != "" && units.WindSpeed != "m/s":
		return errors.New("unexpected wind speed unit")
	}
	return nil
}

func (d forecastDocument) measurements() []weather.Point {
	steps := d.Properties.TimeSeries
	points := make([]weather.Point, 0, len(steps))

	for _, step := range steps {
		details := step.Data.Instant.Details
		if step.Time.IsZero() || details.Temperature == nil || details.WindSpeed == nil || *details.WindSpeed < 0 {
			continue
		}

		points = append(points, weather.Point{
			Time:         step.Time.UTC(),
			TemperatureC: *details.Temperature,
			WindSpeedMPS: *details.WindSpeed,
		})
	}

	return points
}
