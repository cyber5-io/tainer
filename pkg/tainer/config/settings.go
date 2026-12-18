package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const settingsVersion = 1

// Settings are the host-wide preferences kept in SettingsFile.
type Settings struct {
	V          int    `json:"v"`
	DefaultDir string `json:"defaultDir,omitempty"`
}

// LoadSettings reads the settings file; a missing one is the zero value.
func LoadSettings() (Settings, error) {
	var s Settings
	b, err := os.ReadFile(SettingsFile())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, fmt.Errorf("read %s: %w", SettingsFile(), err)
	}
	if s.V != settingsVersion {
		return Settings{}, fmt.Errorf("read %s: unknown version %d", SettingsFile(), s.V)
	}
	return s, nil
}

// DefaultDirOrHome is the chosen default folder for new pods while it still
// exists, else the home folder.
func DefaultDirOrHome() string {
	if s, err := LoadSettings(); err == nil && s.DefaultDir != "" {
		if fi, err := os.Stat(s.DefaultDir); err == nil && fi.IsDir() {
			return s.DefaultDir
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

// SetDefaultDir records dir as where new pods go. It must be an existing
// absolute folder outside tainer's own files; the home folder itself is fine.
func SetDefaultDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("%q isn't a full path. Give the whole folder path, starting from the top.", dir)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("%s isn't a folder that exists. Create it first, or pick another.", dir)
	}
	d := canonicalPath(dir)
	home, _ := os.UserHomeDir()
	for _, guarded := range []string{BaseDir(), filepath.Join(home, ".cyberstack")} {
		if IsWithin(d, canonicalPath(guarded)) {
			return fmt.Errorf("%s holds tainer's own files, so new pods can't go there. Pick another folder.", dir)
		}
	}
	return updateSettings(func(s *Settings) { s.DefaultDir = dir })
}

func updateSettings(change func(*Settings)) error {
	if err := os.MkdirAll(BaseDir(), 0o755); err != nil {
		return err
	}
	release, err := lockFile(SettingsFile() + ".lock")
	if err != nil {
		return err
	}
	defer release()
	s, err := LoadSettings()
	if err != nil {
		return err
	}
	change(&s)
	s.V = settingsVersion
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := SettingsFile() + ".partial"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, SettingsFile()); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
