package doctor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type extCall struct{ args []string }

// linuxEnv builds an injected environment: a temp install tree, a fake
// gnome-extensions, and the calls it received.
func linuxEnv(t *testing.T, binary, autostart bool, desktop string, info string, infoErr error, enableErr error) (linuxMenuEnv, *[]extCall) {
	t.Helper()
	dir := t.TempDir()
	env := linuxMenuEnv{
		Binary:    filepath.Join(dir, "tainer-menu"),
		Autostart: filepath.Join(dir, "tainer-menu.desktop"),
		Marker:    filepath.Join(dir, "cfg", "tainer", "tray-enabled"),
		Desktop:   desktop,
	}
	if binary {
		os.WriteFile(env.Binary, nil, 0o755)
	}
	if autostart {
		os.WriteFile(env.Autostart, nil, 0o644)
	}
	calls := &[]extCall{}
	env.Ext = func(_ context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, extCall{args})
		if args[0] == "enable" {
			return nil, enableErr
		}
		return []byte(info), infoErr
	}
	return env, calls
}

func runLinux(env linuxMenuEnv, fix bool) Result {
	d := &run{opts: Options{Fix: fix}}
	d.checkMenuLinux(context.Background(), env)
	return d.report.Results[0]
}

const infoDisabled = "ubuntu-appindicators@ubuntu.com\n  Name: Ubuntu AppIndicators\n  Enabled: No\n  State: INITIALIZED\n"
const infoEnabled = "ubuntu-appindicators@ubuntu.com\n  Name: Ubuntu AppIndicators\n  Enabled: Yes\n  State: ACTIVE\n"

func TestLoginItemLinuxNoMenuApp(t *testing.T) {
	env, _ := linuxEnv(t, false, false, "GNOME", infoEnabled, nil, nil)
	d := &run{}
	started := false
	d.opts.Started = func(string) { started = true }
	d.checkMenuLinux(context.Background(), env)
	if len(d.report.Results) != 0 || started {
		t.Errorf("no menu app should add no card: %+v", d.report.Results)
	}
}

func TestLoginItemLinuxAutostartMissing(t *testing.T) {
	env, _ := linuxEnv(t, true, false, "GNOME", infoEnabled, nil, nil)
	r := runLinux(env, false)
	if r.Status != StatusWarn || r.Detail != "menu app won't start with your session" || r.Hint != "reinstalling the tainer package puts it back" {
		t.Errorf("%+v", r)
	}
}

func TestLoginItemLinuxTrayDisabled(t *testing.T) {
	env, calls := linuxEnv(t, true, true, "ubuntu:GNOME", infoDisabled, nil, nil)
	r := runLinux(env, false)
	if r.Status != StatusWarn || r.Detail != "the menu icon has nowhere to appear" || r.Hint != "`tainer doctor --fix` turns the system tray on" {
		t.Errorf("%+v", r)
	}
	for _, c := range *calls {
		if c.args[0] == "enable" {
			t.Error("enabled without --fix")
		}
	}
}

func TestLoginItemLinuxExtensionAbsent(t *testing.T) {
	env, _ := linuxEnv(t, true, true, "GNOME", "", &exec.ExitError{}, nil)
	r := runLinux(env, true)
	if r.Status != StatusWarn || r.Detail != "the menu icon has nowhere to appear" || !strings.Contains(r.Hint, "gnome-shell-extension-appindicator") || r.Fixed {
		t.Errorf("%+v", r)
	}
}

func TestLoginItemLinuxAllGood(t *testing.T) {
	env, _ := linuxEnv(t, true, true, "GNOME", infoEnabled, nil, nil)
	r := runLinux(env, false)
	if r.Status != StatusOK || r.Detail != "menu app starts with your session" {
		t.Errorf("%+v", r)
	}
}

func TestLoginItemLinuxNonGnomeSkipsTheExtension(t *testing.T) {
	env, calls := linuxEnv(t, true, true, "KDE", infoDisabled, nil, nil)
	r := runLinux(env, false)
	if r.Status != StatusOK || len(*calls) != 0 {
		t.Errorf("%+v calls=%v", r, *calls)
	}
	env, _ = linuxEnv(t, true, false, "KDE", "", nil, nil)
	if r := runLinux(env, false); r.Status != StatusWarn || r.Detail != "menu app won't start with your session" {
		t.Errorf("autostart still checked: %+v", r)
	}
}

func TestLoginItemLinuxNoGnomeExtensionsToolIsNotAbsent(t *testing.T) {
	env, _ := linuxEnv(t, true, true, "GNOME", "", exec.ErrNotFound, nil)
	if r := runLinux(env, false); r.Status != StatusOK {
		t.Errorf("%+v", r)
	}
}

func TestLoginItemLinuxGenericProbeErrorReportsOK(t *testing.T) {
	env, _ := linuxEnv(t, true, true, "GNOME", "", errors.New("no session bus"), nil)
	if r := runLinux(env, false); r.Status != StatusOK {
		t.Errorf("%+v", r)
	}
}

func TestLoginItemLinuxFixEnablesAndClearsTheMarker(t *testing.T) {
	env, calls := linuxEnv(t, true, true, "GNOME", infoDisabled, nil, nil)
	os.MkdirAll(filepath.Dir(env.Marker), 0o755)
	os.WriteFile(env.Marker, nil, 0o644)
	r := runLinux(env, true)
	if r.Status != StatusOK || !r.Fixed {
		t.Errorf("%+v", r)
	}
	var enabled bool
	for _, c := range *calls {
		if len(c.args) == 2 && c.args[0] == "enable" && c.args[1] == "ubuntu-appindicators@ubuntu.com" {
			enabled = true
		}
	}
	if !enabled {
		t.Errorf("enable not called: %v", *calls)
	}
	if _, err := os.Stat(env.Marker); !os.IsNotExist(err) {
		t.Error("marker should be removed")
	}
}

func TestLoginItemLinuxFixFailureKeepsTheMarkerAndTheWarning(t *testing.T) {
	env, _ := linuxEnv(t, true, true, "GNOME", infoDisabled, nil, errors.New("boom"))
	os.MkdirAll(filepath.Dir(env.Marker), 0o755)
	os.WriteFile(env.Marker, nil, 0o644)
	r := runLinux(env, true)
	if r.Status != StatusWarn || r.Fixed || r.Detail != "the menu icon has nowhere to appear" {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(env.Marker); err != nil {
		t.Error("marker should stay")
	}
}

func TestLoginItemLinuxMarkerPathHonoursXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x")
	if got := trayMarkerPath(); got != "/x/tainer/tray-enabled" {
		t.Error(got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/h")
	if got := trayMarkerPath(); got != "/h/.config/tainer/tray-enabled" {
		t.Error(got)
	}
}

func TestLoginItemLinuxCopyNeverNamesInternals(t *testing.T) {
	outcomes := map[string]func() linuxMenuEnv{
		"autostart": func() linuxMenuEnv { e, _ := linuxEnv(t, true, false, "GNOME", infoEnabled, nil, nil); return e },
		"disabled":  func() linuxMenuEnv { e, _ := linuxEnv(t, true, true, "GNOME", infoDisabled, nil, nil); return e },
		"absent":    func() linuxMenuEnv { e, _ := linuxEnv(t, true, true, "GNOME", "", &exec.ExitError{}, nil); return e },
		"ok":        func() linuxMenuEnv { e, _ := linuxEnv(t, true, true, "GNOME", infoEnabled, nil, nil); return e },
	}
	for name, mk := range outcomes {
		r := runLinux(mk(), false)
		if r.Detail == "" {
			t.Errorf("%s: empty result %+v", name, r)
		}
		text := strings.ToLower(r.Detail + " " + r.Hint)
		for _, w := range []string{"podman", "docker", "engine", " vm", "container"} {
			if strings.Contains(text, w) {
				t.Errorf("%s: %q in %q", name, w, text)
			}
		}
	}
}
