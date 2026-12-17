package main

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// The window's icons ship inside the binary and are laid out at startup
// in a private directory GTK's icon theme searches (window_linux.go adds
// it). Drawn by scripts/menu-icons.py.
//
//go:embed assets/icons/*.svg
var iconFiles embed.FS

// iconDir is where the icons go: the session's runtime directory (private
// to the user by design), or else a fresh temp directory of our own. Never
// a fixed /tmp path, which another local user could create first.
func iconDir(runtimeDir string) (string, error) {
	if runtimeDir != "" {
		return filepath.Join(runtimeDir, "tainer-menu", "icons"), nil
	}
	return os.MkdirTemp("", "tainer-menu-icons-")
}

// writeIcons copies every embedded icon into dir, replacing what an
// earlier start left there.
func writeIcons(src fs.FS, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	files, err := fs.Glob(src, "assets/icons/*.svg")
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := fs.ReadFile(src, f)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, path.Base(f)), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}
