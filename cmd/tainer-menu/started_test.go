package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The CLI starts the menu only until the menu has run once; the menu
// leaves that stamp the moment it starts.
func TestStartupStampsTheFirstRun(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	markStarted()
	if _, err := os.Stat(filepath.Join(cfg, "tainer", "menu-started")); err != nil {
		t.Fatalf("no first-run stamp after startup: %v", err)
	}
}
