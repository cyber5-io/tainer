package main

import (
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
)

// The window's icons ship inside the binary and are laid out at startup
// in a private directory GTK's icon theme searches (window_linux.go adds
// it). Drawn by scripts/menu-icons.py.
//
//go:embed assets/icons/*.svg
var iconFiles embed.FS

// iconDir is where the icons go: the session's runtime directory, or a
// per-user temp directory when there is none.
func iconDir(runtimeDir, tmp string, uid int) string {
	if runtimeDir != "" {
		return filepath.Join(runtimeDir, "tainer-menu", "icons")
	}
	return filepath.Join(tmp, "tainer-menu-"+strconv.Itoa(uid), "icons")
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
