package menulaunch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func TestDecideCoversEveryGate(t *testing.T) {
	ok := Inputs{Graphical: true, BinaryExists: true}
	notRunning := func() (bool, error) { return false, nil }
	running := func() (bool, error) { return true, nil }
	noBus := func() (bool, error) { return false, errors.New("no session bus") }
	cases := []struct {
		name   string
		mod    func(*Inputs)
		probe  func() (bool, error)
		fire   bool
		reason string
	}{
		{"first run in a desktop session", func(*Inputs) {}, notRunning, true, ReasonFirstRun},
		{"no graphical session", func(in *Inputs) { in.Graphical = false }, notRunning, false, ReasonNoSession},
		{"root", func(in *Inputs) { in.Root = true }, notRunning, false, ReasonRoot},
		{"menu not installed", func(in *Inputs) { in.BinaryExists = false }, notRunning, false, ReasonNotInstalled},
		{"menu has run before", func(in *Inputs) { in.Stamped = true }, notRunning, false, ReasonStarted},
		{"menu already running", func(*Inputs) {}, running, false, ReasonRunning},
		{"bus can't say", func(*Inputs) {}, noBus, false, ReasonUnknown},
	}
	for _, c := range cases {
		in := ok
		c.mod(&in)
		asked := false
		in.Running = func() (bool, error) { asked = true; return c.probe() }
		fire, reason := Decide(in)
		if fire != c.fire || reason != c.reason {
			t.Errorf("%s: got (%v, %q), want (%v, %q)", c.name, fire, reason, c.fire, c.reason)
		}
		// The bus is asked only once every cheap gate has passed.
		if asked && reason != ReasonFirstRun && reason != ReasonRunning && reason != ReasonUnknown {
			t.Errorf("%s: asked the session bus although a cheaper gate decided", c.name)
		}
	}
}

func TestGraphicalSessionFromEnv(t *testing.T) {
	cases := []struct {
		wayland, x11 string
		want         bool
	}{{"wayland-0", "", true}, {"", ":0", true}, {"", "", false}}
	for _, c := range cases {
		env := map[string]string{"WAYLAND_DISPLAY": c.wayland, "DISPLAY": c.x11}
		if got := Graphical(func(k string) string { return env[k] }); got != c.want {
			t.Errorf("WAYLAND_DISPLAY=%q DISPLAY=%q: got %v", c.wayland, c.x11, got)
		}
	}
}

func TestStampPathSitsBesideTheTrayMarker(t *testing.T) {
	env := map[string]string{"XDG_CONFIG_HOME": "/x/cfg"}
	if got := StampPath(func(k string) string { return env[k] }, "/home/u"); got != "/x/cfg/tainer/menu-started" {
		t.Errorf("got %q", got)
	}
	if got := StampPath(func(string) string { return "" }, "/home/u"); got != "/home/u/.config/tainer/menu-started" {
		t.Errorf("got %q", got)
	}
}

func TestStampWritesOnceAndStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg", "tainer", "menu-started")
	for range 2 {
		if err := WriteStamp(path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stamp missing: %v", err)
	}
}

func TestJoinedLineIsPlain(t *testing.T) {
	for _, word := range []string{"daemon", "process", "D-Bus", "binary", "engine", "podman", "docker"} {
		if containsFold(JoinedLine, word) {
			t.Errorf("%q says %q", JoinedLine, word)
		}
	}
}
