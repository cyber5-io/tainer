package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

// Open Existing Project, after the Mac menu's OpenProjectPanel and
// ActionRunner.openProject: pick a project folder through the desktop
// portal, then `tainer start --plain` inside it, the way a user starts a
// project from its folder. The popup has closed by then (the picker took
// focus), so the start is announced up front and only a failure is
// reported after that; the pod itself arrives on the watch stream.

const (
	openProjectItem  = "Open Existing Project…"
	notAProject      = "That folder isn't a tainer project yet — create one from the dashboard"
	pickerTitle      = "Choose a project folder"
	pickerFailed     = "Couldn't open the folder picker — run tainer start in your project folder"
	manifestName     = "tainer.yaml"
	portalRequestDir = "/org/freedesktop/portal/desktop/request/"
)

// startNoticePrefixes are lines a start prints on success too; never the
// reason it failed.
var startNoticePrefixes = []string{
	"couldn't update ~/.ssh/config",
	"renamed html/ to app/",
	"ignoring leftover html/",
}

// folderPicker asks the user for a folder and returns its URI, "" when
// they cancel.
type folderPicker interface {
	pickFolder(ctx context.Context) (string, error)
}

var picker folderPicker = portalPicker{}

// openExistingProject asks for a project folder, then starts it from there.
// One picker at a time, as the Mac's modal panel allows.
func (a *app) openExistingProject() {
	a.mu.Lock()
	if a.picking {
		a.mu.Unlock()
		return
	}
	a.picking = true
	a.mu.Unlock()
	uri, err := picker.pickFolder(a.ctx)
	a.mu.Lock()
	a.picking = false
	a.mu.Unlock()
	if err != nil {
		if a.ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "tainer-menu: folder picker:", err)
			notify(pickerFailed)
		}
		return
	}
	if uri == "" {
		return
	}
	path, ok := pathFromURI(uri)
	if !ok {
		notify(notAProject)
		return
	}
	folder, ok := projectFolder(path)
	if !ok {
		notify(notAProject)
		return
	}
	a.openProject(folder)
}

// projectFolder: a folder is itself, a chosen tainer.yaml is the folder
// that holds it, anything else is nothing.
func projectFolder(path string) (string, bool) {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return path, true
	}
	if filepath.Base(path) == manifestName {
		return filepath.Dir(path), true
	}
	return "", false
}

// pathFromURI turns the portal's file:// URI into a path.
func pathFromURI(uri string) (string, bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Path == "" {
		return "", false
	}
	return u.Path, true
}

// openProject runs `start --plain` inside folder. A folder without
// tainer.yaml is refused here rather than initialised.
func (a *app) openProject(folder string) {
	label := filepath.Base(folder)
	if _, err := os.Stat(filepath.Join(folder, manifestName)); err != nil {
		notify(notAProject)
		return
	}
	a.mu.Lock()
	if a.openingFolders[folder] {
		a.mu.Unlock()
		return
	}
	if a.openingFolders == nil {
		a.openingFolders = map[string]bool{}
	}
	a.openingFolders[folder] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.openingFolders, folder)
		a.mu.Unlock()
	}()
	if _, err := os.Stat(a.cli); err != nil {
		notify(label + ": tainer was not found")
		return
	}
	notify("Starting " + label + "…")
	ctx, cancel := actionContext()
	defer cancel()
	r := execCLI(ctx, a.cli, []string{"start", "--plain"}, folder)
	wakeWatch()
	switch {
	case ctx.Err() != nil:
		notify(label + ": " + tookTooLong)
	case !r.ran:
		notify(label + ": could not run tainer")
	case r.code != 0:
		notify(label + ": " + firstErrorLine(r.stderr, r.lines, r.code))
	}
}

// firstErrorLine is what a failed plain-text run said: the CLI's own error
// line ("tainer: <message>", prefix removed), else the first stderr line
// that isn't a known notice, else the last stdout line that isn't one,
// else the first stderr line, else the exit status.
func firstErrorLine(stderr string, stdout []string, status int) string {
	nonEmpty := func(lines []string) []string {
		var out []string
		for _, l := range lines {
			if l = strings.TrimSpace(l); l != "" {
				out = append(out, l)
			}
		}
		return out
	}
	errLines := nonEmpty(strings.Split(stderr, "\n"))
	outLines := nonEmpty(stdout)
	isNotice := func(line string) bool {
		for _, p := range startNoticePrefixes {
			if strings.HasPrefix(line, p) {
				return true
			}
		}
		return false
	}
	pick := ""
	for _, l := range errLines {
		if strings.HasPrefix(l, "tainer: ") {
			pick = strings.TrimPrefix(l, "tainer: ")
			break
		}
	}
	if pick == "" {
		for _, l := range errLines {
			if !isNotice(l) {
				pick = l
				break
			}
		}
	}
	if pick == "" {
		for i := len(outLines) - 1; i >= 0; i-- {
			if !isNotice(outLines[i]) {
				pick = outLines[i]
				break
			}
		}
	}
	switch {
	case pick != "":
	case len(errLines) > 0:
		pick = errLines[0]
	case len(outLines) > 0:
		pick = outLines[len(outLines)-1]
	default:
		return fmt.Sprintf("tainer hit a snag (code %d) — Doctor has the details", status)
	}
	if r := []rune(pick); len(r) > 200 {
		pick = string(r[:200])
	}
	return pick
}

// portalPicker is org.freedesktop.portal.FileChooser in directory mode.
type portalPicker struct{}

func (portalPicker) pickFolder(ctx context.Context) (string, error) {
	// A connection of its own: godbus delivers every signal on a connection
	// to every listener on it, so the portal's reply on the shared session
	// bus would also reach the tray's watcher loop. Keeping the picker apart
	// means neither side ever sees the other's traffic.
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	names := conn.Names()
	if len(names) == 0 {
		return "", errors.New("no session bus name")
	}
	token := fmt.Sprintf("tainer%d", rand.Uint32())
	want := dbus.ObjectPath(portalRequestPath(names[0], token))
	// Subscribe before the call, so a quick answer isn't missed.
	match := []dbus.MatchOption{
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
		dbus.WithMatchMember("Response"),
	}
	if err := conn.AddMatchSignal(match...); err != nil {
		return "", err
	}
	defer func() { _ = conn.RemoveMatchSignal(match...) }()
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)

	options := map[string]dbus.Variant{
		"handle_token": dbus.MakeVariant(token),
		"directory":    dbus.MakeVariant(true),
		"accept_label": dbus.MakeVariant("Open"),
	}
	var handle dbus.ObjectPath
	obj := conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop")
	if err := obj.CallWithContext(ctx, "org.freedesktop.portal.FileChooser.OpenFile", 0, "", pickerTitle, options).Store(&handle); err != nil {
		return "", err
	}
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case sig := <-signals:
			// Older portals answer on the returned handle instead.
			if sig.Name != "org.freedesktop.portal.Request.Response" || (sig.Path != want && sig.Path != handle) {
				continue
			}
			return portalResult(sig.Body)
		}
	}
}

// portalRequestPath is where the portal answers a request with this token.
func portalRequestPath(sender, token string) string {
	return portalRequestDir + strings.ReplaceAll(strings.TrimPrefix(sender, ":"), ".", "_") + "/" + token
}

// portalResult reads a Response signal: the chosen URI, "" when the user
// cancelled, an error otherwise.
func portalResult(body []any) (string, error) {
	if len(body) < 2 {
		return "", errors.New("malformed portal response")
	}
	code, ok := body[0].(uint32)
	results, ok2 := body[1].(map[string]dbus.Variant)
	if !ok || !ok2 {
		return "", errors.New("malformed portal response")
	}
	switch code {
	case 0:
		var uris []string
		if v, ok := results["uris"]; ok {
			uris, _ = v.Value().([]string)
		}
		if len(uris) == 0 {
			return "", errors.New("the portal chose nothing")
		}
		return uris[0], nil
	case 1:
		return "", nil
	}
	return "", fmt.Errorf("the portal ended the request (%d)", code)
}
