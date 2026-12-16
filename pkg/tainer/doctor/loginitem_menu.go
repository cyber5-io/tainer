package doctor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The menu app's Linux footprint, as the tainer package installs it.
const (
	linuxMenuBinary    = "/opt/tainer/bin/tainer-menu"
	linuxMenuAutostart = "/etc/xdg/autostart/tainer-menu.desktop"
	appIndicatorUUID   = "ubuntu-appindicators@ubuntu.com"
)

// linuxMenuEnv is everything the Linux menu check touches, so each outcome
// can be tested anywhere.
type linuxMenuEnv struct {
	Binary, Autostart, Marker string
	Desktop                   string // XDG_CURRENT_DESKTOP
	// Ext runs the gnome-extensions CLI.
	Ext func(ctx context.Context, args ...string) ([]byte, error)
}

func realLinuxMenuEnv() linuxMenuEnv {
	return linuxMenuEnv{
		Binary:    linuxMenuBinary,
		Autostart: linuxMenuAutostart,
		Marker:    trayMarkerPath(),
		Desktop:   os.Getenv("XDG_CURRENT_DESKTOP"),
		Ext: func(ctx context.Context, args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, "gnome-extensions", args...).Output()
		},
	}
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

// trayExtension reads `gnome-extensions info`. Anything it can't
// read is unknown, never a warning.
func trayExtension(ctx context.Context, env linuxMenuEnv) trayState {
	out, err := env.Ext(ctx, "info", appIndicatorUUID)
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

// checkMenuLinux reports whether the menu app starts with the session and
// has a tray to appear in. With Fix it turns a disabled tray extension on.
func (d *run) checkMenuLinux(ctx context.Context, env linuxMenuEnv) {
	// No menu app is a healthy machine (a server, say): no card at all.
	if _, err := os.Stat(env.Binary); err != nil {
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
	state := trayUnknown
	if strings.Contains(env.Desktop, "GNOME") {
		state = trayExtension(ctx, env)
	}
	switch state {
	case trayOff:
		r.Status, r.Detail = StatusWarn, "the menu icon has nowhere to appear"
		r.Hint = "`tainer doctor --fix` turns the system tray on"
		if d.opts.Fix {
			if _, err := env.Ext(ctx, "enable", appIndicatorUUID); err == nil {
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
