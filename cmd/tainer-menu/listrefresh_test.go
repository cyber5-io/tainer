package main

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestParseListReadsTheProjects(t *testing.T) {
	got, ok := parseList([]string{`{"v":1,"projects":[`, `{"name":"blog","domain":"blog.tainer.me","path":"/home/me/blog"},`, `{"name":"shop"}]}`})
	want := []listedProject{{Name: "blog", Domain: "blog.tainer.me", Path: "/home/me/blog"}, {Name: "shop"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v %v, want %+v", got, ok, want)
	}
	if got, ok := parseList([]string{`{"v":1,"projects":[]}`}); !ok || len(got) != 0 {
		t.Fatalf("an empty registry is a list: %+v %v", got, ok)
	}
}

func TestParseListRejectsWhatIsNotAList(t *testing.T) {
	for name, lines := range map[string][]string{
		"no output":          nil,
		"error envelope":     {`{"v":1,"error":{"code":"x","message":"nope"}}`},
		"malformed":          {`{"v":1,"projects":[`},
		"entry without name": {`{"v":1,"projects":[{"domain":"a.tainer.me"}]}`},
	} {
		if got, ok := parseList(lines); ok {
			t.Fatalf("%s: parsed as %+v", name, got)
		}
	}
}

func TestRefreshListRunsListJSONAndKeepsTheLastGoodList(t *testing.T) {
	r := record(t)
	cli, args := argsCLI(t, `echo '{"v":1,"projects":[{"name":"blog","domain":"blog.tainer.me"}]}'`)
	a := &app{ctx: context.Background(), cli: cli}
	a.refreshList()
	if got := readArgs(t, args); len(got) != 1 || got[0] != "list --json" {
		t.Fatalf("args %q", got)
	}
	if got := a.snapshot().Listed; !reflect.DeepEqual(got, []listedProject{{Name: "blog", Domain: "blog.tainer.me"}}) {
		t.Fatalf("listed %+v", got)
	}
	r.mu.Lock()
	changes := r.changes
	r.mu.Unlock()
	if changes != 1 {
		t.Fatalf("a new list redraws the window once, got %d", changes)
	}

	a.cli = fakeCLI(t, `echo '{"v":1,"error":{"code":"x","message":"nope"}}'; exit 1`)
	a.refreshList()
	if got := a.snapshot().Listed; len(got) != 1 || got[0].Name != "blog" {
		t.Fatalf("a failed refresh keeps the previous list, got %+v", got)
	}
	if n := r.notes(); len(n) != 0 {
		t.Fatalf("a failed refresh is silent: %q", n)
	}
}

func TestListLoopRefreshesAtOnceThenOnItsInterval(t *testing.T) {
	record(t)
	old := listInterval
	listInterval = 50 * time.Millisecond
	t.Cleanup(func() { listInterval = old })
	cli, args := argsCLI(t, `echo '{"v":1,"projects":[]}'`)
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{ctx: ctx, cli: cli}
	done := make(chan struct{})
	go func() { a.runListLoop(ctx); close(done) }()
	waitFor(t, "a few refreshes", func() bool { return len(readArgsMaybe(args)) >= 3 })
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the loop must stop when the app quits")
	}
}

func TestRefreshListDropsRowsTheRegistryForgot(t *testing.T) {
	record(t)
	a := &app{ctx: context.Background(), pods: []podInfo{{Name: "x"}, {Name: "y"}}, listed: []listedProject{{Name: "x"}, {Name: "y"}}}

	a.cli = fakeCLI(t, `echo '{"v":1,"error":{"code":"x","message":"nope"}}'; exit 1`)
	a.refreshList()
	if got := a.snapshot().Pods; len(got) != 2 {
		t.Fatalf("a failed refresh keeps every row, got %+v", got)
	}

	a.cli = fakeCLI(t, `echo '{"v":1,"projects":[{"name":"x"}]}'`)
	a.refreshList()
	if got := a.snapshot().Pods; len(got) != 1 || got[0].Name != "x" {
		t.Fatalf("only the registered pod stays, got %+v", got)
	}
}

func TestPruningTheLastRunningPodCalmsTheTray(t *testing.T) {
	record(t)
	a := &app{ctx: context.Background(), pods: []podInfo{{Name: "x", Running: true}}, listed: []listedProject{{Name: "x"}}, state: stateActive}
	a.icons.idle = trayIcon{{1}}
	a.cli = fakeCLI(t, `echo '{"v":1,"projects":[]}'`)
	a.refreshList()
	a.mu.Lock()
	got := a.state
	a.mu.Unlock()
	if got != stateIdle {
		t.Fatalf("state = %v after the only running pod vanished, want idle", got)
	}
}

func TestRefreshListLeavesStreamRowsTheListNeverCarried(t *testing.T) {
	record(t)
	// `tainer list` hides the pinned control pod; the stream still reports
	// it, and a refresh must not evict it.
	a := &app{ctx: context.Background(), pods: []podInfo{{Name: "control", Running: true}, {Name: "blog"}}, listed: []listedProject{{Name: "blog"}}}
	a.icons.idle = trayIcon{{1}}
	a.icons.active = trayIcon{{1}}
	a.cli = fakeCLI(t, `echo '{"v":1,"projects":[{"name":"blog"}]}'`)
	a.refreshList()
	if got := a.snapshot().Pods; len(got) != 2 {
		t.Fatalf("a row the list never carried was evicted, got %+v", got)
	}
}
