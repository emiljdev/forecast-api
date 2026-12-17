package metno

import (
	"math"
	"strconv"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

const endpoint = "https://api.met.no/weatherapi/locationforecast/2.0/compact"

type venue struct {
	lat, lon float64
}

func venueFor(location weather.Location) venue {
	return venue{lat: truncateCoordinate(location.Latitude), lon: truncateCoordinate(location.Longitude)}
}

func truncateCoordinate(degrees float64) float64 {
	const scale = 10_000
	magnitude := math.Abs(degrees)
	units := math.Round(magnitude * scale)
	if units/scale > magnitude {
		units--
	}

	if units == 0 {
		return 0
	}

	return math.Copysign(units/scale, degrees)
}

func (v venue) forecastURL() string {
	lat := strconv.FormatFloat(v.lat, 'f', -1, 64)
	lon := strconv.FormatFloat(v.lon, 'f', -1, 64)
	return endpoint + "?lat=" + lat + "&lon=" + lon
}

func (v venue) minCheckInterval() time.Duration {
	if v.lat >= 58 && v.lat < 70 && v.lon >= 5 && v.lon < 25 {
		return 30 * time.Minute
	}

	return 3 * time.Hour
}
