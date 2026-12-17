package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// argsCLI is a fake CLI that records its arguments to a file and then runs body.
func argsCLI(t *testing.T, body string) (cli, argsFile string) {
	t.Helper()
	argsFile = filepath.Join(t.TempDir(), "args")
	return fakeCLI(t, `echo "$@" >> `+argsFile+"\n"+body), argsFile
}

func readArgs(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestRunActionSpawnsVerbPodJSON(t *testing.T) {
	for _, verb := range []string{"start", "stop", "restart"} {
		cli, args := argsCLI(t, `echo '{"v":1,"name":"blog"}'`)
		if err := runAction(context.Background(), cli, verb, "blog"); err != nil {
			t.Fatalf("%s: %v", verb, err)
		}
		if got := readArgs(t, args); len(got) != 1 || got[0] != verb+" blog --json" {
			t.Fatalf("%s: args %q", verb, got)
		}
	}
}

func TestRunActionDoctorIsDoctorFix(t *testing.T) {
	cli, args := argsCLI(t, `echo '{"checks":[{"name":"dns","status":"ok"}],"healthy":true}'`)
	if err := runAction(context.Background(), cli, "doctor", ""); err != nil {
		t.Fatal(err)
	}
	if got := readArgs(t, args); got[0] != "doctor --fix --json" {
		t.Fatalf("args %q", got)
	}
}

func TestRunActionFailureNamesThePod(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"error envelope", `echo '{"v":1,"error":{"code":"port-busy","message":"port 80 is taken"}}'; exit 1`, "blog: port 80 is taken"},
		{"envelope without a message", `echo '{"v":1,"error":{"code":"x"}}'; exit 1`, "blog: the command failed"},
		{"envelope on a clean exit", `echo '{"v":1,"error":{"code":"x","message":"nope"}}'`, "blog: nope"},
		{"stderr tail", `echo 'disk full' >&2; exit 1`, "blog: disk full"},
		{"silent non-zero exit", `exit 3`, "blog: tainer hit a snag (code 3) — Doctor has the details"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := runAction(context.Background(), fakeCLI(t, c.body), "start", "blog")
			if err == nil || err.Error() != c.want {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestRunActionStderrTailIsCapped(t *testing.T) {
	err := runAction(context.Background(), fakeCLI(t, `printf 'x%.0s' $(seq 1 500) >&2; exit 1`), "start", "blog")
	if err == nil || err.Error() != "blog: "+strings.Repeat("x", 200) {
		t.Fatalf("got %v", err)
	}
}

func TestRunActionMissingCLI(t *testing.T) {
	err := runAction(context.Background(), filepath.Join(t.TempDir(), "nope"), "start", "blog")
	if err == nil || err.Error() != "blog: tainer was not found" {
		t.Fatalf("got %v", err)
	}
}

func TestRunDoctorOutcomes(t *testing.T) {
	cases := []struct {
		name string
		body string
		want doctorOutcome
		err  string
	}{
		{"healthy", `echo '{"checks":[{"name":"dns","status":"ok"}],"healthy":true}'`,
			doctorOutcome{Kind: outcomeHealthy}, ""},
		{"fixed, pretty-printed", "printf '{\\n  \"checks\": [],\\n  \"fixed\": [\"dns\", \"router\"],\\n  \"healthy\": true\\n}\\n'",
			doctorOutcome{Kind: outcomeFixed, Fixed: 2}, ""},
		{"failing report exits 1", `echo '{"checks":[{"name":"ok","status":"ok"},{"name":"dns","status":"fail","detail":"no answer"}],"healthy":false}'; exit 1`,
			doctorOutcome{Kind: outcomeFailing, Check: "dns", Detail: "no answer"}, "Doctor found a problem with dns: no answer"},
		{"failing without healthy field", `echo '{"checks":[{"name":"dns","status":"fail"}]}'; exit 1`,
			doctorOutcome{Kind: outcomeFailing, Check: "dns"}, "Doctor found a problem with dns"},
		{"unhealthy with no failing check", `echo '{"checks":[],"healthy":false}'; exit 1`,
			doctorOutcome{Kind: outcomeFailing}, "Doctor found a problem with something"},
		{"clean exit, unreadable report", `echo 'hello'`,
			doctorOutcome{Kind: outcomeHealthy}, ""},
		{"error envelope", `echo '{"v":1,"error":{"code":"stack-unreachable","message":"tainer is not running"}}'; exit 1`,
			doctorOutcome{Kind: outcomeCouldNotRun}, "Doctor couldn't run: tainer is not running"},
		{"non-zero exit without a report", `echo 'boom' >&2; exit 2`,
			doctorOutcome{Kind: outcomeCouldNotRun}, "Doctor couldn't run: boom"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := runDoctor(context.Background(), fakeCLI(t, c.body))
			if got != c.want {
				t.Fatalf("outcome %+v, want %+v", got, c.want)
			}
			if (err == nil) != (c.err == "") || (err != nil && err.Error() != c.err) {
				t.Fatalf("err %v, want %q", err, c.err)
			}
		})
	}
}

// recorder swaps the notification and change hooks for the test's duration.
type recorder struct {
	mu      sync.Mutex
	posted  []string
	changes int
}

func record(t *testing.T) *recorder {
	t.Helper()
	r := &recorder{}
	oldN, oldC := notify, onStateChanged
	notify = func(body string) { r.mu.Lock(); r.posted = append(r.posted, body); r.mu.Unlock() }
	onStateChanged = func() { r.mu.Lock(); r.changes++; r.mu.Unlock() }
	t.Cleanup(func() { notify, onStateChanged = oldN, oldC })
	return r
}

func (r *recorder) notes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.posted...)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPerformMarksTheRowBusyAndIgnoresRepeats(t *testing.T) {
	r := record(t)
	gate := filepath.Join(t.TempDir(), "go")
	cli, args := argsCLI(t, `while [ ! -e `+gate+` ]; do sleep 0.02; done`)
	a := &app{ctx: context.Background(), cli: cli}
	a.perform(actStop, "blog")
	waitFor(t, "busy row", func() bool { return a.snapshot().Busy["blog"] })
	a.perform(actStop, "blog")
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "row to settle", func() bool { return !a.snapshot().Busy["blog"] })
	if got := readArgs(t, args); len(got) != 1 || got[0] != "stop blog --json" {
		t.Fatalf("a busy pod takes no second action: %q", got)
	}
	if n := r.notes(); len(n) != 0 {
		t.Fatalf("success posts nothing: %q", n)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.changes < 2 {
		t.Fatalf("the window must redraw on busy and on settle, got %d changes", r.changes)
	}
}

func TestPerformPostsTheFailure(t *testing.T) {
	r := record(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '{"v":1,"error":{"code":"x","message":"port 80 is taken"}}'; exit 1`)}
	a.perform(actStart, "blog")
	waitFor(t, "notification", func() bool { return len(r.notes()) == 1 })
	if got := r.notes()[0]; got != "blog: port 80 is taken" {
		t.Fatalf("got %q", got)
	}
}

func TestPerformOpensLinksWithoutTheCLI(t *testing.T) {
	record(t)
	var mu sync.Mutex
	var opened []string
	old := openURL
	openURL = func(u string) { mu.Lock(); opened = append(opened, u); mu.Unlock() }
	t.Cleanup(func() { openURL = old })
	cli, args := argsCLI(t, ``)
	a := &app{ctx: context.Background(), cli: cli, pods: []podInfo{{Name: "blog", Domain: "blog.tainer.me"}}}
	a.perform(actOpen, "blog")
	a.perform(actManage, "blog")
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"https://blog.tainer.me", "https://my.tainer.me/pods/blog"}; strings.Join(opened, " ") != strings.Join(want, " ") {
		t.Fatalf("opened %q", opened)
	}
	if _, err := os.Stat(args); err == nil {
		t.Fatal("links must not spawn the CLI")
	}
}

func TestDoctorRowRunsThenShowsItsOutcomeThenRests(t *testing.T) {
	r := record(t)
	old := doctorHold
	doctorHold = 100 * time.Millisecond
	t.Cleanup(func() { doctorHold = old })
	gate := filepath.Join(t.TempDir(), "go")
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `while [ ! -e `+gate+` ]; do sleep 0.02; done
echo '{"checks":[{"name":"dns","status":"fail","detail":"no answer"}],"healthy":false}'; exit 1`)}
	a.runDoctor()
	waitFor(t, "running row", func() bool { return a.snapshot().Doctor.Running })
	a.runDoctor()
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "outcome", func() bool { return a.snapshot().Doctor.Done != nil })
	if d := a.snapshot().Doctor; d.Running || d.Done.Kind != outcomeFailing || d.Done.Check != "dns" {
		t.Fatalf("got %+v", d)
	}
	waitFor(t, "row to rest", func() bool { d := a.snapshot().Doctor; return !d.Running && d.Done == nil })
	if n := r.notes(); len(n) != 1 || n[0] != "Doctor found a problem with dns: no answer" {
		t.Fatalf("one banner per run: %q", n)
	}
}

func TestRunActionCancelledRunIsSilent(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cli := fakeCLI(t, `sleep 5`)
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	if err := runAction(ctx, cli, "start", "blog"); err != nil {
		t.Fatalf("a run cut short by quitting is not a failure to report, got %v", err)
	}
}

func TestRunActionSurvivesAnOversizedLine(t *testing.T) {
	// 2 MiB on one line overflows the scanner; the rest must still drain so Wait returns.
	cli := fakeCLI(t, `head -c 2097152 /dev/zero | tr '\0' 'x'; echo; head -c 1048576 /dev/zero | tr '\0' 'y'; echo
echo '{"v":1,"error":{"code":"x","message":"late"}}'; exit 1`)
	done := make(chan error, 1)
	go func() { done <- runAction(context.Background(), cli, "start", "blog") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the exit status still counts")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runAction hung on a full pipe")
	}
}

func TestRunActionStderrTailIsRuneSafe(t *testing.T) {
	err := runAction(context.Background(), fakeCLI(t, `printf 'é%.0s' $(seq 1 300) >&2; exit 1`), "start", "blog")
	if err == nil || err.Error() != "blog: "+strings.Repeat("é", 200) {
		t.Fatalf("got %q", err)
	}
}

// readArgsMaybe is readArgs for a file that may not exist yet.
func readArgsMaybe(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil || len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// Quitting the menu must not cut a user's action short: an update stopped
// halfway leaves the pod down until the next launch.
func TestQuitLeavesARunningActionToFinish(t *testing.T) {
	record(t)
	dir := t.TempDir()
	gate, finished := filepath.Join(dir, "go"), filepath.Join(dir, "finished")
	for len(wake) > 0 {
		<-wake
	}
	ctx, quit := context.WithCancel(context.Background())
	a := &app{ctx: ctx, cli: fakeCLI(t, `while [ ! -e `+gate+` ]; do sleep 0.02; done
touch `+finished)}
	a.perform(actStart, "blog")
	waitFor(t, "row busy", func() bool { return a.snapshot().Busy["blog"] })
	quit()
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "action to finish", func() bool { return len(wake) == 1 })
	<-wake
	if _, err := os.Stat(finished); err != nil {
		t.Fatal("quitting killed the action before it finished")
	}
}

// A child that outlives the menu must not die writing its next line into
// a pipe nobody reads any more.
func TestCLIOutputDoesNotGoThroughAPipe(t *testing.T) {
	r := execCLI(context.Background(), fakeCLI(t, `if [ -p /dev/stdout ]; then echo pipe; else echo file; fi
if [ -p /dev/stderr ]; then echo pipe >&2; else echo file >&2; fi`), nil, "")
	if !r.ran || strings.Join(r.lines, " ") != "file" || strings.TrimSpace(r.stderr) != "file" {
		t.Fatalf("stdout %q stderr %q", r.lines, r.stderr)
	}
}

func TestAnActionWakesTheWatch(t *testing.T) {
	record(t)
	for len(wake) > 0 {
		<-wake
	}
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '{"v":1}'`)}
	a.perform(actStart, "blog")
	waitFor(t, "action to finish", func() bool { return !a.snapshot().Busy["blog"] })
	waitFor(t, "watch woken", func() bool { return len(wake) == 1 })
	<-wake
}

func TestNotificationArgs(t *testing.T) {
	args := notificationArgs("blog: <b>disk</b> & more")
	if len(args) != 8 {
		t.Fatalf("Notify takes 8 arguments, got %d", len(args))
	}
	if args[0] != "tainer" || args[2] != "tainer-menu" || args[3] != "tainer" {
		t.Errorf("app name/icon/title: %q %q %q", args[0], args[2], args[3])
	}
	if args[4] != "blog: &lt;b&gt;disk&lt;/b&gt; &amp; more" {
		t.Errorf("body not escaped: %q", args[4])
	}
	hints, _ := args[6].(map[string]dbus.Variant)
	if v, ok := hints["desktop-entry"]; !ok || v.Value() != applicationID {
		t.Errorf("desktop-entry hint: %v", hints)
	}
}

func TestRunActionThatRunsTooLongSaysSo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := runAction(ctx, fakeCLI(t, `sleep 5`), "start", "blog")
	if err == nil || err.Error() != "blog: "+tookTooLong {
		t.Fatalf("got %v", err)
	}
}
