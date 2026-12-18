package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/api"
	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestWeatherResponseIncludesReadingAndAttribution(t *testing.T) {
	checked := time.Now().UTC().Truncate(time.Second)
	published := checked.Add(-time.Hour)
	start := checked.Add(time.Hour)
	point := weather.Point{Time: start, TemperatureC: -3.5, WindSpeedMPS: 7.2}

	source := sourceFunc(func(location weather.Location) (weather.Series, error) {
		want := weather.Location{Latitude: 59.9139, Longitude: -10.75}
		if location != want {
			t.Errorf("got location %v, want %v", location, want)
		}

		return weather.NewSeries(published, checked, []weather.Point{point}), nil
	})

	response := getWeather(source, "lat=59.913999999999999&lon=-10.75009&start="+start.Format(time.RFC3339))
	body := readResponse(t, response, http.StatusOK)

	for field, want := range map[string]any{
		"air_temperature_c": point.TemperatureC,
		"wind_speed_m_s":    point.WindSpeedMPS,
		"forecast_at":       start.Format(time.RFC3339),
		"updated_at":        published.Format(time.RFC3339),
		"checked_at":        checked.Format(time.RFC3339),
		"attribution":       "Test provider",
	} {
		if got := body[field]; got != want {
			t.Errorf("%s: got %v, want %v", field, got, want)
		}
	}
}

func TestInvalidQueryParameters(t *testing.T) {
	const venue = "lat=59&lon=10"
	start := "&start=" + time.Now().UTC().Add(time.Hour).Format(time.RFC3339)

	checkInvalidQuery(t, "lon=10"+start)
	checkInvalidQuery(t, "lat=59"+start)
	checkInvalidQuery(t, venue)

	checkInvalidQuery(t, venue+"&lat=60"+start)
	checkInvalidQuery(t, venue+"&lon=11"+start)
	checkInvalidQuery(t, venue+start+start)

	checkInvalidQuery(t, "lat=%zz&lon=10"+start)
	checkInvalidQuery(t, venue+start+"&lat=%zz")
}

func TestInvalidCoordinates(t *testing.T) {
	start := "&start=" + time.Now().UTC().Add(time.Hour).Format(time.RFC3339)

	for _, lat := range []string{"abc", "NaN", "0x1p5", "1e-999", "91", "90.000000000000001"} {
		checkInvalidQuery(t, "lat="+lat+"&lon=10"+start)
	}

	for _, lon := range []string{"abc", "-Inf", "1_0", "181", "-180.000000000000001"} {
		checkInvalidQuery(t, "lat=59&lon="+lon+start)
	}
}

func TestInvalidStartTimestamps(t *testing.T) {
	tomorrow := time.Now().UTC().Add(24 * time.Hour).Format(time.DateOnly)
	for _, start := range []string{
		"tomorrow",
		"2000-02-30T01:00:00Z",
		tomorrow + "T1:00:00Z",
		tomorrow + "T01:00:00,25Z",
		tomorrow + "T01:00:00.1234567891Z",
		tomorrow + "T01:00:00-01:00",
	} {
		checkInvalidQuery(t, "lat=59&lon=10&start="+start)
	}
}

func TestStartsOutsideEventWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const query = "lat=59&lon=10&start="
		now := time.Now().UTC()
		past := now.Add(-time.Nanosecond)
		tooLate := now.Add(7*24*time.Hour + time.Nanosecond)

		checkInvalidQuery(t, query+past.Format(time.RFC3339Nano))
		checkInvalidQuery(t, query+tooLate.Format(time.RFC3339Nano))
	})
}

func TestForecastErrors(t *testing.T) {
	now := time.Now().UTC()
	start := now.Add(6 * time.Hour)
	query := "lat=59&lon=10&start=" + start.Format(time.RFC3339)
	stale := now.Add(-3 * time.Hour)

	for _, tc := range []struct {
		name   string
		series weather.Series
		err    error
		status int
		code   string
	}{
		{
			name:   "no nearby forecast",
			series: weather.NewSeries(now, now, []weather.Point{{Time: now}}),
			status: http.StatusNotFound,
			code:   "no_forecast",
		},
		{
			name:   "stale forecast",
			series: weather.NewSeries(stale, stale, []weather.Point{{Time: start}}),
			status: http.StatusNotFound,
			code:   "recheck_pending",
		},
		{
			name:   "source failure",
			err:    errors.New("private upstream details"),
			status: http.StatusServiceUnavailable,
			code:   "forecast_unavailable",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := sourceFunc(func(weather.Location) (weather.Series, error) {
				return tc.series, tc.err
			})

			response := getWeather(source, query)
			body := readResponse(t, response, tc.status)
			if body["code"] != tc.code {
				t.Errorf("got code %v, want %q", body["code"], tc.code)
			}
			if tc.err != nil && body["error"] != "forecast temporarily unavailable" {
				t.Errorf("unexpected public error: %v", body["error"])
			}
			if got := response.Header().Get("Retry-After"); got != "" {
				t.Errorf("got Retry-After %q without a known retry time", got)
			}
		})
	}
}

func TestRetryAfterRoundsUpWithoutPassingEventStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().UTC()
		const delay = time.Second + time.Nanosecond
		source := sourceFunc(func(weather.Location) (weather.Series, error) {
			return weather.Series{}, &weather.RetryError{Err: errors.New("upstream failure"), At: now.Add(delay)}
		})

		for _, tc := range []struct {
			untilStart time.Duration
			want       string
		}{
			{time.Second, ""},
			{delay, ""},
			{2 * time.Second, "2"},
		} {
			start := now.Add(tc.untilStart).Format(time.RFC3339Nano)
			response := getWeather(source, "lat=59&lon=10&start="+start)
			readResponse(t, response, http.StatusServiceUnavailable)
			if got := response.Header().Get("Retry-After"); got != tc.want {
				t.Errorf("event in %v: got Retry-After %q, want %q", tc.untilStart, got, tc.want)
			}
		}
	})
}

type sourceFunc func(weather.Location) (weather.Series, error)

func (f sourceFunc) Series(_ context.Context, location weather.Location) (weather.Series, error) {
	return f(location)
}

func checkInvalidQuery(t *testing.T, query string) {
	t.Helper()

	source := sourceFunc(func(location weather.Location) (weather.Series, error) {
		t.Errorf("%q triggered a forecast lookup for %v", query, location)
		return weather.Series{}, nil
	})

	response := getWeather(source, query)
	body := readResponse(t, response, http.StatusBadRequest)
	if body["code"] != "invalid_request" {
		t.Errorf("%q: got code %v, want invalid_request", query, body["code"])
	}
}

func getWeather(source weather.Source, query string) *httptest.ResponseRecorder {
	handler := api.New(source, "Test provider")
	request := httptest.NewRequest(http.MethodGet, "/v1/weather?"+query, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	return response
}

func readResponse(t *testing.T, response *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()

	if response.Code != status {
		t.Fatalf("want HTTP %d, got %d: %s", status, response.Code, response.Body)
	}

	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("got Content-Type %q, want application/json", got)
	}

	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("got Cache-Control %q, want no-store", got)
	}

	body := map[string]any{}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	return body
}
