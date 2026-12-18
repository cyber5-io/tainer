package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cyber5-io/tainer/pkg/tainer/tui"
)

type folderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type foldersDoc struct {
	Path    string        `json:"path"`
	Folders []folderEntry `json:"folders"`
}

// cmdFolders lists the folders inside a folder, for pickers:
//
//	tainer folders <path> [--json|--plain]
//
// Immediate subfolders only, dot-folders skipped, sorted by name; links to
// folders count as folders. Plain mode prints one name per line.
func cmdFolders(args []string) {
	oflags, rest := tui.ParseOutputFlags(args)
	mode := resolveMode(oflags, false)
	if len(rest) == 0 {
		must(withCode("folder-required", errors.New("Which folder? Try `tainer folders <path>`.")))
	}
	if len(rest) > 1 {
		must(withCode("invalid-arguments", errors.New("folders takes one folder at a time.")))
	}
	doc, err := listFolders(rest[0])
	must(err)
	if mode == tui.ModeJSON {
		jsonDoc(doc)
		return
	}
	for _, f := range doc.Folders {
		fmt.Println(f.Name)
	}
}

func listFolders(path string) (foldersDoc, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return foldersDoc{}, withCode("not-a-folder", err)
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		return foldersDoc{}, withCode("not-a-folder", fmt.Errorf("%s isn't a folder that exists.", abs))
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return foldersDoc{}, withCode("folder-unreadable", fmt.Errorf("tainer can't look inside %s: it isn't readable by you.", abs))
	}
	doc := foldersDoc{Path: abs, Folders: []folderEntry{}}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(abs, e.Name())
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			doc.Folders = append(doc.Folders, folderEntry{Name: e.Name(), Path: p})
		}
	}
	return doc, nil
}
