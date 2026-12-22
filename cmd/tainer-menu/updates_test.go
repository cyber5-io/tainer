package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const checkDoc = `{"checkedAt":"2026-12-16T10:00:00Z","tainer":{"installed":"1.6.8","available":"1.7.0","updateAvailable":true,"notes":"Faster starts."},"menu":{"installed":"","available":"1.7.0","updateAvailable":true},"pods":[{"name":"blog","updateAvailable":true,"parts":"web"},{"name":"shop","updateAvailable":false,"parts":"db"}]}`

func TestParseUpdateCheckKeepsOnlyWhatHasAnUpdate(t *testing.T) {
	doc, ok := parseUpdateCheck([]string{checkDoc})
	if !ok {
		t.Fatal("not parsed")
	}
	if doc.Tainer == nil || doc.Tainer.Available != "1.7.0" || !doc.Tainer.UpdateAvailable {
		t.Fatalf("tainer %+v", doc.Tainer)
	}
	if !reflect.DeepEqual(doc.Pods, map[string]string{"blog": "web"}) {
		t.Fatalf("pods %+v", doc.Pods)
	}
	if doc.ReleaseUnavailable {
		t.Fatal("release was reachable")
	}
	pretty := strings.Split("{\n  \"pods\": [],\n  \"releaseCheck\": \"unavailable\"\n}", "\n")
	if doc, ok := parseUpdateCheck(pretty); !ok || !doc.ReleaseUnavailable || doc.Tainer != nil {
		t.Fatalf("pretty, unavailable: %+v %v", doc, ok)
	}
}

func TestParseUpdateCheckRejectsWhatIsNotACheck(t *testing.T) {
	for name, lines := range map[string][]string{
		"no output":      nil,
		"error envelope": {`{"v":1,"error":{"code":"x","message":"nope"}}`},
		"no check keys":  {`{"v":1}`},
		"malformed":      {`{"pods":[`},
	} {
		if doc, ok := parseUpdateCheck(lines); ok {
			t.Fatalf("%s: parsed as %+v", name, doc)
		}
	}
}

func shortHolds(t *testing.T) {
	t.Helper()
	old := updateOutcomeHold
	updateOutcomeHold = 100 * time.Millisecond
	t.Cleanup(func() { updateOutcomeHold = old })
}

func TestCheckNowUpToDateShowsThenRests(t *testing.T) {
	record(t)
	shortHolds(t)
	cli, args := argsCLI(t, `echo '{"checkedAt":"x","pods":[]}'`)
	a := &app{ctx: context.Background(), cli: cli}
	t.Cleanup(a.bg.Wait)
	a.checkNow()
	if got := readArgs(t, args); len(got) != 1 || got[0] != "update --check --json" {
		t.Fatalf("args %q", got)
	}
	if s := a.snapshot(); s.Checking || s.CheckOutcome != checkUpToDate {
		t.Fatalf("got %+v", s)
	}
	waitFor(t, "row to rest", func() bool { return a.snapshot().CheckOutcome == checkNone })
}

func TestCheckNowFoundUpdatesShowAsRowsNotAnOutcome(t *testing.T) {
	record(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '`+checkDoc+`'`)}
	t.Cleanup(a.bg.Wait)
	a.checkNow()
	s := a.snapshot()
	if s.CheckOutcome != checkNone || s.TainerUpdate != "1.7.0" || !reflect.DeepEqual(s.PodUpdates, map[string]string{"blog": "web"}) {
		t.Fatalf("got %+v", s)
	}
}

func TestCheckNowFailureKeepsThePreviousAnswerSilently(t *testing.T) {
	r := record(t)
	shortHolds(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '`+checkDoc+`'`)}
	t.Cleanup(a.bg.Wait)
	a.checkNow()
	a.cli = fakeCLI(t, `echo 'boom' >&2; exit 1`)
	a.checkNow()
	s := a.snapshot()
	if s.CheckOutcome != checkCouldNot || s.TainerUpdate != "1.7.0" || len(s.PodUpdates) != 1 {
		t.Fatalf("got %+v", s)
	}
	if n := r.notes(); len(n) != 0 {
		t.Fatalf("a failed check is silent: %q", n)
	}
	a.cli = fakeCLI(t, `echo '{"pods":[],"releaseCheck":"unavailable"}'`)
	a.checkNow()
	if s := a.snapshot(); s.CheckOutcome != checkCouldNot {
		t.Fatalf("an unreachable release could not check: %+v", s)
	}
}

func TestTainerWithoutAnUpdateIsNoNote(t *testing.T) {
	record(t)
	shortHolds(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '{"tainer":{"installed":"1.7.0","available":"1.7.0","updateAvailable":false},"pods":[]}'`)}
	t.Cleanup(a.bg.Wait)
	a.checkNow()
	if s := a.snapshot(); s.TainerUpdate != "" || s.CheckOutcome != checkUpToDate {
		t.Fatalf("got %+v", s)
	}
}

func TestCheckWhileOneRunsQueuesExactlyOneMore(t *testing.T) {
	record(t)
	gate := filepath.Join(t.TempDir(), "go")
	cli, args := argsCLI(t, `while [ ! -e `+gate+` ]; do sleep 0.02; done
echo '{"pods":[]}'`)
	a := &app{ctx: context.Background(), cli: cli}
	t.Cleanup(a.bg.Wait)
	done := make(chan struct{})
	go func() { a.checkUpdates(); close(done) }()
	waitFor(t, "first check", func() bool { return a.snapshot().Checking })
	a.checkUpdates()
	a.checkUpdates()
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	<-done
	if got := readArgs(t, args); len(got) != 2 {
		t.Fatalf("one run plus one queued re-check, got %q", got)
	}
	if a.snapshot().Checking {
		t.Fatal("checking must clear")
	}
}

func TestUpdateLoopWaitsThenChecksOnItsInterval(t *testing.T) {
	record(t)
	oldD, oldI := updateLaunchDelay, updateInterval
	updateLaunchDelay, updateInterval = 80*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { updateLaunchDelay, updateInterval = oldD, oldI })
	cli, args := argsCLI(t, `echo '{"pods":[]}'`)
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{ctx: ctx, cli: cli}
	t.Cleanup(a.bg.Wait)
	done := make(chan struct{})
	go func() { a.runUpdateLoop(ctx); close(done) }()
	time.Sleep(30 * time.Millisecond)
	if got := readArgsMaybe(args); len(got) != 0 {
		t.Fatalf("nothing before the launch delay: %q", got)
	}
	waitFor(t, "a few checks", func() bool { return len(readArgsMaybe(args)) >= 3 })
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the loop must stop when the app quits")
	}
}

func TestUpdatePodRunsUpdateThenChecksAgain(t *testing.T) {
	r := record(t)
	cli, args := argsCLI(t, `case "$1 $2" in "update --check") echo '{"pods":[]}';; *) echo '{"v":1}';; esac`)
	a := &app{ctx: context.Background(), cli: cli, pods: []podInfo{{Name: "blog"}}}
	t.Cleanup(a.bg.Wait)
	a.updatePods([]string{"blog"})
	waitFor(t, "re-check", func() bool { return len(readArgsMaybe(args)) == 2 })
	if got := readArgs(t, args); got[0] != "update blog --json" || got[1] != "update --check --json" {
		t.Fatalf("args %q", got)
	}
	waitFor(t, "row to settle", func() bool { return !a.snapshot().Busy["blog"] && !a.snapshot().Checking })
	if n := r.notes(); len(n) != 0 {
		t.Fatalf("success posts nothing: %q", n)
	}
}

func TestUpdateOneFailureAndBusyGuard(t *testing.T) {
	r := record(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '{"v":1,"error":{"code":"x","message":"pull failed"}}'; exit 1`)}
	t.Cleanup(a.bg.Wait)
	if a.updateOne("blog") {
		t.Fatal("a failed update did not succeed")
	}
	if n := r.notes(); len(n) != 1 || n[0] != "blog: pull failed" {
		t.Fatalf("got %q", n)
	}
	a.busy = map[string]bool{"shop": true}
	if a.updateOne("shop") {
		t.Fatal("a busy pod takes no update")
	}
}

func TestUpdateOneReservedNameGoesByItsFolder(t *testing.T) {
	r := record(t)
	cli, args := argsCLI(t, `echo '{"v":1}'`)
	a := &app{ctx: context.Background(), cli: cli, listed: []listedProject{{Name: "core", Path: "/home/me/core"}}}
	t.Cleanup(a.bg.Wait)
	if !a.updateOne("core") {
		t.Fatal("update by path should succeed")
	}
	if got := readArgs(t, args); got[0] != "update /home/me/core --json" {
		t.Fatalf("args %q", got)
	}
	if a.updateOne("menu") {
		t.Fatal("a reserved name without a folder can't update")
	}
	if n := r.notes(); len(n) != 1 || n[0] != "menu: update it from its folder with tainer update ./menu" {
		t.Fatalf("got %q", n)
	}
	if got := readArgs(t, args); len(got) != 1 {
		t.Fatalf("no CLI run without a folder: %q", got)
	}
}

func TestUpdatingRunningPodsAsksFirst(t *testing.T) {
	record(t)
	cli, args := argsCLI(t, `case "$1 $2" in "update --check") echo '{"pods":[]}';; *) echo '{"v":1}';; esac`)
	a := &app{ctx: context.Background(), cli: cli, pods: []podInfo{{Name: "blog", Running: true}, {Name: "shop"}}}
	t.Cleanup(a.bg.Wait)
	a.updatePods([]string{"blog", "shop"})
	if got := a.snapshot().Confirm; !reflect.DeepEqual(got, []string{"blog"}) {
		t.Fatalf("asks about the running ones: %q", got)
	}
	time.Sleep(50 * time.Millisecond)
	if got := readArgsMaybe(args); len(got) != 0 {
		t.Fatalf("nothing runs before the answer: %q", got)
	}
	a.answerConfirm(false)
	if a.snapshot().Confirm != nil {
		t.Fatal("cancel clears the question")
	}
	time.Sleep(50 * time.Millisecond)
	if got := readArgsMaybe(args); len(got) != 0 {
		t.Fatalf("cancel runs nothing: %q", got)
	}
	a.updatePods([]string{"blog", "shop"})
	a.answerConfirm(true)
	waitFor(t, "updates and re-check", func() bool { return len(readArgsMaybe(args)) == 3 })
	if got := readArgs(t, args); !reflect.DeepEqual(got, []string{"update blog --json", "update shop --json", "update --check --json"}) {
		t.Fatalf("args %q", got)
	}
}

func TestBulkOrderFollowsTheList(t *testing.T) {
	got := bulkOrder([]string{"a", "b", "x"}, []string{"b", "c", "a"})
	if want := []string{"b", "a", "x"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestUpdateAllPodsWalksTheListThenShowsTheOutcome(t *testing.T) {
	r := record(t)
	shortHolds(t)
	gate := filepath.Join(t.TempDir(), "go")
	cli, args := argsCLI(t, `case "$1 $2" in
"update --check") echo '{"pods":[]}';;
"update shop") echo '{"v":1,"error":{"code":"x","message":"pull failed"}}'; exit 1;;
*) while [ ! -e `+gate+` ]; do sleep 0.02; done; echo '{"v":1}';;
esac`)
	a := &app{ctx: context.Background(), cli: cli,
		pods:    []podInfo{{Name: "blog"}, {Name: "shop"}, {Name: "wiki"}},
		updates: updateState{pods: map[string]string{"wiki": "", "shop": "", "blog": ""}},
	}
	t.Cleanup(a.bg.Wait)
	a.updateAllPods()
	waitFor(t, "first pod", func() bool { b := a.snapshot().Bulk; return b.Running && b.Current == "blog" })
	a.updateAllPods()
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "outcome", func() bool { return a.snapshot().Bulk.Outcome != nil })
	if b := a.snapshot().Bulk; b.Running || b.Current != "" || *b.Outcome != (bulkOutcome{Updated: 2, Failed: 1}) {
		t.Fatalf("got %+v", b)
	}
	waitFor(t, "re-check", func() bool { return len(readArgsMaybe(args)) == 4 })
	if got := readArgs(t, args); !reflect.DeepEqual(got, []string{"update blog --json", "update shop --json", "update wiki --json", "update --check --json"}) {
		t.Fatalf("one run, in list order, then a check: %q", got)
	}
	if n := r.notes(); len(n) != 1 || n[0] != "shop: pull failed" {
		t.Fatalf("got %q", n)
	}
	waitFor(t, "row to rest", func() bool { return a.snapshot().Bulk.Outcome == nil })
}

func TestRunResumeRunsUpdateResume(t *testing.T) {
	r := record(t)
	cli, args := argsCLI(t, `echo whatever; exit 1`)
	a := &app{ctx: context.Background(), cli: cli}
	t.Cleanup(a.bg.Wait)
	a.runResume()
	if got := readArgs(t, args); len(got) != 1 || got[0] != "update resume" {
		t.Fatalf("args %q", got)
	}
	if n := r.notes(); len(n) != 0 {
		t.Fatalf("its output is ignored: %q", n)
	}
}

func TestPerformUpdateIsTheRowsUpdateButton(t *testing.T) {
	record(t)
	cli, args := argsCLI(t, `case "$1 $2" in "update --check") echo '{"pods":[]}';; *) echo '{"v":1}';; esac`)
	a := &app{ctx: context.Background(), cli: cli, pods: []podInfo{{Name: "blog"}}}
	t.Cleanup(a.bg.Wait)
	a.perform(actUpdate, "blog")
	waitFor(t, "update and re-check", func() bool { return len(readArgsMaybe(args)) == 2 })
	if got := readArgs(t, args); got[0] != "update blog --json" {
		t.Fatalf("args %q", got)
	}
}

// The newer-tainer row's click runs the CLI self-update and re-checks after.
func TestUpdateTainerRunsTheSelfUpdate(t *testing.T) {
	record(t)
	cli, args := argsCLI(t, `echo '{"v":1}'`)
	a := &app{ctx: context.Background(), cli: cli}
	a.updates.tainer = &releaseInfo{Installed: "1.7.0", Available: "1.7.1", UpdateAvailable: true}
	a.updateTainer()
	a.bg.Wait()
	got := readArgs(t, args)
	if len(got) == 0 || got[0] != "update core --yes --json" {
		t.Fatalf("args %q, want the self-update first", got)
	}
	if len(got) < 2 || got[1] != "update --check --json" {
		t.Fatalf("args %q, want a re-check after", got)
	}
	if a.updates.tainerBusy {
		t.Fatal("still busy after the run")
	}
}

// A failed self-update notifies and leaves the offer standing.
func TestUpdateTainerFailureNotifies(t *testing.T) {
	r := record(t)
	a := &app{ctx: context.Background(), cli: fakeCLI(t, `echo '{"v":1,"error":{"code":"x","message":"the download failed its checksum"}}'; exit 1`)}
	a.updates.tainer = &releaseInfo{Installed: "1.7.0", Available: "1.7.1", UpdateAvailable: true}
	a.updateTainer()
	a.bg.Wait()
	if n := r.notes(); len(n) != 1 || !strings.Contains(n[0], "checksum") {
		t.Fatalf("got %q", n)
	}
	if a.updates.tainer == nil || a.updates.tainerBusy {
		t.Fatal("a failed update must keep the offer and rest the row")
	}
}

// Clicks while one run is in flight, or with nothing to install, do nothing.
func TestUpdateTainerIgnoresIdleClicks(t *testing.T) {
	record(t)
	cli, args := argsCLI(t, `echo '{"v":1}'`)
	a := &app{ctx: context.Background(), cli: cli}
	a.updateTainer() // no update known
	a.updates.tainer = &releaseInfo{Available: "1.7.1", UpdateAvailable: true}
	a.updates.tainerBusy = true
	a.updateTainer() // already running
	a.bg.Wait()
	if _, err := os.Stat(args); !os.IsNotExist(err) {
		t.Fatalf("args %q, want none", readArgs(t, args))
	}
}
