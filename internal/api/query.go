package api

import (
	"errors"
	"net/url"
	"regexp"
	"time"

	"github.com/emiljdev/forecast-api/internal/geo"
	"github.com/emiljdev/forecast-api/internal/weather"
)

var utcTimestamp = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?(Z|[+-]00:00)$`)

func parseEvent(rawQuery string) (weather.Event, error) {
	query, err := parseQuery(rawQuery)
	if err != nil {
		return weather.Event{}, err
	}

	lat, latOK := geo.ParseDegrees(query.Get("lat"), 90)
	lon, lonOK := geo.ParseDegrees(query.Get("lon"), 180)
	if !latOK || !lonOK {
		return weather.Event{}, weather.ErrInvalidLocation
	}

	start, err := parseStart(query.Get("start"))
	if err != nil {
		return weather.Event{}, err
	}

	return weather.Event{
		Location: weather.Location{Latitude: lat, Longitude: lon},
		Start:    start,
	}, nil
}

func parseQuery(rawQuery string) (url.Values, error) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, errors.New("invalid query string")
	}

	for _, field := range []string{"lat", "lon", "start"} {
		if len(query[field]) != 1 {
			return nil, errors.New("supply lat, lon and start once each")
		}
	}

	return query, nil
}

func parseStart(value string) (time.Time, error) {
	if !utcTimestamp.MatchString(value) {
		return time.Time{}, errors.New("start must be an RFC 3339 timestamp in UTC")
	}

	start, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, errors.New("invalid event start")
	}

	return start.UTC(), nil
}
