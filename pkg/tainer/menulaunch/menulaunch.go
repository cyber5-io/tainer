// Package menulaunch lets the tainer CLI start the Linux menu app the first
// time it runs in a desktop session, so right after an install the menu
// appears the moment you use tainer, without the installer touching your
// session. After that, signing in starts it (its autostart entry), and a
// menu you quit stays quit.
package menulaunch

import (
	"os"
	"path/filepath"
)

// MenuBinary is where the tainer package installs the menu. A variable only
// so a field-test build can point at a dev menu:
// -ldflags "-X github.com/cyber5-io/tainer/pkg/tainer/menulaunch.MenuBinary=<path>".
var MenuBinary = "/opt/tainer/bin/tainer-menu"

// MenuBusName is the name a running menu holds on the session bus (its
// GTK application id).
const MenuBusName = "io.cyber5.TainerMenu"

// JoinedLine is what the CLI says when it starts the menu.
const JoinedLine = "The tainer menu just joined you — you'll find it in your tray."

// Why Decide said what it said.
const (
	ReasonFirstRun     = "first run"
	ReasonNoSession    = "no desktop session"
	ReasonRoot         = "running as root"
	ReasonStarted      = "the menu has run before"
	ReasonNotInstalled = "the menu is not installed"
	ReasonRunning      = "the menu is running"
	ReasonUnknown      = "can't tell whether the menu is running"
)

// Inputs are what the decision looks at.
type Inputs struct {
	Graphical    bool // a desktop session: WAYLAND_DISPLAY or DISPLAY
	Root         bool
	Stamped      bool // the menu has started for this user before
	BinaryExists bool
	// Running asks the session bus whether a menu holds MenuBusName; it is
	// called only when every cheaper gate has passed.
	Running func() (bool, error)
}

// Decide reports whether to start the menu now. The cheap gates come
// first; the bus is asked only on a first run.
func Decide(in Inputs) (bool, string) {
	switch {
	case !in.Graphical:
		return false, ReasonNoSession
	case in.Root:
		return false, ReasonRoot
	case in.Stamped:
		return false, ReasonStarted
	case !in.BinaryExists:
		return false, ReasonNotInstalled
	}
	running, err := in.Running()
	switch {
	case err != nil:
		return false, ReasonUnknown
	case running:
		// A menu from before the stamp existed: starting another would
		// only make it pop its window.
		return false, ReasonRunning
	}
	return true, ReasonFirstRun
}

// Graphical reports a desktop session from the environment.
func Graphical(getenv func(string) string) bool {
	return getenv("WAYLAND_DISPLAY") != "" || getenv("DISPLAY") != ""
}

// StampPath is the first-run stamp, beside the menu's tray marker in
// $XDG_CONFIG_HOME/tainer (default ~/.config/tainer). The menu writes it;
// the CLI only reads it.
func StampPath(getenv func(string) string, home string) string {
	if x := getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "tainer", "menu-started")
	}
	return filepath.Join(home, ".config", "tainer", "menu-started")
}

// UserStampPath is StampPath for this process's user.
func UserStampPath() string {
	home, _ := os.UserHomeDir()
	return StampPath(os.Getenv, home)
}

// WriteStamp records that the menu has started for this user.
func WriteStamp(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, nil, 0o644)
}
