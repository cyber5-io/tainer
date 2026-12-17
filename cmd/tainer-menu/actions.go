package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// Pod actions run through the CLI, the way the Mac menu's ActionRunner does:
// state changes arrive on the watch stream, so this only marks rows busy and
// reports failures. Failure wording matches the Mac app.

// notify posts a desktop notification; tests replace it.
var notify = postNotification

// openURL hands a link to the desktop's browser; tests replace it.
var openURL = func(u string) {
	cmd := exec.Command("xdg-open", u)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// doctorHold is how long the doctor row shows its outcome before resting.
var doctorHold = 8 * time.Second

// runAction runs `<cli> <verb> <pod> --json` (`doctor --fix --json` for
// "doctor") and returns an error worded for the notification on failure.
func runAction(ctx context.Context, cli, verb, pod string) error {
	if verb == "doctor" {
		_, err := runDoctor(ctx, cli)
		return err
	}
	if _, msg := runCLI(ctx, cli, []string{verb, pod, "--json"}, false); msg != "" {
		return errors.New(pod + ": " + msg)
	}
	return nil
}

// runDoctor runs `doctor --fix --json` and reads its report. The error is
// set when the run could not execute or found a problem.
func runDoctor(ctx context.Context, cli string) (doctorOutcome, error) {
	lines, msg := runCLI(ctx, cli, []string{"doctor", "--fix", "--json"}, true)
	if msg != "" {
		return doctorOutcome{Kind: outcomeCouldNotRun}, errors.New("Doctor couldn't run: " + msg)
	}
	doc, ok := parseDoctor(lines)
	if !ok {
		// A clean exit is a healthy run even if its document can't be read.
		return doctorOutcome{Kind: outcomeHealthy}, nil
	}
	o := doc.outcome()
	if o.Kind == outcomeFailing {
		return o, errors.New(doctorFailureBanner(o.Check, o.Detail))
	}
	return o, nil
}

func doctorFailureBanner(check, detail string) string {
	name := check
	if name == "" {
		name = "something"
	}
	if detail == "" {
		return "Doctor found a problem with " + name
	}
	return "Doctor found a problem with " + name + ": " + detail
}

// cliRun is one finished CLI run.
type cliRun struct {
	lines  []string
	stderr string
	code   int  // exit status; meaningful when ran
	ran    bool // false when the CLI could not be started or waited for
}

// execCLI runs the CLI in dir ("" for the menu's own) and collects its
// stdout lines, stderr and exit status. Output goes to unlinked temp files
// rather than pipes: a child still running when the menu quits would die
// on its next write into a pipe nobody reads.
func execCLI(ctx context.Context, cli string, args []string, dir string) cliRun {
	out, err := unlinkedTemp()
	if err != nil {
		return cliRun{}
	}
	defer out.Close()
	errOut, err := unlinkedTemp()
	if err != nil {
		return cliRun{}
	}
	defer errOut.Close()
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = out, errOut
	waitErr := cmd.Run()
	var exit *exec.ExitError
	r := cliRun{ran: true}
	switch {
	case waitErr == nil:
	case errors.As(waitErr, &exit):
		r.code = exit.ExitCode()
	default:
		return cliRun{}
	}
	if _, err := out.Seek(0, io.SeekStart); err == nil {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			r.lines = append(r.lines, sc.Text())
		}
	}
	if _, err := errOut.Seek(0, io.SeekStart); err == nil {
		b, _ := io.ReadAll(errOut)
		r.stderr = string(b)
	}
	return r
}

// unlinkedTemp is a scratch file already gone from the directory, so
// nothing is left behind however the menu exits.
func unlinkedTemp() (*os.File, error) {
	f, err := os.CreateTemp("", "tainer-menu-")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(f.Name())
	return f, nil
}

// actionTimeout bounds a user's action. Generous on purpose: an update
// pulls images and can take a while on a slow line.
const actionTimeout = time.Hour

// tookTooLong is reported when an action ran into actionTimeout.
const tookTooLong = "ran for over an hour, so the menu stopped it — Doctor has the details"

// actionContext is what a user's action runs under: not the app's context,
// so Quit leaves it alone. Quitting the menu shouldn't stop a pod halfway
// through an update; the child carries on after the menu exits (its
// output goes to files, not pipes) and the watch stream shows the result
// at the next launch. The Mac app quits the same way.
func actionContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), actionTimeout)
}

// runCLI runs the CLI and returns its stdout lines and a failure message
// ("" on success). A top-level error object is always a failure, and so is
// a non-zero exit, except a doctor run whose report accompanies exit 1.
func runCLI(ctx context.Context, cli string, args []string, isDoctor bool) ([]string, string) {
	if _, err := os.Stat(cli); err != nil {
		return nil, "tainer was not found"
	}
	r := execCLI(ctx, cli, args, "")
	lines := r.lines
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return lines, tookTooLong
	case ctx.Err() != nil:
		return lines, "" // cancelled on purpose: nothing to report
	}
	for _, line := range lines {
		var env struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(line), &env) == nil && env.Error != nil {
			if env.Error.Message == "" {
				return lines, "the command failed"
			}
			return lines, env.Error.Message
		}
	}
	if !r.ran {
		return lines, "could not run tainer"
	}
	if r.code == 0 {
		return lines, ""
	}
	if isDoctor {
		if _, ok := parseDoctor(lines); ok {
			return lines, ""
		}
	}
	if tail := strings.TrimSpace(r.stderr); tail != "" {
		if r := []rune(tail); len(r) > 200 {
			tail = string(r[len(r)-200:])
		}
		return lines, tail
	}
	return lines, fmt.Sprintf("tainer hit a snag (code %d) — Doctor has the details", r.code)
}

type doctorDoc struct {
	Checks *[]struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Detail string `json:"detail"`
	} `json:"checks"`
	Fixed   []string `json:"fixed"`
	Healthy *bool    `json:"healthy"`
}

// parseDoctor reads the report: the CLI pretty-prints it over many lines,
// so the joined output is tried first, then each line on its own.
func parseDoctor(lines []string) (doctorDoc, bool) {
	try := func(s string) (doctorDoc, bool) {
		var d doctorDoc
		if json.Unmarshal([]byte(s), &d) != nil || d.Checks == nil {
			return doctorDoc{}, false
		}
		return d, true
	}
	if d, ok := try(strings.Join(lines, "\n")); ok {
		return d, true
	}
	for _, l := range lines {
		if d, ok := try(l); ok {
			return d, true
		}
	}
	return doctorDoc{}, false
}

func (d doctorDoc) outcome() doctorOutcome {
	var failing *doctorOutcome
	for _, c := range *d.Checks {
		if c.Status == "fail" {
			failing = &doctorOutcome{Kind: outcomeFailing, Check: c.Name, Detail: c.Detail}
			break
		}
	}
	if (d.Healthy != nil && !*d.Healthy) || (d.Healthy == nil && failing != nil) {
		if failing == nil {
			return doctorOutcome{Kind: outcomeFailing}
		}
		return *failing
	}
	if len(d.Fixed) > 0 {
		return doctorOutcome{Kind: outcomeFixed, Fixed: len(d.Fixed)}
	}
	return doctorOutcome{Kind: outcomeHealthy}
}

// perform runs a row button: links open in the browser, the rest go to the
// CLI with the row busy until it returns.
func (a *app) perform(act podAction, pod string) {
	switch act {
	case actOpen:
		a.mu.Lock()
		domain := ""
		for _, p := range a.pods {
			if p.Name == pod {
				domain = p.Domain
			}
		}
		a.mu.Unlock()
		if domain != "" {
			openURL(browseURL(domain))
		}
		return
	case actManage:
		openURL(manageURL(pod))
		return
	case actUpdate:
		a.updatePods([]string{pod})
		return
	}
	a.mu.Lock()
	if a.busy[pod] {
		a.mu.Unlock()
		return
	}
	if a.busy == nil {
		a.busy = map[string]bool{}
	}
	a.busy[pod] = true
	a.mu.Unlock()
	onStateChanged()
	go func() {
		ctx, cancel := actionContext()
		defer cancel()
		err := runAction(ctx, a.cli, act.verb(), pod)
		a.mu.Lock()
		delete(a.busy, pod)
		a.mu.Unlock()
		onStateChanged()
		wakeWatch()
		if err != nil {
			notify(err.Error())
		}
	}()
}

// runDoctor runs doctor for the row: running, then its outcome for
// doctorHold, then back to rest. A run already in flight is left alone.
func (a *app) runDoctor() {
	a.mu.Lock()
	if a.doctor.Running {
		a.mu.Unlock()
		return
	}
	a.doctor = doctorRun{Running: true}
	a.doctorGen++
	gen := a.doctorGen
	a.mu.Unlock()
	onStateChanged()
	go func() {
		ctx, cancel := actionContext()
		o, err := runDoctor(ctx, a.cli)
		cancel()
		a.mu.Lock()
		a.doctor = doctorRun{Done: &o}
		a.mu.Unlock()
		onStateChanged()
		wakeWatch()
		if err != nil {
			notify(err.Error())
		}
		time.Sleep(doctorHold)
		a.mu.Lock()
		rest := a.doctorGen == gen && a.doctor.Done != nil
		if rest {
			a.doctor = doctorRun{}
		}
		a.mu.Unlock()
		if rest {
			onStateChanged()
		}
	}()
}

// postNotification is best effort: without a notification service the
// message goes to stderr.
func postNotification(body string) {
	conn, err := dbus.SessionBus()
	if err == nil {
		err = sendNotification(conn, body)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tainer-menu: "+body)
	}
}

func sendNotification(conn *dbus.Conn, body string) error {
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	return obj.Call("org.freedesktop.Notifications.Notify", 0, notificationArgs(body)...).Err
}

// markupEscaper: most notification servers read the body as markup, and a
// stderr tail can carry < or &.
var markupEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// notificationArgs are Notify's eight arguments: app name, replaces id,
// icon, title, body, actions, hints, timeout. The icon and desktop-entry
// hint let the desktop show tainer's own icon.
func notificationArgs(body string) []any {
	return []any{
		"tainer", uint32(0), "tainer-menu", "tainer", markupEscaper.Replace(body),
		[]string{}, map[string]dbus.Variant{"desktop-entry": dbus.MakeVariant(applicationID)}, int32(-1),
	}
}
