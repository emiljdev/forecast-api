package metno

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"golang.org/x/time/rate"

	"github.com/emiljdev/forecast-api/internal/weather"
)

const (
	requestsPerSecond = 15
	burstCapacity     = 4

	capacityRetryDelay = time.Second
	minThrottlePause   = time.Minute
	minForbiddenPause  = 15 * time.Minute
)

var (
	errBusy   = errors.New("forecast capacity exhausted")
	errClosed = errors.New("MET client closed")
)

type Client struct {
	httpClient *http.Client
	userAgent  string
	lifetime   context.Context
	cancel     context.CancelFunc
	active     sync.WaitGroup
	refreshes  singleflight.Group
	warnings   warnings

	mu          sync.Mutex
	entries     map[venue]cacheEntry
	nextCleanup time.Time
	budget      *rate.Limiter
	pausedUntil time.Time
}

// New creates a shared MET client identified by an email or contact URL.
func New(contact string, transport http.RoundTripper) (*Client, error) {
	contact = strings.TrimSpace(contact)
	if !validContact(contact) {
		return nil, errors.New("MET requires a contact email or website")
	}

	lifetime, cancel := context.WithCancel(context.Background())
	client := &Client{
		userAgent: "forecast-api/1.0 " + contact,
		lifetime:  lifetime,
		cancel:    cancel,
		entries:   make(map[venue]cacheEntry),
		budget:    rate.NewLimiter(requestsPerSecond, burstCapacity),
		warnings:  newWarnings(),
	}
	client.httpClient = &http.Client{
		Transport:     transport,
		Timeout:       5 * time.Second,
		CheckRedirect: client.checkRedirect,
	}

	return client, nil
}

// Series shares one MET request across events at the same location.
func (c *Client) Series(ctx context.Context, location weather.Location) (weather.Series, error) {
	if err := ctx.Err(); err != nil {
		return weather.Series{}, err
	}

	if c.lifetime.Err() != nil {
		return weather.Series{}, errClosed
	}

	if !location.Valid() {
		return weather.Series{}, weather.ErrInvalidLocation
	}

	key := venueFor(location)
	if entry, ok := c.cachedEntry(key); ok {
		return c.freshSeries(entry)
	}

	return c.waitForRefresh(ctx, key)
}

// Close cancels active requests and waits for them to finish.
func (c *Client) Close() {
	c.mu.Lock()
	c.cancel()
	c.mu.Unlock()

	c.active.Wait()
}

func (c *Client) waitForRefresh(ctx context.Context, key venue) (weather.Series, error) {
	address := key.forecastURL()
	results := c.refreshes.DoChan(address, func() (any, error) {
		return c.refreshForecast(key, address)
	})

	select {
	case <-ctx.Done():
		return weather.Series{}, ctx.Err()
	case result := <-results:
		if result.Err != nil {
			return weather.Series{}, result.Err
		}

		return c.freshSeries(result.Val.(cacheEntry))
	}
}

func validContact(contact string) bool {
	if contact == "" || strings.ContainsAny(contact, " \t\r\n") {
		return false
	}

	if address, err := mail.ParseAddress(contact); err == nil && address.Address == contact {
		return true
	}

	site, err := url.Parse(contact)
	return err == nil && (site.Scheme == "https" || site.Scheme == "http") &&
		site.Hostname() != "" && site.User == nil
}
