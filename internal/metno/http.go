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

	"github.com/emiljdev/forecast-api/internal/weather"
)

func (c *Client) updateCacheEntry(ctx context.Context, address string, interval time.Duration, entry *cacheEntry) error {
	resp, err := c.requestForecast(ctx, address, entry.lastModified)
	now := time.Now().UTC()
	entry.nextCheck = now.Add(interval)
	if err != nil {
		return fmt.Errorf("request MET forecast: %w", err)
	}
	defer closeResponse(resp)

	expires, _ := http.ParseTime(resp.Header.Get("Expires"))
	retryAt := parseRetryAfter(resp.Header.Get("Retry-After"), now)
	entry.nextCheck = later(entry.nextCheck, later(expires, retryAt))
	c.handleStatus(resp.StatusCode, now, retryAt)

	if err := entry.applyResponse(resp, now); err != nil {
		return err
	}

	if entry.nextCheck.Add(time.Minute).Before(now.Add(weather.MaxCheckAge)) {
		entry.nextCheck = entry.nextCheck.Add(rand.N(time.Minute))
	}
	return nil
}

func (c *Client) requestForecast(ctx context.Context, address, lastModified string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, fmt.Errorf("build MET request: %w", err)
	}

	req.Header.Set("User-Agent", c.userAgent)
	if lastModified != "" {
		req.Header.Set("If-Modified-Since", lastModified)
	}

	return c.httpClient.Do(req)
}

func closeResponse(resp *http.Response) {
	if err := resp.Body.Close(); err != nil {
		slog.Warn("failed to close MET response")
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

func (c *Client) handleStatus(status int, now, retryAt time.Time) {
	var wait time.Duration
	switch status {
	case http.StatusForbidden:
		wait = 15 * time.Minute
	case http.StatusTooManyRequests:
		wait = time.Minute
	case http.StatusNonAuthoritativeInfo:
		slog.Warn("MET has deprecated this Locationforecast version")
		return
	default:
		return
	}

	c.mu.Lock()
	c.pausedUntil = later(c.pausedUntil, later(now.Add(wait), retryAt))
	c.mu.Unlock()
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" || len(via) >= 10 {
		return errors.New("invalid MET redirect")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.takeRequestToken(time.Now()) {
		return errBusy
	}
	return nil
}

func (c *Client) takeRequestToken(now time.Time) bool {
	return !now.Before(c.pausedUntil) && c.budget.AllowN(now, 1)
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
