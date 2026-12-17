package metno_test

import (
	"errors"
	"net/http"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/metno"
	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestFailedRefreshDoesNotExtendFreshness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().UTC()
		start := now.Add(5 * time.Hour)
		retryAt := now.Add(3 * time.Hour)
		outage := retryResponse(http.StatusServiceUnavailable, retryAt.Format(http.TimeFormat))
		client := clientWithResponses(t, forecastResponse(start), outage, forecastResponse(start))

		first := forecastAt(t, client, oslo, start)
		time.Sleep(time.Hour)
		forecastAt(t, client, oslo, start)

		time.Sleep(time.Hour)
		if fallback := forecastAt(t, client, oslo, start); fallback != first {
			t.Errorf("failed refresh changed forecast from %+v to %+v", first, fallback)
		}
		time.Sleep(time.Nanosecond)
		checkRetryAt(t, client, oslo, retryAt)

		time.Sleep(time.Until(retryAt))
		forecastAt(t, client, oslo, start)
	})
}

func TestNotModifiedWithoutValidatorCannotRenewForecast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().Add(4 * time.Hour)
		unconfirmed := http.Response{StatusCode: http.StatusNotModified, Body: http.NoBody}
		client := clientWithResponses(t, forecastResponse(start), unconfirmed)

		forecastAt(t, client, oslo, start)
		time.Sleep(2*time.Hour + time.Second)
		checkRetryAt(t, client, oslo, time.Now().Add(30*time.Minute))
	})
}

func TestLongerPauseDelaysRetriesAtOtherVenues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := clientWithResponses(t,
			retryResponse(http.StatusServiceUnavailable, delaySeconds(time.Hour)),
			retryResponse(http.StatusTooManyRequests, delaySeconds(2*time.Hour)),
		)
		bergen := weather.Location{Latitude: 60.39, Longitude: 5.32}

		checkRetryAt(t, client, oslo, time.Now().Add(time.Hour))
		time.Sleep(10 * time.Minute)

		resume := time.Now().Add(2 * time.Hour)
		checkRetryAt(t, client, bergen, resume)
		checkRetryAt(t, client, oslo, resume)
		checkRetryAt(t, client, weather.Location{Latitude: 60, Longitude: 12}, resume)
	})
}

func checkRetryAt(t *testing.T, client *metno.Client, location weather.Location, want time.Time) {
	t.Helper()

	_, err := client.Series(t.Context(), location)
	retry, ok := errors.AsType[*weather.RetryError](err)
	if !ok || errors.Is(err, weather.ErrStale) {
		t.Fatalf("lookup for %v: got %v, want a temporary failure", location, err)
	}
	if !retry.At.Equal(want) {
		t.Errorf("lookup for %v: got retry at %v, want %v", location, retry.At, want)
	}
}

func clientWithResponses(t *testing.T, responses ...http.Response) *metno.Client {
	t.Helper()

	return newClient(t, len(responses), func(r *http.Request) http.Response {
		if len(responses) == 0 {
			t.Errorf("unexpected request to %s", r.URL)
			return http.Response{StatusCode: http.StatusBadGateway, Body: http.NoBody}
		}

		next := responses[0]
		responses = responses[1:]
		return next
	})
}

func retryResponse(status int, retryAfter string) http.Response {
	return http.Response{
		StatusCode: status,
		Header:     http.Header{"Retry-After": {retryAfter}},
		Body:       http.NoBody,
	}
}

func delaySeconds(delay time.Duration) string {
	return strconv.Itoa(int(delay / time.Second))
}
