package main

import (
	"bufio"
	"bytes"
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
// stdout lines, stderr and exit status.
func execCLI(ctx context.Context, cli string, args []string, dir string) cliRun {
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return cliRun{}
	}
	if err := cmd.Start(); err != nil {
		return cliRun{}
	}
	var lines []string
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	// A line past the scanner's limit stops it; drain the rest so the child
	// never blocks on a full pipe.
	_, _ = io.Copy(io.Discard, out)
	waitErr := cmd.Wait()
	r := cliRun{lines: lines, stderr: stderr.String(), ran: true}
	var exit *exec.ExitError
	switch {
	case waitErr == nil:
	case errors.As(waitErr, &exit):
		r.code = exit.ExitCode()
	default:
		r.ran = false
	}
	return r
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
	if ctx.Err() != nil {
		return lines, "" // cut short by quitting: nothing to report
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
		err := runAction(a.ctx, a.cli, act.verb(), pod)
		a.mu.Lock()
		delete(a.busy, pod)
		a.mu.Unlock()
		onStateChanged()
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
		o, err := runDoctor(a.ctx, a.cli)
		a.mu.Lock()
		a.doctor = doctorRun{Done: &o}
		a.mu.Unlock()
		onStateChanged()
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
		obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
		err = obj.Call("org.freedesktop.Notifications.Notify", 0,
			"tainer", uint32(0), "", "Tainer", body, []string{}, map[string]dbus.Variant{}, int32(-1)).Err
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tainer-menu: "+body)
	}
}
