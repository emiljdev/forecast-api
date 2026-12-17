package api

import (
	"errors"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

const decimalPlaces = 4

var (
	decimalDegrees = regexp.MustCompile(`^[+-]?\d+(\.\d+)?$`)
	utcTimestamp   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?(Z|[+-]00:00)$`)
)

func parseEvent(rawQuery string) (weather.Event, error) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return weather.Event{}, errors.New("invalid query string")
	}

	for _, field := range []string{"lat", "lon", "start"} {
		if len(query[field]) != 1 {
			return weather.Event{}, errors.New("supply lat, lon and start once each")
		}
	}

	lat, latOK := parseCoordinate(query.Get("lat"), 90)
	lon, lonOK := parseCoordinate(query.Get("lon"), 180)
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

func parseCoordinate(value string, limit float64) (float64, bool) {
	if !decimalDegrees.MatchString(value) {
		return 0, false
	}

	whole, fraction, _ := strings.Cut(value, ".")
	if len(fraction) > decimalPlaces {
		value = whole + "." + fraction[:decimalPlaces]
	}

	degrees, err := strconv.ParseFloat(value, 64)
	if err != nil || math.Abs(degrees) > limit {
		return 0, false
	}

	if math.Abs(degrees) == limit && strings.Trim(fraction, "0") != "" {
		return 0, false
	}

	return degrees, true
}
