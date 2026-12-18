package metno_test

import (
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emiljdev/forecast-api/internal/metno"
	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestClientReusesConnectionForGzipForecasts(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	client := clientExpectingConnectionReuse(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept-Encoding"); got != "gzip" {
			t.Errorf("Accept-Encoding = %q, want gzip", got)
		}
		writeGzipForecast(t, w, start)
	})

	forecastAt(t, client, oslo, start)
	forecastAt(t, client, bergen, start)
}

func TestClientReusesConnectionAfterBadGateway(t *testing.T) {
	client := clientExpectingConnectionReuse(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, strings.Repeat("x", 8<<10), http.StatusBadGateway)
	})

	for _, venue := range []weather.Location{oslo, bergen} {
		if _, err := client.Series(t.Context(), venue); err == nil {
			t.Fatal("expected a forecast error after HTTP 502")
		}
	}
}

func TestErrorBodyDrainLimit(t *testing.T) {
	const limit = 64 << 10
	for _, tc := range []struct {
		size   int
		length int64
		want   int
	}{
		{limit, limit, limit},
		{limit + 1, limit + 1, 0},
		{limit + 1, -1, limit},
	} {
		body := strings.NewReader(strings.Repeat("x", tc.size))
		client := clientWithResponses(t, http.Response{
			StatusCode:    http.StatusBadGateway,
			ContentLength: tc.length,
			Body:          io.NopCloser(body),
		})

		if _, err := client.Series(t.Context(), oslo); err == nil {
			t.Fatal("expected a forecast error after HTTP 502")
		}
		if got := tc.size - body.Len(); got != tc.want {
			t.Errorf("Content-Length %d: read %d bytes, want %d", tc.length, got, tc.want)
		}
	}
}

func clientExpectingConnectionReuse(t *testing.T, serve http.HandlerFunc) *metno.Client {
	t.Helper()

	var requests, connections atomic.Int32
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		serve(w, r)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}

	client, err := metno.New("test@example.org", server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.Close()
		if got := requests.Load(); got != 2 {
			t.Errorf("got %d MET requests, want 2", got)
		}
		if got := connections.Load(); got != 1 {
			t.Errorf("got %d connections, want 1", got)
		}
	})
	return client
}

func writeGzipForecast(t *testing.T, w http.ResponseWriter, start time.Time) {
	t.Helper()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	body := gzip.NewWriter(w)
	if _, err := io.WriteString(body, forecastJSON(start)); err != nil {
		t.Error(err)
	}
	if err := body.Close(); err != nil {
		t.Error(err)
	}
}
