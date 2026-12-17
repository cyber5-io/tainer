package doctor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// The menu app's Linux footprint, as the tainer package installs it.
const (
	linuxMenuBinary    = "/opt/tainer/bin/tainer-menu"
	linuxMenuAutostart = "/etc/xdg/autostart/io.cyber5.TainerMenu.desktop"
)

// The GNOME extensions that host tray icons: Ubuntu ships its own build,
// Debian (and extensions.gnome.org) the upstream one. Either will do.
// Twin of the menu app's self-heal list and fold in cmd/tainer-menu/trayheal.go;
// keep the IDs, their order and the precedence in step.
const (
	ubuntuIndicatorUUID   = "ubuntu-appindicators@ubuntu.com"
	upstreamIndicatorUUID = "appindicatorsupport@rgcjonas.gmail.com"
)

// indicatorUUIDs in the order --fix prefers them.
var indicatorUUIDs = []string{ubuntuIndicatorUUID, upstreamIndicatorUUID}

// linuxMenuEnv is everything the Linux menu check touches, so each outcome
// can be tested anywhere.
type linuxMenuEnv struct {
	Binary, Autostart, Marker string
	Desktop                   string // XDG_CURRENT_DESKTOP
	Graphical                 bool   // a desktop session, not a console or ssh login
	// HostRegistered asks the session bus whether anything hosts tray icons.
	HostRegistered func(ctx context.Context) (bool, error)
	// Ext runs the gnome-extensions CLI.
	Ext func(ctx context.Context, args ...string) ([]byte, error)
}

func realLinuxMenuEnv() linuxMenuEnv {
	return linuxMenuEnv{
		Binary:         linuxMenuBinary,
		Autostart:      linuxMenuAutostart,
		Marker:         trayMarkerPath(),
		Desktop:        os.Getenv("XDG_CURRENT_DESKTOP"),
		Graphical:      graphicalSession(os.Getenv),
		HostRegistered: trayHostRegistered,
		Ext: func(ctx context.Context, args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, "gnome-extensions", args...).Output()
		},
	}
}

// graphicalSession: the menu app only ever runs inside a desktop session.
func graphicalSession(getenv func(string) string) bool {
	switch getenv("XDG_SESSION_TYPE") {
	case "x11", "wayland":
		return true
	}
	return getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""
}

// trayHostRegistered asks the StatusNotifierWatcher, the same question the
// menu app asks before it touches anything, on a connection of its own.
func trayHostRegistered(ctx context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return false, err
	}
	defer conn.Close()
	var v dbus.Variant
	w := conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher")
	if err := w.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, "org.kde.StatusNotifierWatcher", "IsStatusNotifierHostRegistered").Store(&v); err != nil {
		return false, err
	}
	on, _ := v.Value().(bool)
	return on, nil
}

// trayMarkerPath is the note the menu app leaves once it has turned the tray
// on. Twin of markerPath in cmd/tainer-menu/trayheal.go; keep the two in step.
func trayMarkerPath() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "tainer", "tray-enabled")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "tainer", "tray-enabled")
}

type trayState int

const (
	trayUnknown trayState = iota
	trayOn
	trayOff
	trayMissing
)

// trayExtension reads `gnome-extensions info` for one extension. Anything
// it can't read is unknown, never a warning.
func trayExtension(ctx context.Context, env linuxMenuEnv, uuid string) trayState {
	out, err := env.Ext(ctx, "info", uuid)
	if err != nil {
		// Only a clean non-zero exit means the extension isn't installed;
		// a timeout, no session bus or a missing CLI is just unknown.
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return trayMissing
		}
		return trayUnknown
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok || !strings.EqualFold(k, "enabled") {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "yes":
			return trayOn
		case "no":
			return trayOff
		}
	}
	return trayUnknown
}

// trayExtensions folds every tray extension into one answer: any on is on;
// else any off is off, along with the one --fix should enable; all absent
// is missing; anything else is unknown.
func trayExtensions(ctx context.Context, env linuxMenuEnv) (trayState, string) {
	off, missing := "", 0
	for _, uuid := range indicatorUUIDs {
		switch trayExtension(ctx, env, uuid) {
		case trayOn:
			return trayOn, ""
		case trayOff:
			if off == "" {
				off = uuid
			}
		case trayMissing:
			missing++
		}
	}
	switch {
	case off != "":
		return trayOff, off
	case missing == len(indicatorUUIDs):
		return trayMissing, ""
	}
	return trayUnknown, ""
}

// checkMenuLinux reports whether the menu app starts with the session and
// has a tray to appear in. With Fix it turns a disabled tray extension on.
func (d *run) checkMenuLinux(ctx context.Context, env linuxMenuEnv) {
	// No menu app, or no desktop for it to run in, is a healthy machine (a
	// server, say): no card at all.
	if _, err := os.Stat(env.Binary); err != nil || !env.Graphical {
		return
	}
	d.start(loginItemCheck)
	r := Result{Name: loginItemCheck}
	if _, err := os.Stat(env.Autostart); err != nil {
		r.Status, r.Detail = StatusWarn, "menu app won't start with your session"
		r.Hint = "reinstalling the tainer package puts it back"
		d.add(r)
		return
	}
	// A registered tray host settles it, whoever provides it; the extensions
	// are only asked when the bus says no or can't be reached.
	state, toEnable := trayUnknown, ""
	if on, err := env.HostRegistered(ctx); err == nil && on {
		state = trayOn
	} else if strings.Contains(env.Desktop, "GNOME") {
		state, toEnable = trayExtensions(ctx, env)
	}
	switch state {
	case trayOff:
		r.Status, r.Detail = StatusWarn, "the menu icon has nowhere to appear"
		r.Hint = "`tainer doctor --fix` turns the system tray on"
		if d.opts.Fix {
			if _, err := env.Ext(ctx, "enable", toEnable); err == nil {
				// Let the menu app self-heal again if the tray is ever switched off.
				_ = os.Remove(env.Marker)
				r = Result{Name: loginItemCheck, Status: StatusOK, Detail: "system tray turned on", Fixed: true}
			}
		}
	case trayMissing:
		r.Status, r.Detail = StatusWarn, "the menu icon has nowhere to appear"
		r.Hint = "install gnome-shell-extension-appindicator with apt, then sign out and back in"
	default:
		r.Status, r.Detail = StatusOK, "menu app starts with your session"
	}
	d.add(r)
}
