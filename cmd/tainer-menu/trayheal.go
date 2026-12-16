package main

import (
	"os"
	"path/filepath"
)

// The GNOME extensions that host tray icons: Ubuntu ships its own build,
// Debian (and extensions.gnome.org) the upstream one. Either will do.
// Twin of the doctor's list and fold in pkg/tainer/doctor/loginitem_menu.go;
// keep the IDs, their order and the precedence in step so the menu and
// `tainer doctor` never disagree about the tray.
const (
	ubuntuIndicatorUUID   = "ubuntu-appindicators@ubuntu.com"
	upstreamIndicatorUUID = "appindicatorsupport@rgcjonas.gmail.com"
)

// indicatorUUIDs in the order a heal prefers them.
var indicatorUUIDs = []string{ubuntuIndicatorUUID, upstreamIndicatorUUID}

// trayExtensions folds every tray extension into one answer: any enabled
// is enabled; else any disabled is disabled, along with the one to switch
// on; all absent is absent; anything else (unreadable) is extNotGnome.
func trayExtensions(b shellBus) (extState, string) {
	off, absent := "", 0
	for _, uuid := range indicatorUUIDs {
		s, err := b.GetExtensionInfo(uuid)
		if err != nil {
			continue
		}
		switch s {
		case extEnabled:
			return extEnabled, ""
		case extDisabled:
			if off == "" {
				off = uuid
			}
		case extAbsent:
			absent++
		}
	}
	switch {
	case off != "":
		return extDisabled, off
	case absent == len(indicatorUUIDs):
		return extAbsent, ""
	}
	return extNotGnome, ""
}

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
	GetExtensionInfo(uuid string) (extState, error)
	EnableExtension(uuid string) error
	Notify(body string) error
}

// healTray turns a tray extension on once, when one is installed but off
// and none is on.
func healTray(b shellBus) {
	ext, uuid := trayExtensions(b)
	_, statErr := os.Stat(markerPath())
	if trayHeal(ext, statErr == nil) != healEnable {
		return
	}
	if err := b.EnableExtension(uuid); err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(markerPath()), 0o755); err == nil {
		_ = os.WriteFile(markerPath(), nil, 0o644)
	}
	_ = b.Notify(trayEnabledNote)
}
