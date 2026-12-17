package metno

import (
	"maps"
	"time"

	"github.com/emiljdev/forecast-api/internal/weather"
)

const maxLocations = 180_000

type cacheEntry struct {
	series       weather.Series
	lastModified string
	nextCheck    time.Time
	refreshErr   error
	refreshing   bool
}

func (c *Client) cachedEntry(key venue) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry := c.entries[key]
	return entry, time.Now().Before(entry.nextCheck)
}

func (c *Client) refreshForecast(key venue, address string) (cacheEntry, error) {
	entry, err := c.beginRefresh(key)
	if err != nil || !entry.refreshing {
		return entry, err
	}
	defer c.active.Done()

	entry.refreshErr = c.updateCacheEntry(c.lifetime, address, key.minCheckInterval(), &entry)
	entry.refreshing = false

	c.mu.Lock()
	c.entries[key] = entry
	c.mu.Unlock()

	return entry, nil
}

func (c *Client) beginRefresh(key venue) (cacheEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.lifetime.Err() != nil {
		return cacheEntry{}, errClosed
	}

	now := time.Now()
	entry, exists := c.entries[key]
	if !exists && !c.makeCacheSpace(now) {
		return cacheEntry{}, errBusy
	}

	if now.Before(entry.nextCheck) {
		return entry, nil
	}
	if !c.takeRequestToken(now) {
		entry.refreshErr = errBusy
		entry.nextCheck = now.Add(capacityRetryDelay)
		return entry, nil
	}

	c.active.Add(1)
	entry.refreshing = true
	c.entries[key] = entry
	return entry, nil
}

func (c *Client) makeCacheSpace(now time.Time) bool {
	if !now.Before(c.nextCleanup) {
		maps.DeleteFunc(c.entries, func(_ venue, entry cacheEntry) bool {
			freshUntil := entry.series.CheckedAt.Add(weather.MaxCheckAge)
			return !entry.refreshing && !now.Before(entry.nextCheck) && now.After(freshUntil)
		})
		c.nextCleanup = now.Add(time.Minute)
	}

	return len(c.entries) < maxLocations
}

func (c *Client) freshSeries(entry cacheEntry) (weather.Series, error) {
	if entry.series.Fresh() {
		return entry.series, nil
	}
	if entry.refreshErr == nil {
		return weather.Series{}, weather.ErrStale
	}

	c.mu.Lock()
	retryAt := later(entry.nextCheck, c.pausedUntil)
	c.mu.Unlock()

	return weather.Series{}, &weather.RetryError{Err: entry.refreshErr, At: retryAt}
}
