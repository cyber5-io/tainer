package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolatedHome points HOME and the settings folder at a temp tree.
func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	return home
}

func TestUnsafeProjectDir(t *testing.T) {
	home := isolatedHome(t)
	for _, d := range []string{filepath.Join(home, ".config", "tainer"), filepath.Join(home, ".cyberstack", "x"), filepath.Join(home, "child")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "homelink")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	unsafe := map[string]string{
		"home":               home,
		"config dir":         BaseDir(),
		"inside config dir":  filepath.Join(BaseDir(), "keys"),
		"holds config dir":   filepath.Join(home, ".config"),
		"cyberstack":         filepath.Join(home, ".cyberstack"),
		"inside cyberstack":  filepath.Join(home, ".cyberstack", "x"),
		"symlink to home":    link,
		"missing under link": filepath.Join(link, ".config", "tainer", "nope"),
	}
	for name, dir := range unsafe {
		err := UnsafeProjectDir(dir)
		var ue *UnsafeFolderError
		if !errors.As(err, &ue) || ue.Code != CodeUnsafeFolder {
			t.Errorf("%s: got %v, want UnsafeFolderError", name, err)
			continue
		}
		if strings.Contains(strings.ToLower(err.Error()), "engine") {
			t.Errorf("%s: copy mentions engine: %q", name, err)
		}
	}
	if err := UnsafeProjectDir(filepath.Join(home, "child")); err != nil {
		t.Errorf("child of home refused: %v", err)
	}
	if err := UnsafeProjectDir(filepath.Join(home, "not-yet", "pod")); err != nil {
		t.Errorf("missing child of home refused: %v", err)
	}
}

// A path under a regular file can't be resolved (ENOTDIR), but its nearest
// resolvable ancestor is a link into home, so it is still home's.
func TestUnsafeProjectDirResolvesPastUnresolvableTail(t *testing.T) {
	home := isolatedHome(t)
	outer := t.TempDir()
	link := filepath.Join(outer, "homelink")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".cyberstack"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UnsafeProjectDir(filepath.Join(link, ".cyberstack", "x")); err == nil {
		t.Error("path under a file inside ~/.cyberstack via a symlink was accepted")
	}
}
