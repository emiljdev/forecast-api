package metno_test

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/metno"
	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestWarningsHaveSeparateRateLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLogs(t)
		start := time.Now().Add(3 * time.Hour)
		failure := http.Response{StatusCode: http.StatusBadGateway, Body: http.NoBody}
		client := clientWithResponses(t,
			failure, deprecatedForecast(start),
			failure, deprecatedForecast(start),
			failure, deprecatedForecast(start),
		)

		for _, lon := range []float64{6, 7, 8} {
			if _, err := client.Series(t.Context(), weather.Location{Latitude: 59, Longitude: lon}); err == nil {
				t.Fatal("lookup succeeded after HTTP 502")
			}
			forecastAt(t, client, weather.Location{Latitude: 60, Longitude: lon}, start)
			time.Sleep(30 * time.Second)
		}

		if got := strings.Count(logs.String(), "MET response rejected"); got != 2 {
			t.Errorf("got %d failure warnings, want one per minute", got)
		}
		if got := strings.Count(logs.String(), "MET has deprecated"); got != 1 {
			t.Errorf("got %d deprecation warnings, want one per hour", got)
		}
	})
}

func TestWarningsOmitRequestURLsAndCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name      string
		transport http.RoundTripper
		warnings  int
	}{
		{"request failure", failingTransport{}, 1},
		{"read and close failures", metTransport(unreadableResponse), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLogs(t)
			client, err := metno.New("test@example.org", tc.transport)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.Close)

			_, err = client.Series(t.Context(), oslo)
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("got %v, want the underlying I/O error", err)
			}

			checkWarnings(t, logs.String(), tc.warnings)
		})
	}
}

type failingTransport struct{}

func (failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("request to %s: %w", r.URL, io.ErrUnexpectedEOF)
}

type failingBody struct {
	err error
}

func (b failingBody) Read([]byte) (int, error) {
	return 0, b.err
}

func (b failingBody) Close() error {
	return b.err
}

func deprecatedForecast(start time.Time) http.Response {
	resp := forecastResponse(start)
	resp.StatusCode = http.StatusNonAuthoritativeInfo
	return resp
}

func unreadableResponse(r *http.Request) http.Response {
	return http.Response{
		StatusCode: http.StatusOK,
		Body:       failingBody{err: fmt.Errorf("response from %s: %w", r.URL, io.ErrUnexpectedEOF)},
	}
}

func captureLogs(t *testing.T) *strings.Builder {
	t.Helper()

	output := &strings.Builder{}
	previous := log.Writer()
	log.SetOutput(output)
	t.Cleanup(func() { log.SetOutput(previous) })

	return output
}

func checkWarnings(t *testing.T, output string, want int) {
	t.Helper()

	if got := strings.Count(output, "WARN"); got != want {
		t.Errorf("got %d warnings, want %d", got, want)
	}
	for _, value := range []string{"api.met.no", "59.9123", "10.75"} {
		if strings.Contains(output, value) {
			t.Errorf("logged private request data %q", value)
		}
	}
}
