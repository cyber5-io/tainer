package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// fakeBus answers per extension; an extension not listed is absent.
type fakeBus struct {
	ext       map[string]extState
	infoErr   map[string]error
	enableErr error
	enabled   []string
	notified  []string
}

// ubuntuOnly is the shape most tests need: Ubuntu's extension in state s.
func ubuntuOnly(s extState) *fakeBus {
	return &fakeBus{ext: map[string]extState{ubuntuIndicatorUUID: s}}
}

func (f *fakeBus) GetExtensionInfo(uuid string) (extState, error) {
	if err := f.infoErr[uuid]; err != nil {
		return extNotGnome, err
	}
	if s, ok := f.ext[uuid]; ok {
		return s, nil
	}
	return extAbsent, nil
}
func (f *fakeBus) EnableExtension(uuid string) error {
	f.enabled = append(f.enabled, uuid)
	return f.enableErr
}
func (f *fakeBus) Notify(body string) error { f.notified = append(f.notified, body); return nil }

func TestHealTray(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	marker := filepath.Join(dir, "tainer", "tray-enabled")

	// disabled + no marker: enable, write marker, notify once.
	b := ubuntuOnly(extDisabled)
	healTray(b)
	if len(b.enabled) != 1 || len(b.notified) != 1 || b.notified[0] != "tainer turned on the system tray so its icon has a home" {
		t.Fatalf("enable path: %+v", b)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker not written: %v", err)
	}

	// disabled + marker: nothing.
	b = ubuntuOnly(extDisabled)
	healTray(b)
	if len(b.enabled) != 0 || len(b.notified) != 0 {
		t.Fatalf("marker path should do nothing: %+v", b)
	}

	// enabled: nothing.
	os.Remove(marker)
	b = ubuntuOnly(extEnabled)
	healTray(b)
	if len(b.enabled) != 0 || len(b.notified) != 0 {
		t.Fatalf("enabled path should do nothing: %+v", b)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker written when nothing was healed")
	}
}

func TestHealTrayFailedEnableLeavesNoTrace(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	b := ubuntuOnly(extDisabled)
	b.enableErr = errors.New("declined")
	healTray(b)
	if len(b.enabled) != 1 || len(b.notified) != 0 {
		t.Fatalf("failed enable: %+v", b)
	}
	if _, err := os.Stat(markerPath()); err == nil {
		t.Fatal("marker written after failed enable, next launch would not retry")
	}
}

func TestHealTrayAcceptsEitherExtension(t *testing.T) {
	cases := []struct {
		name string
		bus  *fakeBus
		want []string // extensions enabled
	}{
		{"Debian's disabled, no marker: enable that one",
			&fakeBus{ext: map[string]extState{upstreamIndicatorUUID: extDisabled}}, []string{upstreamIndicatorUUID}},
		{"both disabled: Ubuntu's",
			&fakeBus{ext: map[string]extState{ubuntuIndicatorUUID: extDisabled, upstreamIndicatorUUID: extDisabled}}, []string{ubuntuIndicatorUUID}},
		{"Ubuntu's off, Debian's on: the tray already has a home",
			&fakeBus{ext: map[string]extState{ubuntuIndicatorUUID: extDisabled, upstreamIndicatorUUID: extEnabled}}, nil},
		{"Debian's on, Ubuntu's absent: nothing",
			&fakeBus{ext: map[string]extState{upstreamIndicatorUUID: extEnabled}}, nil},
		{"neither installed: nothing",
			&fakeBus{}, nil},
		{"Ubuntu's unreadable, Debian's off: still heal Debian's",
			&fakeBus{ext: map[string]extState{upstreamIndicatorUUID: extDisabled}, infoErr: map[string]error{ubuntuIndicatorUUID: errors.New("timeout")}}, []string{upstreamIndicatorUUID}},
		{"nothing readable: nothing",
			&fakeBus{infoErr: map[string]error{ubuntuIndicatorUUID: errors.New("x"), upstreamIndicatorUUID: errors.New("x")}}, nil},
	}
	for _, c := range cases {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		healTray(c.bus)
		if strings.Join(c.bus.enabled, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: enabled %v, want %v", c.name, c.bus.enabled, c.want)
		}
	}
}

func TestTrayExtensionsFold(t *testing.T) {
	cases := []struct {
		name  string
		bus   *fakeBus
		state extState
		uuid  string
	}{
		{"Ubuntu on", ubuntuOnly(extEnabled), extEnabled, ""},
		{"Debian off", &fakeBus{ext: map[string]extState{upstreamIndicatorUUID: extDisabled}}, extDisabled, upstreamIndicatorUUID},
		{"both absent", &fakeBus{}, extAbsent, ""},
		{"one unreadable, other absent", &fakeBus{infoErr: map[string]error{upstreamIndicatorUUID: errors.New("x")}}, extNotGnome, ""},
	}
	for _, c := range cases {
		s, u := trayExtensions(c.bus)
		if s != c.state || u != c.uuid {
			t.Errorf("%s: got %v %q, want %v %q", c.name, s, u, c.state, c.uuid)
		}
	}
}
