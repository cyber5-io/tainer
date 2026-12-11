package pod

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/cyber5-io/tainer/pkg/tainer/engine"
)

// runtime.packages — OS packages a project declares in tainer.yaml,
// guaranteed present in the app container after every start. The apk
// database inside the container is the only state: a quick local check
// (apk info -e, no network) decides whether anything needs installing, so
// ordinary restarts do zero work, and a recreated container (image update,
// destroy + start) is transparently re-provisioned. The list is
// deliberately NOT part of ManifestHash: editing it must install
// incrementally, never recreate the pod.

// pkgRunner runs one command as root inside the app container and reports
// its exit code. Seam for tests; production is a pod.Exec adapter.
type pkgRunner func(ctx context.Context, cmd []string) (int, error)

// pkgNameRe accepts Alpine package names with optional version pins
// (chromium, font-noto-cjk, chromium=120.0.1, font-noto~2023). Names are
// embedded in a shell script, so anything outside this set is refused.
var pkgNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+=~-]*$`)

// ensurePackages makes the declared packages present, warning on out when
// it cannot. It never fails the start: a flaky network must not brick the
// pod, and `tainer doctor` is the place to surface a persistent problem.
func ensurePackages(ctx context.Context, run pkgRunner, pkgs []string, out io.Writer) {
	if len(pkgs) == 0 {
		return
	}
	for _, p := range pkgs {
		if !pkgNameRe.MatchString(p) {
			fmt.Fprintf(out, "warning: runtime.packages entry %q is not a valid package name — nothing installed\n", p)
			return
		}
	}

	// Check against the local package database only: milliseconds, no
	// network, and it answers "installed right now" truthfully (a package
	// someone removed by hand fails the check and is reinstalled).
	var sb strings.Builder
	sb.WriteString("for p in ")
	sb.WriteString(strings.Join(pkgs, " "))
	sb.WriteString(`; do apk info -e "$p" >/dev/null 2>&1 || exit 1; done`)
	exit, err := run(ctx, []string{"sh", "-c", sb.String()})
	if err != nil {
		fmt.Fprintf(out, "warning: could not check runtime.packages: %v — the pod starts without them\n", err)
		return
	}
	if exit == 0 {
		return
	}

	fmt.Fprintf(out, "installing packages: %s (a first install can take a while)\n", strings.Join(pkgs, " "))
	exit, err = run(ctx, append([]string{"apk", "add", "--no-cache"}, pkgs...))
	if err != nil || exit != 0 {
		detail := fmt.Sprintf("exit %d", exit)
		if err != nil {
			detail = err.Error()
		}
		fmt.Fprintf(out, "warning: package install failed (%s) — the pod runs without them; check the names in tainer.yaml and run `tainer start` again\n", detail)
	}
}

// ensureRuntimePackages is the production entry: runs ensurePackages
// against the pod's app container as root, quietly capturing command
// output (apk's own chatter stays out of the start output).
func ensureRuntimePackages(ctx context.Context, eng *engine.Client, project string, pkgs []string, out io.Writer) {
	run := func(ctx context.Context, cmd []string) (int, error) {
		return Exec(ctx, eng, project, "app", ExecOptions{
			Cmd:    cmd,
			User:   "0", // numeric: resolves on every backend
			Stdout: io.Discard,
			Stderr: io.Discard,
		})
	}
	ensurePackages(ctx, run, pkgs, out)
}
