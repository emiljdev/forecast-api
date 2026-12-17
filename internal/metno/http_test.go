package metno_test

import (
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emiljdev/forecast-api/internal/metno"
)

func TestClientReusesConnectionForGzipForecasts(t *testing.T) {
	start := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
	var requests, connections atomic.Int32
	server := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if got := r.Header.Get("Accept-Encoding"); got != "gzip" {
			t.Errorf("Accept-Encoding = %q, want gzip", got)
		}
		writeGzipForecast(t, w, start)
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
	t.Cleanup(client.Close)

	forecastAt(t, client, oslo, start)
	forecastAt(t, client, bergen, start)

	if got := requests.Load(); got != 2 {
		t.Errorf("got %d MET requests, want 2", got)
	}
	if got := connections.Load(); got != 1 {
		t.Errorf("got %d connections, want 1", got)
	}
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
