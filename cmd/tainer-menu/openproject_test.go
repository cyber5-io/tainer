package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func projectDir(t *testing.T, withManifest bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if withManifest {
		if err := os.WriteFile(filepath.Join(dir, "tainer.yaml"), []byte("version: 2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestProjectFolderTakesAFolderOrItsManifest(t *testing.T) {
	dir := projectDir(t, true)
	if got, ok := projectFolder(dir); !ok || got != dir {
		t.Fatalf("a folder is itself: %q %v", got, ok)
	}
	if got, ok := projectFolder(filepath.Join(dir, "tainer.yaml")); !ok || got != dir {
		t.Fatalf("a chosen tainer.yaml is its folder: %q %v", got, ok)
	}
	other := filepath.Join(dir, "notes.yaml")
	if err := os.WriteFile(other, []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := projectFolder(other); ok {
		t.Fatalf("any other file is nothing: %q", got)
	}
	if got, ok := projectFolder(filepath.Join(dir, "tainer.yaml.bak")); ok {
		t.Fatalf("a lookalike is nothing: %q", got)
	}
}

func TestPathFromURI(t *testing.T) {
	if got, ok := pathFromURI("file:///home/me/My%20Site"); !ok || got != "/home/me/My Site" {
		t.Fatalf("got %q %v", got, ok)
	}
	for _, uri := range []string{"https://example.com/x", "file://", "::"} {
		if got, ok := pathFromURI(uri); ok {
			t.Fatalf("%q: got %q", uri, got)
		}
	}
}

func TestPortalRequestPath(t *testing.T) {
	if got := portalRequestPath(":1.42", "tainer7"); got != "/org/freedesktop/portal/desktop/request/1_42/tainer7" {
		t.Fatalf("got %q", got)
	}
}

func TestPortalResult(t *testing.T) {
	uris := map[string]dbus.Variant{"uris": dbus.MakeVariant([]string{"file:///home/me/shop"})}
	if got, err := portalResult([]any{uint32(0), uris}); err != nil || got != "file:///home/me/shop" {
		t.Fatalf("chosen: %q %v", got, err)
	}
	if got, err := portalResult([]any{uint32(1), map[string]dbus.Variant{}}); err != nil || got != "" {
		t.Fatalf("cancelled: %q %v", got, err)
	}
	for name, body := range map[string][]any{
		"ended otherwise": {uint32(2), map[string]dbus.Variant{}},
		"no uris":         {uint32(0), map[string]dbus.Variant{}},
		"malformed":       {"x"},
	} {
		if _, err := portalResult(body); err == nil {
			t.Fatalf("%s: want an error", name)
		}
	}
}

func TestFirstErrorLine(t *testing.T) {
	notice := "couldn't update ~/.ssh/config (not writable) — tainer ssh still works; fix with: sudo chown $USER ~/.ssh/config"
	cases := []struct {
		stderr string
		stdout []string
		status int
		want   string
	}{
		{"\n  tainer: port 80 is in use\n", nil, 1, "port 80 is in use"},
		{"", []string{"starting shop...", "pod failed to start", ""}, 1, "pod failed to start"},
		{"", nil, 2, "tainer hit a snag (code 2) — Doctor has the details"},
		{notice + "\ntainer: port 443 is in use\n", nil, 1, "port 443 is in use"},
		{notice + "\nrenamed html/ to app/\nsomething broke\n", nil, 1, "something broke"},
		{"", []string{"starting shop...", "pod failed", "ignoring leftover html/ (app/ exists)"}, 1, "pod failed"},
		{notice + "\n", nil, 1, notice},
		{strings.Repeat("é", 300), nil, 1, strings.Repeat("é", 200)},
	}
	for i, c := range cases {
		if got := firstErrorLine(c.stderr, c.stdout, c.status); got != c.want {
			t.Fatalf("case %d: got %q, want %q", i, got, c.want)
		}
	}
}

func TestOpenFolderWithoutManifestIsRefusedWithoutRunning(t *testing.T) {
	r := record(t)
	cli, args := argsCLI(t, ``)
	a := &app{ctx: context.Background(), cli: cli}
	a.openProject(projectDir(t, false))
	if n := r.notes(); !reflect.DeepEqual(n, []string{"That folder isn't a tainer project yet — create one from the dashboard"}) {
		t.Fatalf("got %q", n)
	}
	if got := readArgsMaybe(args); len(got) != 0 {
		t.Fatalf("nothing runs: %q", got)
	}
}

func TestOpenProjectStartsPlainInsideTheFolder(t *testing.T) {
	r := record(t)
	dir := projectDir(t, true)
	cwd := filepath.Join(t.TempDir(), "cwd")
	cli, args := argsCLI(t, `pwd -P > `+cwd+`; echo 'shop started'`)
	a := &app{ctx: context.Background(), cli: cli}
	a.openProject(dir)
	if got := readArgs(t, args); !reflect.DeepEqual(got, []string{"start --plain"}) {
		t.Fatalf("args %q", got)
	}
	b, _ := os.ReadFile(cwd)
	want, _ := filepath.EvalSymlinks(dir)
	if strings.TrimSpace(string(b)) != want {
		t.Fatalf("ran in %q, want %q", b, want)
	}
	if n := r.notes(); !reflect.DeepEqual(n, []string{"Starting shop…"}) {
		t.Fatalf("got %q", n)
	}
}

func TestOpenProjectFailureSurfacesTheFirstErrorLine(t *testing.T) {
	r := record(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo 'starting shop...'
printf 'tainer: tainer.yaml is version 1 — run tainer migrate first\nmore detail\n' >&2; exit 1`)}
	a.openProject(projectDir(t, true))
	if n := r.notes(); !reflect.DeepEqual(n, []string{"Starting shop…", "shop: tainer.yaml is version 1 — run tainer migrate first"}) {
		t.Fatalf("got %q", n)
	}
}

func TestOpenProjectMissingCLIIsNotAnnounced(t *testing.T) {
	r := record(t)
	a := &app{ctx: context.Background(), cli: filepath.Join(t.TempDir(), "nope")}
	a.openProject(projectDir(t, true))
	if n := r.notes(); !reflect.DeepEqual(n, []string{"shop: tainer was not found"}) {
		t.Fatalf("got %q", n)
	}
}

func TestOpeningTheSameFolderTwiceRunsOnce(t *testing.T) {
	r := record(t)
	gate := filepath.Join(t.TempDir(), "go")
	cli, args := argsCLI(t, `while [ ! -e `+gate+` ]; do sleep 0.02; done`)
	a := &app{ctx: context.Background(), cli: cli}
	dir := projectDir(t, true)
	done := make(chan struct{})
	go func() { a.openProject(dir); close(done) }()
	waitFor(t, "first start", func() bool { return len(readArgsMaybe(args)) == 1 })
	a.openProject(dir)
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	<-done
	if got := readArgs(t, args); len(got) != 1 {
		t.Fatalf("one run: %q", got)
	}
	if n := r.notes(); !reflect.DeepEqual(n, []string{"Starting shop…"}) {
		t.Fatalf("a second pick says nothing more: %q", n)
	}
	a.openProject(dir)
	if got := readArgs(t, args); len(got) != 2 {
		t.Fatalf("once finished, the folder opens again: %q", got)
	}
}

type fakePicker struct {
	uri string
	err error
}

func (f fakePicker) pickFolder(context.Context) (string, error) { return f.uri, f.err }

func usePicker(t *testing.T, p folderPicker) {
	t.Helper()
	old := picker
	picker = p
	t.Cleanup(func() { picker = old })
}

func TestOpenExistingProjectFromThePicker(t *testing.T) {
	dir := projectDir(t, true)
	cases := []struct {
		name  string
		pick  fakePicker
		runs  int
		notes []string
	}{
		{"cancelled", fakePicker{}, 0, nil},
		{"picker failed", fakePicker{err: errors.New("no portal")}, 0,
			[]string{"Couldn't open the folder picker — run tainer start in your project folder"}},
		{"a folder", fakePicker{uri: "file://" + dir}, 1, []string{"Starting shop…"}},
		{"its tainer.yaml", fakePicker{uri: "file://" + dir + "/tainer.yaml"}, 1, []string{"Starting shop…"}},
		{"another file", fakePicker{uri: "file://" + dir + "/notes.yaml"}, 0,
			[]string{"That folder isn't a tainer project yet — create one from the dashboard"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := record(t)
			usePicker(t, c.pick)
			cli, args := argsCLI(t, `echo ok`)
			a := &app{ctx: context.Background(), cli: cli}
			a.openExistingProject()
			if got := readArgsMaybe(args); len(got) != c.runs {
				t.Fatalf("runs %q", got)
			}
			n := r.notes()
			sort.Strings(n)
			if !reflect.DeepEqual(n, c.notes) {
				t.Fatalf("notes %q, want %q", n, c.notes)
			}
		})
	}
}

func TestOpenProjectRowLabel(t *testing.T) {
	if openProjectItem != "Open Existing Project…" {
		t.Fatalf("got %q", openProjectItem)
	}
}

type blockingPicker struct {
	calls   chan struct{}
	release chan struct{}
}

func (b blockingPicker) pickFolder(context.Context) (string, error) {
	b.calls <- struct{}{}
	<-b.release
	return "", nil
}

func TestOnePickerAtATime(t *testing.T) {
	record(t)
	p := blockingPicker{calls: make(chan struct{}, 4), release: make(chan struct{})}
	usePicker(t, p)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo ok`)}
	done := make(chan struct{})
	go func() { a.openExistingProject(); close(done) }()
	<-p.calls
	second := make(chan struct{})
	go func() { a.openExistingProject(); close(second) }()
	time.Sleep(50 * time.Millisecond)
	extra := len(p.calls)
	close(p.release)
	<-done
	<-second
	if extra != 0 {
		t.Fatalf("a click while the picker is open opens no second one, got %d more", extra)
	}
	for len(p.calls) > 0 {
		<-p.calls
	}
	a.openExistingProject()
	if n := len(p.calls); n != 1 {
		t.Fatalf("once closed, the picker opens again, got %d", n)
	}
}
