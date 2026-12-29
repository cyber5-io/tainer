package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/pod"
)

// wpProject writes a minimal wordpress manifest so nodeAppMissing stays out
// of the way (only node-family projects can be scaffoldless).
func wpProject(t *testing.T) (manifestPath, dir string) {
	t.Helper()
	dir = t.TempDir()
	manifestPath = filepath.Join(dir, manifest.FileName)
	body := "version: 2\nproject:\n  name: blog\n  type: wordpress\n  domain: blog.tainer.me\n"
	if err := os.WriteFile(manifestPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return manifestPath, dir
}

// swapWaitSite installs a fake readiness probe and restores the real one.
func swapWaitSite(t *testing.T, fn func(ctx context.Context, domain string, timeout time.Duration) (int, bool)) *[]string {
	t.Helper()
	var calls []string
	orig := waitSiteReady
	waitSiteReady = func(ctx context.Context, domain string, timeout time.Duration) (int, bool) {
		calls = append(calls, domain)
		return fn(ctx, domain, timeout)
	}
	t.Cleanup(func() { waitSiteReady = orig })
	return &calls
}

type warmupEvent struct {
	op, pod, step, message string
	done                   bool
}

// swapWarmupReporter captures the progress events the warmup publishes.
func swapWarmupReporter(t *testing.T) *[]warmupEvent {
	t.Helper()
	var events []warmupEvent
	orig := warmupReporter
	warmupReporter = func(_ context.Context, op, pod string) func(step, message string, percent int, done bool) {
		return func(step, message string, _ int, done bool) {
			events = append(events, warmupEvent{op, pod, step, message, done})
		}
	}
	t.Cleanup(func() { warmupReporter = orig })
	return &events
}

// The JSON path must not say "started" while the site still 502s: a fresh
// start probes the real domain and reports what the probe saw.
func TestStartSiteWarmupProbesTheSite(t *testing.T) {
	mp, dir := wpProject(t)
	calls := swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 502, false
	})
	res := &pod.StartResult{Pod: "blog", Domain: "blog.tainer.me"}
	if startSiteWarmup(context.Background(), res, mp, dir) {
		t.Error("startSiteWarmup = true while the probe reports the site warming")
	}
	if len(*calls) != 1 || (*calls)[0] != "blog.tainer.me" {
		t.Errorf("probe calls = %v, want one for blog.tainer.me", *calls)
	}
}

func TestStartSiteWarmupTrueOnceTheSiteAnswers(t *testing.T) {
	mp, dir := wpProject(t)
	swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 200, true
	})
	res := &pod.StartResult{Pod: "blog", Domain: "blog.tainer.me"}
	if !startSiteWarmup(context.Background(), res, mp, dir) {
		t.Error("startSiteWarmup = false though the site answered")
	}
}

// The warmup must live on the shared progress feed: a dashboard screen the
// person navigates to mid-start can only know the site is still waking from
// these events — the local click state stays behind on the screen that
// started it.
func TestStartSiteWarmupReportsProgress(t *testing.T) {
	mp, dir := wpProject(t)
	swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 200, true
	})
	events := swapWarmupReporter(t)
	res := &pod.StartResult{Pod: "blog", Domain: "blog.tainer.me"}
	startSiteWarmup(context.Background(), res, mp, dir)
	if len(*events) != 2 {
		t.Fatalf("events = %+v, want an open and a close", *events)
	}
	open, closed := (*events)[0], (*events)[1]
	if open.op != "start" || open.pod != "blog" || open.done {
		t.Errorf("open event = %+v, want an undone start/blog event", open)
	}
	// The dashboard prefixes the op ("Starting"), so the stage reads
	// "Starting · almost there" — never a weak line on its own.
	if open.message != "almost there" {
		t.Errorf("open message = %q, want %q", open.message, "almost there")
	}
	if !closed.done {
		t.Errorf("close event = %+v, want done", closed)
	}
}

// A warmup that times out still closes the feed: an op left open would show
// a bar that never leaves.
func TestStartSiteWarmupClosesProgressOnTimeout(t *testing.T) {
	mp, dir := wpProject(t)
	swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 502, false
	})
	events := swapWarmupReporter(t)
	res := &pod.StartResult{Pod: "blog", Domain: "blog.tainer.me"}
	startSiteWarmup(context.Background(), res, mp, dir)
	if n := len(*events); n == 0 || !(*events)[n-1].done {
		t.Fatalf("events = %+v, want the last one done", *events)
	}
}

// No probe, no events — the op pod.Start closed stays closed.
func TestStartSiteWarmupSilentWhenSkipped(t *testing.T) {
	mp, dir := wpProject(t)
	swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 200, true
	})
	events := swapWarmupReporter(t)
	res := &pod.StartResult{Pod: "blog", Domain: "blog.tainer.me", AlreadyRunning: true}
	startSiteWarmup(context.Background(), res, mp, dir)
	if len(*events) != 0 {
		t.Errorf("events = %+v, want none for a skipped warmup", *events)
	}
}

// An already-running pod was serving before the command ran — no probe.
func TestStartSiteWarmupSkipsAlreadyRunning(t *testing.T) {
	mp, dir := wpProject(t)
	calls := swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 502, false
	})
	res := &pod.StartResult{Pod: "blog", Domain: "blog.tainer.me", AlreadyRunning: true}
	if !startSiteWarmup(context.Background(), res, mp, dir) {
		t.Error("startSiteWarmup = false for an already-running pod")
	}
	if len(*calls) != 0 {
		t.Errorf("probe ran %d times for an already-running pod", len(*calls))
	}
}

// No domain, nothing to probe.
func TestStartSiteWarmupSkipsWithoutDomain(t *testing.T) {
	mp, dir := wpProject(t)
	calls := swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 502, false
	})
	res := &pod.StartResult{Pod: "blog"}
	if !startSiteWarmup(context.Background(), res, mp, dir) {
		t.Error("startSiteWarmup = false for a pod without a domain")
	}
	if len(*calls) != 0 {
		t.Errorf("probe ran %d times without a domain", len(*calls))
	}
}

// A node pod with no app yet can never answer — waiting 60s would just
// delay the scaffold hint.
func TestStartSiteWarmupSkipsScaffoldlessNode(t *testing.T) {
	mp, dir := nodeProject(t)
	calls := swapWaitSite(t, func(context.Context, string, time.Duration) (int, bool) {
		return 502, false
	})
	res := &pod.StartResult{Pod: "shop", Domain: "shop.tainer.me"}
	if !startSiteWarmup(context.Background(), res, mp, dir) {
		t.Error("startSiteWarmup = false for a scaffoldless node pod")
	}
	if len(*calls) != 0 {
		t.Errorf("probe ran %d times for a scaffoldless node pod", len(*calls))
	}
}
