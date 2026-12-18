package main

import (
	"errors"
	"fmt"

	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/tui"
)

// settingsView is the settings document's body. defaultDir is the effective
// value, fallbacks already applied, so callers never compute them.
type settingsView struct {
	DefaultDir string `json:"defaultDir"`
}

// cmdSettings shows or changes host-wide preferences:
//
//	tainer settings                          where new pods live
//	tainer settings set default-dir <path>   change it
//
// Flags: --json, --plain, --no-color.
func cmdSettings(args []string) {
	oflags, rest := tui.ParseOutputFlags(args)
	mode := resolveMode(oflags, false)

	switch {
	case len(rest) == 0:
	case rest[0] == "set":
		must(settingsSet(rest[1:]))
	default:
		must(withCode("invalid-arguments", fmt.Errorf("settings doesn't know %q. Try `tainer settings` or `tainer settings set default-dir <path>`.", rest[0])))
	}

	dir := config.DefaultDirOrHome()
	switch {
	case mode == tui.ModeJSON:
		jsonDoc(struct {
			Settings settingsView `json:"settings"`
		}{settingsView{DefaultDir: dir}})
	case len(rest) > 0:
		fmt.Printf("Done. New pods will live in %s\n", dir)
	default:
		fmt.Printf("New pods live in %s\n", dir)
	}
}

func settingsSet(args []string) error {
	if len(args) == 0 {
		return withCode("invalid-arguments", errors.New("Say which setting to change: `tainer settings set default-dir <path>`."))
	}
	if args[0] != "default-dir" {
		return withCode("unknown-setting", fmt.Errorf("There's no setting called %q. The one you can change is default-dir.", args[0]))
	}
	if len(args) != 2 {
		return withCode("invalid-arguments", errors.New("Give default-dir one folder: `tainer settings set default-dir <path>`."))
	}
	if err := config.SetDefaultDir(args[1]); err != nil {
		var unsafe *config.UnsafeFolderError
		if errors.As(err, &unsafe) {
			return withCode(unsafe.Code, err)
		}
		return withCode("invalid-folder", err)
	}
	return nil
}
