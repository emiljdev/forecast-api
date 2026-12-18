package metno_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/api"
	"github.com/emiljdev/forecast-api/internal/metno"
	"github.com/emiljdev/forecast-api/internal/weather"
)

var (
	oslo   = weather.Location{Latitude: 59.912399, Longitude: 10.7500001}
	bergen = weather.Location{Latitude: 60.39, Longitude: 5.32}
	sydney = weather.Location{Latitude: -33.8688, Longitude: 151.2093}
)

func TestEventsAtOneVenueShareOneRequest(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	client := newClient(t, 1, func(r *http.Request) http.Response {
		const want = "https://api.met.no/weatherapi/locationforecast/2.0/compact?lat=59.9123&lon=10.75"
		if r.URL.String() != want || !strings.Contains(r.UserAgent(), "test@example.org") {
			t.Errorf("unexpected request to %s with user agent %q", r.URL, r.UserAgent())
		}
		return forecastResponse(start)
	})

	first := forecastAt(t, client, oslo, start)
	sameVenue := weather.Location{Latitude: 59.9123, Longitude: 10.75}
	second := forecastAt(t, client, sameVenue, start.Add(6*time.Hour))

	if first.TemperatureC != 0 || first.WindSpeedMPS != 0 {
		t.Errorf("first event: got %+v, want 0 °C and 0 m/s", first.Point)
	}
	if second.TemperatureC != -3.5 || second.WindSpeedMPS != 7.2 {
		t.Errorf("second event: got %+v, want -3.5 °C and 7.2 m/s", second.Point)
	}
}

func TestPeakTrafficSharesForecastsByVenue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const (
			viewsPerSecond = 80
			viewsPerVenue  = 8
			seconds        = 10
			totalViews     = seconds * viewsPerSecond
			metLatency     = 50 * time.Millisecond
		)

		start := time.Now().UTC().Add(time.Hour)
		client := newClient(t, totalViews/viewsPerVenue, func(*http.Request) http.Response {
			time.Sleep(metLatency)
			return forecastResponse(start)
		})
		handler := api.New(client, "MET Norway")

		startParam := start.Format(time.RFC3339)
		var views sync.WaitGroup
		for i := range totalViews {
			venue := i / viewsPerVenue
			views.Go(func() {
				response := getWeather(handler, venue, startParam)
				if response.Code != http.StatusOK {
					t.Errorf("view %d: got HTTP %d, want 200: %s", i, response.Code, response.Body)
				}
			})
			time.Sleep(time.Second / viewsPerSecond)
		}
		views.Wait()
	})
}

func TestCancelingOneReaderKeepsTheSharedRequestAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		client := newClient(t, 1, blockedForecast(release))

		ctx, cancel := context.WithCancel(t.Context())
		first := startLookup(ctx, client)
		second := startLookup(t.Context(), client)
		cancel()

		if err := <-first; !errors.Is(err, context.Canceled) {
			t.Errorf("first lookup: got %v, want cancellation", err)
		}

		close(release)
		if err := <-second; err != nil {
			t.Errorf("second lookup failed: %v", err)
		}
	})
}

func TestRevalidationPreservesPublicationTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().Add(4 * time.Hour)
		client := newClient(t, 2, revalidatingForecast(t, start))

		first := forecastAt(t, client, oslo, start)
		time.Sleep(45 * time.Minute)
		if cached := forecastAt(t, client, oslo, start); cached != first {
			t.Fatal("forecast changed before expiry")
		}

		time.Sleep(45 * time.Minute)
		if cached := forecastAt(t, client, oslo, start); cached != first {
			t.Fatal("expected the cached forecast while revalidating")
		}
		synctest.Wait()

		confirmed := forecastAt(t, client, oslo, start)
		if !confirmed.CheckedAt.Equal(time.Now()) || confirmed.UpdatedAt != first.UpdatedAt {
			t.Errorf("304 should only renew the check time, got %+v", confirmed)
		}
	})
}

func TestGlobalForecastExpiresBeforeNextCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nextCheck := time.Now().Add(3 * time.Hour)
		start := time.Now().Add(5 * time.Hour)
		client := newClient(t, 2, func(*http.Request) http.Response {
			return forecastResponse(start)
		})

		forecastAt(t, client, sydney, start)
		time.Sleep(2 * time.Hour)
		forecastAt(t, client, sydney, start)
		time.Sleep(time.Second)
		if _, err := client.Series(t.Context(), sydney); !errors.Is(err, weather.ErrStale) {
			t.Fatalf("after two hours: got %v, want stale forecast", err)
		}

		time.Sleep(time.Until(nextCheck))
		forecastAt(t, client, sydney, start)
	})
}

func TestThrottlingPausesOtherVenues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		throttled := http.Response{StatusCode: http.StatusTooManyRequests, Body: http.NoBody}
		client := clientWithResponses(t, throttled)

		checkRetryAt(t, client, oslo, time.Now().Add(30*time.Minute))
		checkRetryAt(t, client, bergen, time.Now().Add(time.Minute))
	})
}

func BenchmarkCachedEvent(b *testing.B) {
	event := weather.Event{Location: oslo, Start: time.Now().Add(time.Hour)}
	client := newClient(b, 1, func(*http.Request) http.Response {
		return forecastResponse(event.Start)
	})

	ctx := b.Context()
	if _, err := event.ForecastAtStart(ctx, client); err != nil {
		b.Fatal(err)
	}

	for b.Loop() {
		if _, err := event.ForecastAtStart(ctx, client); err != nil {
			b.Fatal(err)
		}
	}
}

type metTransport func(*http.Request) http.Response

func (send metTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response := send(r)
	return &response, nil
}

func getWeather(handler http.Handler, longitude int, start string) *httptest.ResponseRecorder {
	path := fmt.Sprintf("/v1/weather?lat=59&lon=%d&start=%s", longitude, start)
	request := httptest.NewRequest(http.MethodGet, path, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func newClient(t testing.TB, wantCalls int, send metTransport) *metno.Client {
	t.Helper()

	var calls atomic.Int32
	client, err := metno.New("test@example.org", metTransport(func(r *http.Request) http.Response {
		calls.Add(1)
		return send(r)
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.Close()
		if got := int(calls.Load()); got != wantCalls {
			t.Errorf("got %d MET requests, want %d", got, wantCalls)
		}
	})

	return client
}

func blockedForecast(release <-chan struct{}) metTransport {
	return func(r *http.Request) http.Response {
		select {
		case <-release:
			return forecastResponse(time.Now().Add(time.Hour))
		case <-r.Context().Done():
			return http.Response{StatusCode: http.StatusBadGateway, Body: http.NoBody}
		}
	}
}

func startLookup(ctx context.Context, client *metno.Client) <-chan error {
	result := make(chan error, 1)
	go func() {
		_, err := client.Series(ctx, oslo)
		result <- err
	}()
	synctest.Wait()

	return result
}

func revalidatingForecast(t *testing.T, start time.Time) metTransport {
	now := time.Now().UTC()
	modified := now.Add(-time.Hour).Format(http.TimeFormat)
	return func(r *http.Request) http.Response {
		validator := r.Header.Get("If-Modified-Since")
		if validator == "" {
			resp := forecastResponse(start)
			resp.Header.Set("Last-Modified", modified)
			resp.Header.Set("Expires", now.Add(time.Hour).Format(http.TimeFormat))
			return resp
		}

		if validator != modified {
			t.Errorf("If-Modified-Since = %q, want %q", validator, modified)
		}
		return http.Response{StatusCode: http.StatusNotModified, Body: http.NoBody}
	}
}

func forecastAt(t *testing.T, client *metno.Client, location weather.Location, start time.Time) weather.Forecast {
	t.Helper()

	event := weather.Event{Location: location, Start: start}
	forecast, err := event.ForecastAtStart(t.Context(), client)
	if err != nil {
		t.Fatalf("forecast at %v: %v", start, err)
	}

	return forecast
}

func forecastResponse(start time.Time) http.Response {
	return http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(forecastJSON(start))),
	}
}

func forecastJSON(start time.Time) string {
	return fmt.Sprintf(`{"properties":{
		"meta":{"updated_at":%q,"units":{"air_temperature":"celsius","wind_speed":"m/s"}},
		"timeseries":[
			{"time":%q,"data":{"instant":{"details":{"air_temperature":0,"wind_speed":0}}}},
			{"time":%q,"data":{"instant":{"details":{"air_temperature":-3.5,"wind_speed":7.2}}}}
		]}}`, time.Now().UTC().Add(-4*time.Hour).Format(time.RFC3339),
		start.UTC().Format(time.RFC3339), start.UTC().Add(6*time.Hour).Format(time.RFC3339))
}
