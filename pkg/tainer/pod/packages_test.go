package pod

import (
	"context"
	"errors"
	"log"
	"strings"
	"testing"
)

// fakePkgRunner records every command ensurePackages runs and replies with
// scripted results, in order.
type fakePkgRunner struct {
	calls   [][]string
	results []struct {
		exit int
		err  error
	}
}

func (f *fakePkgRunner) run(_ context.Context, cmd []string) (int, error) {
	f.calls = append(f.calls, cmd)
	if len(f.results) == 0 {
		return 0, nil
	}
	r := f.results[0]
	f.results = f.results[1:]
	return r.exit, r.err
}

func (f *fakePkgRunner) reply(exit int, err error) {
	f.results = append(f.results, struct {
		exit int
		err  error
	}{exit, err})
}

func TestEnsurePackagesEmptyListDoesNothing(t *testing.T) {
	f := &fakePkgRunner{}
	var out strings.Builder
	ensurePackages(context.Background(), f.run, nil, &out)
	if len(f.calls) != 0 {
		t.Fatalf("expected no exec calls for empty list, got %d", len(f.calls))
	}
	if out.Len() != 0 {
		t.Fatalf("expected no output for empty list, got %q", out.String())
	}
}

func TestEnsurePackagesAllInstalledIsSilentAndRunsOnlyTheCheck(t *testing.T) {
	f := &fakePkgRunner{}
	f.reply(0, nil) // check: everything installed
	var out strings.Builder
	ensurePackages(context.Background(), f.run, []string{"chromium", "font-noto-cjk"}, &out)
	if len(f.calls) != 1 {
		t.Fatalf("expected exactly 1 exec call (the check), got %d: %v", len(f.calls), f.calls)
	}
	script := strings.Join(f.calls[0], " ")
	if !strings.Contains(script, "apk info -e") {
		t.Fatalf("check must use the local apk database (apk info -e), got %q", script)
	}
	for _, p := range []string{"chromium", "font-noto-cjk"} {
		if !strings.Contains(script, p) {
			t.Fatalf("check must name package %q, got %q", p, script)
		}
	}
	if out.Len() != 0 {
		t.Fatalf("expected silence when everything is installed, got %q", out.String())
	}
}

func TestEnsurePackagesInstallsWhenMissing(t *testing.T) {
	f := &fakePkgRunner{}
	f.reply(1, nil) // check: something missing
	f.reply(0, nil) // install: succeeds
	var out strings.Builder
	ensurePackages(context.Background(), f.run, []string{"chromium"}, &out)
	if len(f.calls) != 2 {
		t.Fatalf("expected check + install, got %d calls: %v", len(f.calls), f.calls)
	}
	install := f.calls[1]
	joined := strings.Join(install, " ")
	if !strings.Contains(joined, "apk add") || !strings.Contains(joined, "chromium") {
		t.Fatalf("install call must be apk add with the package, got %q", joined)
	}
	if !strings.Contains(out.String(), "installing packages") {
		t.Fatalf("expected an 'installing packages' notice, got %q", out.String())
	}
}

func TestEnsurePackagesInstallFailureWarnsWithoutFailing(t *testing.T) {
	f := &fakePkgRunner{}
	f.reply(1, nil) // check: missing
	f.reply(5, nil) // install: fails
	var out strings.Builder
	ensurePackages(context.Background(), f.run, []string{"chromium"}, &out)
	if !strings.Contains(out.String(), "warning") {
		t.Fatalf("expected a warning on install failure, got %q", out.String())
	}
}

func TestEnsurePackagesCheckErrorWarnsWithoutFailing(t *testing.T) {
	f := &fakePkgRunner{}
	f.reply(0, errors.New("engine unreachable"))
	var out strings.Builder
	ensurePackages(context.Background(), f.run, []string{"chromium"}, &out)
	if !strings.Contains(out.String(), "warning") {
		t.Fatalf("expected a warning when the check cannot run, got %q", out.String())
	}
	if len(f.calls) != 1 {
		t.Fatalf("expected no install attempt after a failed check run, got %d calls", len(f.calls))
	}
}

func TestEnsurePackagesRejectsUnsafeNames(t *testing.T) {
	f := &fakePkgRunner{}
	var out strings.Builder
	ensurePackages(context.Background(), f.run, []string{"chromium", "bad;rm -rf /"}, &out)
	if len(f.calls) != 0 {
		t.Fatalf("unsafe names must prevent any exec, got %d calls: %v", len(f.calls), f.calls)
	}
	if !strings.Contains(out.String(), "bad;rm -rf /") {
		t.Fatalf("warning should name the offending entry, got %q", out.String())
	}
}

func TestEnsurePackagesAllowsVersionPins(t *testing.T) {
	f := &fakePkgRunner{}
	f.reply(0, nil)
	var out strings.Builder
	ensurePackages(context.Background(), f.run, []string{"chromium=120.0.1", "font-noto~2023"}, &out)
	if len(f.calls) != 1 {
		t.Fatalf("version-pinned names are valid, expected the check to run, got %d calls (out=%q)", len(f.calls), out.String())
	}
}

func TestRemoveForKeyRotationToleratesMissingContainers(t *testing.T) {
	var buf strings.Builder
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)

	calls := 0
	remove := func(_ context.Context, name string) error {
		calls++
		if calls == 1 {
			return errors.New(`container "tainer-x-web": container "tainer-x-web" not found`)
		}
		return errors.New("engine: remove tainer-x-app: boom")
	}
	removeForKeyRotation(context.Background(), remove, "x", []string{"web", "app"})
	logged := buf.String()
	if strings.Contains(logged, "tainer-x-web") {
		t.Fatalf("a missing container is already removed — must not be logged, got %q", logged)
	}
	if !strings.Contains(logged, "tainer-x-app") || !strings.Contains(logged, "boom") {
		t.Fatalf("a real removal failure must still be logged, got %q", logged)
	}
}
