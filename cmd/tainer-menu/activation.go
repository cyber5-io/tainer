package main

import "sync"

// How a request to show the window plays out. On Wayland a window can only
// be raised or brought back from minimised with an activation token from
// the shell; without one GNOME refuses (focus-stealing prevention) and the
// minimised window stays put. A new window maps without one, so a hidden
// window is replaced rather than presented.

type winAction int

const (
	winOpen     winAction = iota // no window yet: make one
	winPresent                   // shown: bring it forward
	winClose                     // shown, and the tray click toggles it away
	winRecreate                  // minimised or otherwise hidden: replace it
)

// windowAction decides what a request does. toggles is true for the tray
// icon's click, which hides a window that is up and shows one that is
// closed or minimised (suspended). The tray menu's Open tainer and a second
// launch only ever show it: a window not in front (active) is replaced,
// since GNOME marks a minimised window suspended only after a few seconds
// and won't raise a buried one without a token.
func windowAction(exists, suspended, active, toggles bool) winAction {
	switch {
	case !exists:
		return winOpen
	case suspended:
		return winRecreate
	case toggles:
		return winClose
	case active:
		return winPresent
	}
	return winRecreate
}

// activationToken holds the token the tray host sends just before a click
// (StatusNotifierItem.ProvideXdgActivationToken), for the present that
// click causes. It is set from the D-Bus goroutine and taken on the GTK
// main loop.
type activationToken struct {
	mu sync.Mutex
	v  string
}

func (t *activationToken) set(token string) {
	t.mu.Lock()
	t.v = token
	t.mu.Unlock()
}

// take returns the pending token, once.
func (t *activationToken) take() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	v := t.v
	t.v = ""
	return v
}
