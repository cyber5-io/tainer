package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSettingsMissingFile(t *testing.T) {
	isolatedHome(t)
	s, err := LoadSettings()
	if err != nil || s != (Settings{}) {
		t.Fatalf("got %+v, %v; want zero value, nil", s, err)
	}
}

func TestSetDefaultDirRoundTrip(t *testing.T) {
	home := isolatedHome(t)
	dir := filepath.Join(home, "sites")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetDefaultDir(dir); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings()
	if err != nil || s.DefaultDir != dir || s.V != 1 {
		t.Fatalf("got %+v, %v", s, err)
	}
	if got := DefaultDirOrHome(); got != dir {
		t.Fatalf("DefaultDirOrHome = %q, want %q", got, dir)
	}
	fi, err := os.Stat(SettingsFile())
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode: %v, %v", fi, err)
	}
	if SettingsFile() != filepath.Join(BaseDir(), "settings.json") {
		t.Fatalf("SettingsFile = %q", SettingsFile())
	}
}

func TestSetDefaultDirRejects(t *testing.T) {
	home := isolatedHome(t)
	for _, d := range []string{BaseDir(), filepath.Join(home, ".cyberstack")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(home, "afile")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		"relative":    "sites",
		"missing":     filepath.Join(home, "nope"),
		"a file":      file,
		"config dir":  BaseDir(),
		"inside conf": filepath.Join(BaseDir(), "keys"),
		"cyberstack":  filepath.Join(home, ".cyberstack"),
	}
	for name, d := range bad {
		if err := SetDefaultDir(d); err == nil {
			t.Errorf("%s: accepted %q", name, d)
		}
	}
	if err := SetDefaultDir(home); err != nil {
		t.Errorf("home itself refused: %v", err)
	}
}

func TestDefaultDirOrHomeFallsBack(t *testing.T) {
	home := isolatedHome(t)
	if got := DefaultDirOrHome(); got != home {
		t.Fatalf("no settings: got %q, want %q", got, home)
	}
	dir := filepath.Join(home, "gone")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetDefaultDir(dir); err != nil {
		t.Fatal(err)
	}
	os.Remove(dir)
	if got := DefaultDirOrHome(); got != home {
		t.Fatalf("gone dir: got %q, want %q", got, home)
	}
}

func TestSetDefaultDirStoresTheCleanPath(t *testing.T) {
	home := isolatedHome(t)
	dir := filepath.Join(home, "sites")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SetDefaultDir(dir + "/"); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings()
	if err != nil || s.DefaultDir != dir {
		t.Fatalf("got %+v, %v, want %q", s, err, dir)
	}
}
