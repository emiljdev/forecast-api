package main

import (
	"context"
	"strings"
	"testing"
)

func TestOnlyLiveModeRequiresMETContact(t *testing.T) {
	t.Setenv("MET_CONTACT", "")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	const addr = "127.0.0.1:0"
	if err := run(ctx, addr, false); err == nil || !strings.Contains(err.Error(), "MET_CONTACT") {
		t.Errorf("live startup: got %v, want a MET_CONTACT error", err)
	}

	if err := run(ctx, addr, true); err != nil {
		t.Errorf("demo startup without MET_CONTACT: %v", err)
	}
}
