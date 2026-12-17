package metno

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	requestsPerSecond    = 15
	burstCapacity        = 4
	refreshReserve       = 2
	maxRequestsPerLookup = 10

	capacityRetryDelay = time.Second
	probeRetryDelay    = time.Minute
	minThrottlePause   = time.Minute
	minForbiddenPause  = 15 * time.Minute
	maxForbiddenPause  = time.Hour
)

type requestLimits struct {
	mu             sync.Mutex
	budget         *rate.Limiter
	pausedUntil    time.Time
	forbiddenDelay time.Duration
	probing        bool
}

func newRequestLimits() *requestLimits {
	return &requestLimits{budget: rate.NewLimiter(requestsPerSecond, burstCapacity)}
}

func (l *requestLimits) begin(refresh bool) (probe bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.probing || !l.takeToken(refresh) {
		return false, errBusy
	}

	l.probing = l.forbiddenDelay > 0
	return l.probing, nil
}

func (l *requestLimits) checkRedirect(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" {
		return errors.New("MET redirects require HTTPS")
	}
	if len(via) >= maxRequestsPerLookup {
		return errors.New("too many MET redirects")
	}

	refresh, _ := req.Context().Value(refreshKey{}).(bool)
	l.mu.Lock()
	defer l.mu.Unlock()

	if !l.takeToken(refresh) {
		return errors.New("no capacity to follow MET redirect")
	}
	return nil
}

func (l *requestLimits) takeToken(refresh bool) bool {
	now := time.Now()
	if now.Before(l.pausedUntil) {
		return false
	}
	if !refresh && l.budget.TokensAt(now) < refreshReserve+1 {
		return false
	}

	return l.budget.AllowN(now, 1)
}

func (l *requestLimits) finish(probe bool, result requestResult) (reason string, until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if probe {
		l.probing = false
	}

	delay, reason := l.updateBackoff(probe, result)
	if delay == 0 {
		return "", time.Time{}
	}

	now := time.Now().UTC()
	if now.Before(l.pausedUntil) {
		reason = ""
	}
	l.pausedUntil = later(l.pausedUntil, later(now.Add(delay), result.retryAt))
	return reason, l.pausedUntil
}

func (l *requestLimits) updateBackoff(probe bool, result requestResult) (time.Duration, string) {
	switch {
	case result.status == http.StatusForbidden:
		if l.forbiddenDelay == 0 {
			l.forbiddenDelay = minForbiddenPause
		} else if probe {
			l.forbiddenDelay = min(2*l.forbiddenDelay, maxForbiddenPause)
		}
		return l.forbiddenDelay, "MET refused access"
	case result.status == http.StatusTooManyRequests:
		return minThrottlePause, "MET throttled requests"
	case probe && result.err == nil:
		l.forbiddenDelay = 0
	case probe && !errors.Is(result.err, context.Canceled):
		return probeRetryDelay, "MET access check failed"
	}

	return 0, ""
}

func (l *requestLimits) resumeTime() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.pausedUntil
}
