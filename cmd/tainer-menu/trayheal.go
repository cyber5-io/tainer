package main

import (
	"os"
	"path/filepath"
)

// The GNOME shell extension that gives tray icons a home on Ubuntu.
const appIndicatorUUID = "ubuntu-appindicators@ubuntu.com"

const trayEnabledNote = "tainer turned on the system tray so its icon has a home"

type extState int

const (
	extEnabled extState = iota
	extDisabled
	extAbsent
	extNotGnome
)

type healAction int

const (
	healNothing healAction = iota
	healEnable
)

// trayHeal decides whether to switch the tray extension on. A marker means
// tainer already did it once, so a later "disabled" is the user's choice.
func trayHeal(ext extState, markerExists bool) healAction {
	if ext == extDisabled && !markerExists {
		return healEnable
	}
	return healNothing
}

func markerPath() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "tainer", "tray-enabled")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "tainer", "tray-enabled")
}

// shellBus is the slice of the GNOME session bus the self-heal needs.
type shellBus interface {
	GetExtensionInfo() (extState, error)
	EnableExtension() error
	Notify(body string) error
}

// healTray turns the tray extension on once, when it is installed but off.
func healTray(b shellBus) {
	ext, err := b.GetExtensionInfo()
	if err != nil {
		return
	}
	_, statErr := os.Stat(markerPath())
	if trayHeal(ext, statErr == nil) != healEnable {
		return
	}
	if err := b.EnableExtension(); err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(markerPath()), 0o755); err == nil {
		_ = os.WriteFile(markerPath(), nil, 0o644)
	}
	_ = b.Notify(trayEnabledNote)
}
