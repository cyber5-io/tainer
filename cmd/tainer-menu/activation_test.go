package main

import (
	"sync"
	"testing"
)

func TestWindowActionForEveryPathAndState(t *testing.T) {
	cases := []struct {
		name                               string
		exists, suspended, active, toggles bool
		want                               winAction
	}{
		{"tray click, no window", false, false, false, true, winOpen},
		{"tray click, window in front", true, false, true, true, winClose},
		{"tray click, window behind others", true, false, false, true, winClose},
		// A minimised window counts as not shown: the click brings it back.
		{"tray click, window minimised", true, true, false, true, winRecreate},
		{"Open tainer, no window", false, false, false, false, winOpen},
		{"Open tainer, window in front", true, false, true, false, winPresent},
		// GNOME marks a minimised window suspended only after a few seconds,
		// and without a token can't raise a buried one: anything not in
		// front is replaced, so Open tainer always shows the window.
		{"Open tainer, window behind others or just minimised", true, false, false, false, winRecreate},
		{"Open tainer, window minimised", true, true, false, false, winRecreate},
	}
	for _, c := range cases {
		if got := windowAction(c.exists, c.suspended, c.active, c.toggles); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestActivationTokenIsUsedOnce(t *testing.T) {
	var tok activationToken
	if tok.take() != "" {
		t.Fatal("no token before the host sends one")
	}
	tok.set("a")
	tok.set("b") // only the latest click's token is worth anything
	if got := tok.take(); got != "b" {
		t.Fatalf("got %q, want b", got)
	}
	if got := tok.take(); got != "" {
		t.Fatalf("a token activates once, got %q again", got)
	}
}

func TestActivationTokenIsSafeAcrossGoroutines(t *testing.T) {
	var tok activationToken
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() { defer wg.Done(); tok.set("x") }()
		go func() { defer wg.Done(); tok.take() }()
	}
	wg.Wait()
}
