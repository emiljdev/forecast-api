package metno

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/time/rate"

	"github.com/emiljdev/forecast-api/internal/weather"
)

type refreshKey struct{}

type requestResult struct {
	at      time.Time
	status  int
	expires time.Time
	retryAt time.Time
	err     error
}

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
	probe, err := c.limits.begin(entry.hasForecast())
	if err != nil {
		entry.nextCheck = later(time.Now().UTC().Add(capacityRetryDelay), c.limits.resumeTime())
		return err
	}

	resp, err := c.requestForecast(ctx, address, entry)
	result := requestResult{at: time.Now().UTC(), err: err}
	if resp != nil {
		defer c.closeResponse(resp)
		result.status = resp.StatusCode
		result.expires, _ = http.ParseTime(resp.Header.Get("Expires"))
		result.retryAt = parseRetryAfter(resp.Header.Get("Retry-After"), result.at)
		result.err = entry.applyResponse(resp, result.at)
	}

	entry.nextCheck = result.nextCheck(interval)
	if reason, until := c.limits.finish(probe, result); reason != "" {
		slog.Warn(reason, "retry_at", until)
	} else {
		c.warnings.report(result, entry.nextCheck)
	}
	return result.err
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

	return resp, nil
}

func (c *Client) closeResponse(resp *http.Response) {
	const maxDrainBytes = 64 << 10
	if resp.StatusCode >= http.StatusBadRequest && resp.ContentLength <= maxDrainBytes {
		_, _ = io.CopyN(io.Discard, resp.Body, maxDrainBytes)
	}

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

func (result requestResult) nextCheck(interval time.Duration) time.Time {
	earliest := later(result.at.Add(interval), later(result.expires, result.retryAt))
	if result.err == nil && earliest.Add(time.Minute).Before(result.at.Add(weather.MaxCheckAge)) {
		earliest = earliest.Add(rand.N(time.Minute))
	}
	return earliest
}

func (w *warnings) report(result requestResult, retryAt time.Time) {
	if errors.Is(result.err, context.Canceled) {
		return
	}
	if result.status == 0 {
		w.requestFailed.Do(func() {
			slog.Warn("MET request failed", "retry_at", retryAt)
		})
		return
	}

	if result.status == http.StatusNonAuthoritativeInfo {
		w.deprecated.Do(func() {
			slog.Warn("MET has deprecated this Locationforecast version")
		})
	}
	if result.err != nil && result.status != http.StatusForbidden && result.status != http.StatusTooManyRequests {
		w.responseRejected.Do(func() {
			slog.Warn("MET response rejected", "status", result.status)
		})
	}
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
