package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTrayHeal(t *testing.T) {
	cases := []struct {
		ext    extState
		marker bool
		want   healAction
	}{
		{extDisabled, false, healEnable},
		{extDisabled, true, healNothing},
		{extEnabled, false, healNothing},
		{extEnabled, true, healNothing},
		{extAbsent, false, healNothing},
		{extNotGnome, false, healNothing},
	}
	for _, c := range cases {
		if got := trayHeal(c.ext, c.marker); got != c.want {
			t.Errorf("trayHeal(%v, %v) = %v, want %v", c.ext, c.marker, got, c.want)
		}
	}
}

func TestMarkerPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	if got := markerPath(); got != "/x/cfg/tainer/tray-enabled" {
		t.Errorf("with XDG: %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	home, _ := os.UserHomeDir()
	if got := markerPath(); got != filepath.Join(home, ".config/tainer/tray-enabled") {
		t.Errorf("without XDG: %q", got)
	}
}

type fakeBus struct {
	ext       extState
	enableErr error
	enabled   int
	notified  []string
}

func (f *fakeBus) GetExtensionInfo() (extState, error) { return f.ext, nil }
func (f *fakeBus) EnableExtension() error              { f.enabled++; return f.enableErr }
func (f *fakeBus) Notify(body string) error            { f.notified = append(f.notified, body); return nil }

func TestHealTray(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	marker := filepath.Join(dir, "tainer", "tray-enabled")

	// disabled + no marker: enable, write marker, notify once.
	b := &fakeBus{ext: extDisabled}
	healTray(b)
	if b.enabled != 1 || len(b.notified) != 1 || b.notified[0] != "tainer turned on the system tray so its icon has a home" {
		t.Fatalf("enable path: %+v", b)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker not written: %v", err)
	}

	// disabled + marker: nothing.
	b = &fakeBus{ext: extDisabled}
	healTray(b)
	if b.enabled != 0 || len(b.notified) != 0 {
		t.Fatalf("marker path should do nothing: %+v", b)
	}

	// enabled: nothing.
	os.Remove(marker)
	b = &fakeBus{ext: extEnabled}
	healTray(b)
	if b.enabled != 0 || len(b.notified) != 0 {
		t.Fatalf("enabled path should do nothing: %+v", b)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker written when nothing was healed")
	}
}

func TestHealTrayFailedEnableLeavesNoTrace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	b := &fakeBus{ext: extDisabled, enableErr: errors.New("declined")}
	healTray(b)
	if b.enabled != 1 || len(b.notified) != 0 {
		t.Fatalf("failed enable: %+v", b)
	}
	if _, err := os.Stat(markerPath()); err == nil {
		t.Fatal("marker written after failed enable, next launch would not retry")
	}
}
