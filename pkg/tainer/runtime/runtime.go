// Package runtime owns tainer's interaction with cyberstackd: locating
// the binary, probing the socket, spawning the daemon if absent, and
// returning a ready *engine.Client. Every CLI command starts by calling
// runtime.Engine() and proceeds from there — there is no other path
// between tainer and cyberstackd.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/certsync"
	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/network"
	"github.com/cyber5-io/tainer/pkg/tainer/router"
)

// Defaults that mirror cyberstackd's own conventions. Override via env
// when needed (DOCKER_HOST forces a specific socket path; CYBERSTACKD
// forces a specific binary path).
const (
	envDockerHost  = "DOCKER_HOST"
	envCyberstackd = "CYBERSTACKD"
	pidFile        = "cyberstackd.pid"
	// VM cold-boot — vfkit + Linux init + cs-agent startup — typically
	// finishes in 20–30s, occasionally longer on macOS with cold disk
	// caches. Set generously so the very first auto-spawn after a
	// pkill cyberstackd doesn't bail mid-boot.
	pingDeadline  = 60 * time.Second
	pingPollEvery = 250 * time.Millisecond
	// dnsPort is the embedded DNS responder port we tell cyberstackd to bind.
	dnsPort = 7753
)

// Options configures a runtime bring-up. Zero values are sensible
// defaults — most callers can pass Options{}.
type Options struct {
	// SocketPath overrides the cyberstack.sock location. If empty, the
	// engine package's default (~/.cyberstack/cyberstack.sock) is used.
	SocketPath string

	// CyberstackdBinary overrides the daemon binary path. If empty, $CYBERSTACKD
	// then $PATH lookup ("cyberstackd") is consulted. The installer will eventually
	// place this at /opt/tainer/bin/cyberstackd; until then we accept whatever
	// is on $PATH so devs can iterate against a freshly built daemon.
	CyberstackdBinary string

	// AutoStart, when true, spawns cyberstackd if no socket is reachable.
	// When false, Engine() errors instead of starting a daemon — useful
	// for diagnostic commands that should never side-effect.
	AutoStart bool

	// NetworkMode overrides the persisted mode at ~/.cyberstack/network-mode.
	// Empty means: read the persistence file; if absent, use network.DefaultMode.
	NetworkMode network.Mode
}

// Status describes whether cyberstackd is running and reachable.
type Status struct {
	Socket    string // socket the runtime is talking to
	Running   bool   // process is alive (PID resolvable)
	Reachable bool   // socket responds to /v1.x/_ping
	PID       int    // 0 when no PID file is present
}

// OnReady, when set, runs after every successful Engine call — fast path
// (daemon already up, the only path on Linux where systemd owns it) and
// slow path (just spawned) alike. The tainer command registers it to keep
// the control pod up once per daemon boot; it lives here as a variable
// because runtime must not import pod. It must be cheap on the common path
// and has no error return: whatever it does, the caller's command carries on.
var OnReady func(ctx context.Context, cli *engine.Client)

// Seams for tests; production values are the real socket/daemon paths.
var (
	dialFn    = dialAndPing
	spawnFn   = startDaemon
	waitFn    = waitForDaemon
	refreshFn = func(ctx context.Context, cli *engine.Client) {
		certsync.DailyRefresh(ctx, func(c context.Context) error { return router.ReloadCaddy(c, cli) })
	}
)

// Engine returns a ready *engine.Client, starting cyberstackd via
// AutoStart=true if it isn't running yet. The caller owns Close().
//
// On AutoStart=false this is a pure probe — it never spawns.
func Engine(ctx context.Context, opts Options) (*engine.Client, error) {
	socket := resolveSocket(opts)

	// Fast path: existing socket, ping succeeds.
	if cli, err := dialFn(ctx, socket); err == nil {
		refreshFn(ctx, cli)
		ready(ctx, cli)
		return cli, nil
	}

	if !opts.AutoStart {
		return nil, fmt.Errorf("cyberstackd not reachable at %s (autostart disabled)", socket)
	}

	if err := spawnFn(opts, socket); err != nil {
		return nil, err
	}

	// Spawning is async — poll until the socket answers or we time out.
	cli, err := waitFn(ctx, socket)
	if err != nil {
		return nil, err
	}
	refreshFn(ctx, cli)
	ready(ctx, cli)
	return cli, nil
}

func ready(ctx context.Context, cli *engine.Client) {
	if OnReady != nil {
		OnReady(ctx, cli)
	}
}

// ErrUnsupportedOS is returned by operations that have no implementation on
// the current OS yet.
var ErrUnsupportedOS = errors.New("not supported on Windows yet")

// ErrEngineManaged is returned where the stack is started by the service
// manager (Linux/systemd) rather than by tainer, and is not answering.
var ErrEngineManaged = errors.New("the tainer stack isn't running — is the tainer package installed? (sudo apt install ./tainer.deb) — and are you in the 'cyberstack' group? (groups | grep cyberstack)")

// CurrentStatus probes without side-effects: does not start cyberstackd
// even if missing. Useful for `tainer status` and diagnostic surfaces.
func CurrentStatus(ctx context.Context, opts Options) Status {
	socket := resolveSocket(opts)
	st := Status{Socket: socket, PID: ReadPID(socket)}
	if st.PID > 0 {
		st.Running = ProcessAlive(st.PID)
	}
	if cli, err := dialAndPing(ctx, socket); err == nil {
		_ = cli.Close()
		st.Reachable = true
	}
	return st
}

func resolveSocket(opts Options) string {
	if opts.SocketPath != "" {
		return opts.SocketPath
	}
	if env := os.Getenv(envDockerHost); env != "" {
		return strings.TrimPrefix(env, "unix://")
	}
	return engine.DefaultSocketPath()
}

func dialAndPing(ctx context.Context, socket string) (*engine.Client, error) {
	if _, err := os.Stat(socket); err != nil {
		return nil, fmt.Errorf("socket missing: %w", err)
	}
	_ = os.Setenv(envDockerHost, "unix://"+socket)
	cli, err := engine.New()
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()
	if err := cli.Ping(pingCtx); err != nil {
		_ = cli.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return cli, nil
}

// DaemonArgs builds the cyberstackd CLI flags from the runtime config.
// Exposed for testing and for the network-mode-switch flow that needs
// to spawn cyberstackd directly.
//
// -console-log is always on — captures the in-VM kernel + init + agent
// log to <socketDir>/console.log so panics inside the guest are
// recoverable. Tiny cost (file grows ~MB/min idle) for big debuggability.
//
// -dns-alias points tainer.me at the router container so pods reach each
// other and themselves through their public URLs.
func DaemonArgs(socket string, mode network.Mode, dnsPort int) []string {
	consoleLog := filepath.Join(filepath.Dir(socket), "console.log")
	return []string{
		"-socket", socket,
		"-dns-port", fmt.Sprintf("%d", dnsPort),
		"-network-mode", string(mode),
		"-console-log", consoleLog,
		"-dns-alias", "tainer.me=" + router.WebContainerName,
	}
}

// spawnRefused is the user-facing error for a host that cannot spawn the daemon.
func spawnRefused(err error) error {
	return fmt.Errorf("cannot start the tainer stack: %w", err)
}

func startDaemon(opts Options, socket string) error {
	if err := canSpawnDaemon(); err != nil {
		if errors.Is(err, ErrEngineManaged) {
			return err
		}
		return spawnRefused(err)
	}
	bin, err := resolveBinary(opts)
	if err != nil {
		return err
	}

	// First run (or after a --purge) the runtime dir doesn't exist yet and
	// the boot disk hasn't been provisioned into it — cyberstackd would then
	// fail to open its log and to boot the VM. Do both before spawning.
	if err := provisionRuntimeDir(bin, socket); err != nil {
		return err
	}

	mode := opts.NetworkMode
	if mode == "" {
		m, err := network.ReadMode(network.DefaultModeFile())
		if err != nil {
			return fmt.Errorf("read network-mode: %w", err)
		}
		mode = m
	}
	cmd := exec.Command(bin, DaemonArgs(socket, mode, dnsPort)...)

	// Detach: stdout/stderr to log file, no controlling terminal.
	logPath := filepath.Join(filepath.Dir(socket), "cyberstackd.log")
	rotateLog(logPath)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open log %s: %w", logPath, err)
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	cmd.SysProcAttr = detachAttr()

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("spawn cyberstackd (%s): %w", bin, err)
	}

	// We deliberately don't Wait — cyberstackd is a long-running daemon.
	// Releasing the proc handle lets it outlive our process.
	if err := cmd.Process.Release(); err != nil {
		return fmt.Errorf("release cyberstackd: %w", err)
	}
	return nil
}

// provisionRuntimeDir makes sure the cyberstackd runtime dir (the socket's
// parent, ~/.cyberstack) exists and holds the CURRENT boot disk. The installer
// ships the boot disk at <prefix>/share/cyberstack/cyberstack-<arch>.img (next
// to the binary), while cyberstackd looks for <runtime-dir>/boot-<arch>.img
// (its -boot-disk default).
//
// Copy rules — this runs only from startDaemon, i.e. the daemon is down, so
// replacing the disk is safe:
//   - missing            → provision from the bundled disk.
//   - dev symlink        → never touched (a dev checkout owns it).
//   - bundled disk newer → refresh. Upgrades MUST replace the user's copy or
//     a new daemon runs against the previous release's in-VM agent (a stale
//     boot disk silently broke smart pods in testing). "Newer" is tracked by
//     a provenance sidecar recording the bundled file's mtime+size at copy
//     time; a pkg install rewrites the bundled file, changing its provenance.
func provisionRuntimeDir(bin, socket string) error {
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create runtime dir %s: %w", dir, err)
	}
	boot := filepath.Join(dir, "boot-"+goruntime.GOARCH+".img")
	if fi, err := os.Lstat(boot); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return nil // dev symlink into a checkout — dev owns it
	}
	// Bundled disk sits at <prefix>/share/cyberstack, i.e. ../share/cyberstack
	// relative to <prefix>/bin/cyberstackd.
	src := filepath.Join(filepath.Dir(filepath.Dir(bin)),
		"share", "cyberstack", "cyberstack-boot-"+goruntime.GOARCH+".img")
	srcInfo, err := os.Stat(src)
	if err != nil {
		// No bundled disk (e.g. a dev build outside the installer layout).
		// Leave whatever is there: cyberstackd surfaces a clear boot-disk
		// error itself if the disk is missing too.
		return nil
	}
	provenance := fmt.Sprintf("%d:%d", srcInfo.ModTime().UnixNano(), srcInfo.Size())
	marker := boot + ".src"
	if _, err := os.Stat(boot); err == nil {
		if prev, rerr := os.ReadFile(marker); rerr == nil && string(prev) == provenance {
			return nil // disk present and provisioned from this exact bundle
		}
	}
	if err := copyFile(src, boot); err != nil {
		return fmt.Errorf("provision boot disk: %w", err)
	}
	if err := os.WriteFile(marker, []byte(provenance), 0o644); err != nil {
		return fmt.Errorf("record boot disk provenance: %w", err)
	}
	return nil
}

// copyFile copies src to dst atomically (via a .partial temp + rename) so an
// interrupted copy can't leave a half-written boot disk in place.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".partial"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// rotateLog caps cyberstackd.log growth at daemon spawn: past the
// threshold the current file becomes cyberstackd.log.old (replacing
// any previous .old) and a fresh one starts. One generation is enough
// history for post-mortems while bounding worst-case disk use to
// ~2× the threshold. Motivated by a real incident: weeks of
// reconnect-retry logging grew the file to 107 GB before anyone
// noticed. Best-effort — a rotation failure must never block the
// daemon from starting.
func rotateLog(path string) {
	const maxLogSize = 50 << 20 // 50 MB
	fi, err := os.Stat(path)
	if err != nil || fi.Size() < maxLogSize {
		return
	}
	_ = os.Rename(path, path+".old")
}

func resolveBinary(opts Options) (string, error) {
	if opts.CyberstackdBinary != "" {
		return opts.CyberstackdBinary, nil
	}
	if env := os.Getenv(envCyberstackd); env != "" {
		return env, nil
	}
	if path, err := exec.LookPath("cyberstackd"); err == nil {
		return path, nil
	}
	// Final fallback: the installer's well-known location.
	const installed = "/opt/tainer/bin/cyberstackd"
	if _, err := os.Stat(installed); err == nil {
		return installed, nil
	}
	return "", errors.New("cannot locate cyberstackd: set $CYBERSTACKD or install tainer")
}

func waitForDaemon(ctx context.Context, socket string) (*engine.Client, error) {
	deadline := time.Now().Add(pingDeadline)
	var lastErr error
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		cli, err := dialAndPing(ctx, socket)
		if err == nil {
			return cli, nil
		}
		lastErr = err
		time.Sleep(pingPollEvery)
	}
	if lastErr == nil {
		lastErr = errors.New("timeout")
	}
	return nil, fmt.Errorf("cyberstackd did not become reachable within %s: %w", pingDeadline, lastErr)
}

// ReadPID reads the PID written by cyberstackd into its PID file
// (adjacent to the socket at <socket-dir>/cyberstackd.pid). Returns 0
// if the file is absent or unparseable.
func ReadPID(socket string) int {
	path := filepath.Join(filepath.Dir(socket), pidFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0
	}
	return pid
}
