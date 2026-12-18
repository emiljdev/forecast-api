package metno

import (
	"time"

	"github.com/emiljdev/forecast-api/internal/geo"
	"github.com/emiljdev/forecast-api/internal/weather"
)

const endpoint = "https://api.met.no/weatherapi/locationforecast/2.0/compact"

type venue struct {
	lat, lon geo.Coordinate
}

func venueFor(location weather.Location) venue {
	return venue{
		lat: geo.Truncate(location.Latitude),
		lon: geo.Truncate(location.Longitude),
	}
}

func (v venue) forecastURL() string {
	return endpoint + "?lat=" + v.lat.String() + "&lon=" + v.lon.String()
}

func (v venue) minCheckInterval() time.Duration {
	lat, lon := v.lat.Degrees(), v.lon.Degrees()
	if lat >= 58 && lat < 70 && lon >= 5 && lon < 25 {
		return 30 * time.Minute
	}

	return 3 * time.Hour
}
