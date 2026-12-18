package metno_test

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/emiljdev/forecast-api/internal/api"
	"github.com/emiljdev/forecast-api/internal/metno"
	"github.com/emiljdev/forecast-api/internal/weather"
)

func TestReadersWaitForRefreshOnlyAfterExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().Add(3 * time.Hour)
		release := make(chan struct{})
		client := clientWithRefresh(t, start, blockedForecast(release))
		first := forecastAt(t, client, oslo, start)

		time.Sleep(2 * time.Hour)
		forecastAt(t, client, oslo, start)
		synctest.Wait()
		if cached := forecastAt(t, client, oslo, start); cached != first {
			t.Errorf("got %+v during refresh, want %+v", cached, first)
		}

		time.Sleep(time.Nanosecond)
		waiter := startLookup(t.Context(), client)
		select {
		case err := <-waiter:
			t.Fatalf("lookup finished before the refresh completed: %v", err)
		default:
		}

		close(release)
		if err := <-waiter; err != nil {
			t.Fatal(err)
		}
		checkRefreshed(t, client, oslo, start)
	})
}

func TestCloseCancelsAndWaitsForBackgroundRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().Add(3 * time.Hour)
		release := make(chan struct{})
		client := clientWithRefresh(t, start, func(r *http.Request) http.Response {
			<-r.Context().Done()
			<-release
			return http.Response{StatusCode: http.StatusNotModified, Body: http.NoBody}
		})

		forecastAt(t, client, oslo, start)
		time.Sleep(time.Hour)
		forecastAt(t, client, oslo, start)
		synctest.Wait()

		checkShutdown(t, client, release)
		if _, err := client.Series(t.Context(), oslo); err == nil {
			t.Error("closed client accepted a new lookup")
		}
	})
}

func TestNewVenuesLeaveCapacityForTwoRefreshes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().UTC().Add(3 * time.Hour)
		client := newClient(t, 6, func(*http.Request) http.Response {
			return forecastResponse(start)
		})
		forecastAt(t, client, oslo, start)
		forecastAt(t, client, bergen, start)

		time.Sleep(time.Hour)
		checkNewVenueBurst(t, client, start)

		forecastAt(t, client, oslo, start)
		forecastAt(t, client, bergen, start)
		synctest.Wait()
		checkRefreshed(t, client, oslo, start)
		checkRefreshed(t, client, bergen, start)
	})
}

func TestRedirectedRefreshCanUseReservedCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().Add(3 * time.Hour)
		client := clientWithResponses(t,
			forecastResponse(start),
			forecastResponse(start), forecastResponse(start),
			redirectResponse(), forecastResponse(start),
		)

		forecastAt(t, client, oslo, start)
		time.Sleep(time.Hour)
		forecastAt(t, client, bergen, start)
		forecastAt(t, client, sydney, start)

		forecastAt(t, client, oslo, start)
		synctest.Wait()
		checkRefreshed(t, client, oslo, start)
	})
}

func TestCleanupKeepsRecentlyDueVenuesEligibleForRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().Add(5 * time.Hour)
		client := newClient(t, 4, revalidatingForecast(t, start))
		first := forecastAt(t, client, sydney, start)

		time.Sleep(3*time.Hour + 30*time.Second)
		forecastAt(t, client, oslo, start)
		forecastAt(t, client, bergen, start)

		renewed := forecastAt(t, client, sydney, start)
		if !renewed.CheckedAt.Equal(time.Now()) || renewed.UpdatedAt != first.UpdatedAt {
			t.Errorf("expected a conditional refresh after cleanup, got %+v", renewed)
		}
	})
}

func checkNewVenueBurst(t *testing.T, client *metno.Client, start time.Time) {
	t.Helper()

	handler := api.New(client, "MET Norway")
	startParam := start.Format(time.RFC3339)
	var served atomic.Int32
	var views sync.WaitGroup
	for venue := range 80 {
		views.Go(func() {
			response := getWeather(handler, venue, startParam)
			if response.Code == http.StatusOK {
				served.Add(1)
				return
			}
			retry := response.Header().Get("Retry-After")
			if response.Code != http.StatusServiceUnavailable || retry != "1" {
				t.Errorf("venue %d: got HTTP %d, Retry-After %q, want 503 and 1", venue, response.Code, retry)
			}
		})
	}
	views.Wait()
	if got := served.Load(); got != 2 {
		t.Errorf("served %d new venues, want 2", got)
	}
}

func clientWithRefresh(t *testing.T, start time.Time, refresh metTransport) *metno.Client {
	t.Helper()

	return newClient(t, 2, func(r *http.Request) http.Response {
		if r.Header.Get("If-Modified-Since") != "" {
			return refresh(r)
		}

		resp := forecastResponse(start)
		resp.Header.Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		return resp
	})
}

func checkRefreshed(t *testing.T, client *metno.Client, venue weather.Location, start time.Time) {
	t.Helper()

	updated := forecastAt(t, client, venue, start)
	if !updated.CheckedAt.Equal(time.Now()) {
		t.Errorf("venue %v: got check time %v, want %v", venue, updated.CheckedAt, time.Now())
	}
}

func checkShutdown(t *testing.T, client *metno.Client, release chan<- struct{}) {
	t.Helper()

	shutdown := time.Now()
	stopped := make(chan struct{})
	go func() {
		client.Close()
		close(stopped)
	}()
	synctest.Wait()
	select {
	case <-stopped:
		t.Error("Close returned while the refresh was still active")
	default:
	}

	close(release)
	<-stopped
	if elapsed := time.Since(shutdown); elapsed != 0 {
		t.Errorf("shutdown took %v, want immediate cancellation", elapsed)
	}
}
