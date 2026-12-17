package metno

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/time/rate"

	"github.com/emiljdev/forecast-api/internal/weather"
)

type refreshKey struct{}

type warnings struct {
	requestFailed    rate.Sometimes
	responseRejected rate.Sometimes
	closeFailed      rate.Sometimes
	deprecated       rate.Sometimes
}

func newWarnings() warnings {
	return warnings{
		requestFailed:    rate.Sometimes{Interval: time.Minute},
		responseRejected: rate.Sometimes{Interval: time.Minute},
		closeFailed:      rate.Sometimes{Interval: time.Minute},
		deprecated:       rate.Sometimes{Interval: time.Hour},
	}
}

func (c *Client) updateCacheEntry(ctx context.Context, address string, interval time.Duration, entry *cacheEntry) error {
	resp, err := c.requestForecast(ctx, address, entry)
	now := time.Now().UTC()
	entry.nextCheck = now.Add(interval)
	if err != nil {
		c.warnRequestFailure(err, entry.nextCheck)
		return err
	}
	defer c.closeResponse(resp)

	expires, _ := http.ParseTime(resp.Header.Get("Expires"))
	retryAt := parseRetryAfter(resp.Header.Get("Retry-After"), now)
	entry.nextCheck = later(entry.nextCheck, later(expires, retryAt))

	if err := entry.applyResponse(resp, now); err != nil {
		c.handleResponseError(resp.StatusCode, now, retryAt)
		return err
	}

	if entry.nextCheck.Add(time.Minute).Before(now.Add(weather.MaxCheckAge)) {
		entry.nextCheck = entry.nextCheck.Add(rand.N(time.Minute))
	}
	return nil
}

func (c *Client) requestForecast(ctx context.Context, address string, entry *cacheEntry) (*http.Response, error) {
	if entry.hasForecast() {
		ctx = context.WithValue(ctx, refreshKey{}, true)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("build MET request: %w", err)
	}

	req.Header.Set("User-Agent", c.userAgent)
	if entry.lastModified != "" {
		req.Header.Set("If-Modified-Since", entry.lastModified)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request MET forecast: %w", errors.Unwrap(err))
	}

	if resp.StatusCode == http.StatusNonAuthoritativeInfo {
		c.warnings.deprecated.Do(func() {
			slog.Warn("MET has deprecated this Locationforecast version")
		})
	}

	return resp, nil
}

func (c *Client) closeResponse(resp *http.Response) {
	if err := resp.Body.Close(); err != nil {
		c.warnings.closeFailed.Do(func() { slog.Warn("failed to close MET response") })
	}
}

func (entry *cacheEntry) applyResponse(resp *http.Response, now time.Time) error {
	modified := lastModifiedHeader(resp.Header, now)
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNonAuthoritativeInfo:
		series, err := decodeSeries(resp.Body, now)
		if err != nil {
			return fmt.Errorf("decode MET forecast: %w", err)
		}
		entry.series = series
		entry.lastModified = modified

	case http.StatusNotModified:
		if entry.lastModified == "" {
			return errors.New("MET returned 304 without a validator")
		}
		entry.lastModified = cmp.Or(modified, entry.lastModified)
		entry.series.CheckedAt = now

	default:
		return fmt.Errorf("MET returned HTTP %d", resp.StatusCode)
	}

	return nil
}

func (c *Client) warnRequestFailure(err error, retryAt time.Time) {
	if errors.Is(err, context.Canceled) || errors.Is(err, errBusy) {
		return
	}

	c.warnings.requestFailed.Do(func() {
		slog.Warn("MET request failed", "retry_at", retryAt)
	})
}

func (c *Client) handleResponseError(status int, now, retryAt time.Time) {
	switch status {
	case http.StatusForbidden:
		c.pauseRequests(now, later(now.Add(minForbiddenPause), retryAt), "MET refused access")
	case http.StatusTooManyRequests:
		c.pauseRequests(now, later(now.Add(minThrottlePause), retryAt), "MET throttled requests")
	default:
		c.warnings.responseRejected.Do(func() {
			slog.Warn("MET response rejected", "status", status)
		})
	}
}

func (c *Client) pauseRequests(now, until time.Time, reason string) {
	c.mu.Lock()
	alreadyPaused := now.Before(c.pausedUntil)
	c.pausedUntil = later(c.pausedUntil, until)
	c.mu.Unlock()

	if !alreadyPaused {
		slog.Warn(reason, "retry_at", until)
	}
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) >= 10 {
		return errors.New("invalid MET redirect")
	}

	refresh, _ := req.Context().Value(refreshKey{}).(bool)
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.takeRequestToken(time.Now(), refresh) {
		return errBusy
	}
	return nil
}

func (c *Client) takeRequestToken(now time.Time, refresh bool) bool {
	if now.Before(c.pausedUntil) {
		return false
	}
	if !refresh && c.budget.TokensAt(now) < refreshReserve+1 {
		return false
	}

	return c.budget.AllowN(now, 1)
}

func lastModifiedHeader(header http.Header, now time.Time) string {
	value := header.Get("Last-Modified")
	modified, err := http.ParseTime(value)
	if err != nil || modified.After(now) {
		return ""
	}

	return value
}

func parseRetryAfter(value string, now time.Time) time.Time {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return now.Add(time.Duration(seconds) * time.Second)
	}

	date, _ := http.ParseTime(value)
	return date
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}
