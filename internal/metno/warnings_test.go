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
)

func TestRepeatedDeprecationWarnsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLogs(t)
		start := time.Now().Add(time.Hour)
		client := newClient(t, 2, func(*http.Request) http.Response {
			resp := forecastResponse(start)
			resp.StatusCode = http.StatusNonAuthoritativeInfo
			return resp
		})

		forecastAt(t, client, oslo, start)
		forecastAt(t, client, bergen, start)

		if got := strings.Count(logs.String(), "WARN"); got != 1 {
			t.Errorf("got %d deprecation warnings, want 1", got)
		}
	})
}

func TestWarningsOmitRequestURLsAndCoordinates(t *testing.T) {
	for name, transport := range map[string]http.RoundTripper{
		"request failure":         failingTransport{},
		"read and close failures": metTransport(unreadableResponse),
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			client, err := metno.New("test@example.org", transport)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.Close)

			_, err = client.Series(t.Context(), oslo)
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("got %v, want the underlying I/O error", err)
			}

			if logs.Len() == 0 {
				t.Fatal("expected a warning")
			}
			for _, value := range []string{"api.met.no", "59.9123", "10.75"} {
				if strings.Contains(logs.String(), value) {
					t.Errorf("logged private request data %q", value)
				}
			}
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
