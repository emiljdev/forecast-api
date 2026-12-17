package metno_test

import (
	"errors"
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlyOneRequestChecksAccessAfterForbidden(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const pause = 20 * time.Minute
		start := time.Now().UTC().Add(time.Hour)
		body, writer := io.Pipe()
		client := clientWithResponses(t,
			retryResponse(http.StatusForbidden, delaySeconds(pause)),
			http.Response{StatusCode: http.StatusOK, Body: body},
			forecastResponse(start),
		)
		t.Cleanup(func() { _ = writer.Close() })

		checkRetryAt(t, client, bergen, time.Now().Add(30*time.Minute))
		checkRetryAt(t, client, oslo, time.Now().Add(pause))
		time.Sleep(pause)

		result := startLookup(t.Context(), client)
		checkRetryAt(t, client, sydney, time.Now().Add(time.Second))

		if err := writer.CloseWithError(io.ErrUnexpectedEOF); err != nil {
			t.Fatal(err)
		}
		if err := <-result; !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("access check returned %v, want unexpected EOF", err)
		}
		checkRetryAt(t, client, sydney, time.Now().Add(time.Minute))
		time.Sleep(time.Minute)
		forecastAt(t, client, sydney, start)
	})
}

func TestRefusalBackoffResetsAfterRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().UTC().Add(4 * time.Hour)
		denied := http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody}
		client := clientWithResponses(t,
			denied, redirectResponse(), denied, denied, denied,
			forecastResponse(start), denied,
		)

		checkRetryAt(t, client, oslo, time.Now().Add(30*time.Minute))
		time.Sleep(15 * time.Minute)

		for _, delay := range []time.Duration{30 * time.Minute, time.Hour, time.Hour} {
			resume := time.Now().Add(delay)
			checkRetryAt(t, client, bergen, resume)
			checkRetryAt(t, client, sydney, resume)
			time.Sleep(delay)
		}

		forecastAt(t, client, bergen, start)
		checkRetryAt(t, client, oslo, time.Now().Add(30*time.Minute))
		checkRetryAt(t, client, sydney, time.Now().Add(15*time.Minute))
	})
}

func TestBlockedRedirectPreservesTheVenueWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLogs(t)
		start := time.Now().UTC().Add(time.Hour)
		client := clientWithResponses(t,
			http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody},
			redirectResponse(), redirectResponse(),
			forecastResponse(start),
		)

		checkRetryAt(t, client, oslo, time.Now().Add(30*time.Minute))
		time.Sleep(15 * time.Minute)

		venueRetry := time.Now().Add(30 * time.Minute)
		checkRetryAt(t, client, bergen, venueRetry)
		checkRetryAt(t, client, sydney, time.Now().Add(time.Minute))

		time.Sleep(time.Minute)
		forecastAt(t, client, sydney, start)
		checkRetryAt(t, client, bergen, venueRetry)
		checkWarnings(t, logs.String(), 2)
	})
}

func redirectResponse() http.Response {
	return http.Response{
		StatusCode: http.StatusTemporaryRedirect,
		Header:     http.Header{"Location": {"/forecast"}},
		Body:       http.NoBody,
	}
}
