// Package doctor walks the full tainer stack layer by layer — daemon,
// engine, network plumbing, router, TLS, DNS, pods — and reports the
// health of each. With Fix enabled it also applies the safe subset of
// recoveries (start the daemon, re-ensure the router) so `tainer
// doctor --fix` is the one command to run when "the website is dead".
//
// Check order is deliberate: each layer depends on the previous one,
// so the first failure in the list is almost always the root cause.
// Checks that can't run because an earlier layer is down report
// StatusSkip rather than piling on misleading failures.
package doctor

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"time"

	tainer "github.com/cyber5-io/tainer/pkg/tainer"
	"github.com/cyber5-io/tainer/pkg/tainer/certsync"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/dns"
	"github.com/cyber5-io/tainer/pkg/tainer/engine"
	"github.com/cyber5-io/tainer/pkg/tainer/manifest"
	"github.com/cyber5-io/tainer/pkg/tainer/network"
	"github.com/cyber5-io/tainer/pkg/tainer/pod"
	"github.com/cyber5-io/tainer/pkg/tainer/router"
	"github.com/cyber5-io/tainer/pkg/tainer/runtime"
	"github.com/cyber5-io/tainer/pkg/tainer/ssh"
	tainertls "github.com/cyber5-io/tainer/pkg/tainer/tls"
)

// Status is the outcome of one check.
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn" // degraded but functional, or advisory
	StatusFail Status = "fail"
	StatusSkip Status = "skip" // prerequisite layer is down
)

// Result is one check's outcome. Fixed is set when Options.Fix was on
// and this check successfully applied a recovery (the Status then
// reflects the post-fix state).
type Result struct {
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail,omitempty"`
	Hint   string `json:"hint,omitempty"` // suggested action when not OK
	Fixed  bool   `json:"fixed,omitempty"`
}

// Report is the full doctor run.
type Report struct {
	Results []Result `json:"checks"`
	// StoppedPods counts pods that exist but aren't running. Doctor
	// only probes running pods — stopped is a valid state, and
	// `tainer list` is the enumeration surface — so these appear only
	// as this count.
	StoppedPods int `json:"stoppedPods,omitempty"`
}

// Healthy reports whether the stack is fully functional: no fails,
// no skips (a skip means something upstream failed).
func (r Report) Healthy() bool {
	for _, res := range r.Results {
		if res.Status == StatusFail || res.Status == StatusSkip {
			return false
		}
	}
	return true
}

// Counts returns (ok, warn, fail, skip) totals for summary lines.
func (r Report) Counts() (ok, warn, fail, skip int) {
	for _, res := range r.Results {
		switch res.Status {
		case StatusOK:
			ok++
		case StatusWarn:
			warn++
		case StatusFail:
			fail++
		case StatusSkip:
			skip++
		}
	}
	return
}

// Options configures a doctor run.
type Options struct {
	// Fix applies safe recoveries: start cyberstackd when it's down,
	// re-ensure the router containers, clear containers no project owns.
	// It never touches a registered pod's state or anything requiring
	// sudo — those stay as hints.
	Fix bool

	// HTTPTimeout bounds each per-pod HTTP probe. Zero means 5s.
	HTTPTimeout time.Duration

	// Progress, when non-nil, is called with each Result as it
	// completes so the caller can render incrementally. The same
	// results are also collected into the returned Report.
	Progress func(Result)

	// Started, when non-nil, is called with a check's name right
	// before it begins. Callers use it to show a spinner during the
	// slow checks (VM cold-boot under Fix, HTTP probes against dead
	// pods); the matching Progress call signals completion. Calls are
	// strictly sequential: every Started is followed by at least one
	// Progress before the next Started.
	Started func(name string)

	// RegisteredPods, when non-nil, names every user-visible registered
	// project. StoppedPods then counts registered projects without a
	// running pod, so the figure matches `tainer list` and the control
	// dashboard instead of only engine-known pods.
	RegisteredPods []string

	// ProjectPaths, when non-nil, maps each user-visible registered
	// project to its folder. Doctor then warns about registrations whose
	// tainer.yaml is gone (folder moved or deleted by hand): they clutter
	// `tainer list` and fail every update check until deleted.
	ProjectPaths map[string]string

	// AccountsDir and BaseDir locate the signed-in account and the config
	// tree; the settings backup check runs only when both are set.
	AccountsDir string
	BaseDir     string
}

// countStopped is the registry-wide stopped figure: every registered
// project that has no running pod.
func countStopped(registered []string, running map[string]bool) int {
	n := 0
	for _, name := range registered {
		if !running[name] {
			n++
		}
	}
	return n
}

// Run executes all checks in dependency order and returns the report.
func Run(ctx context.Context, opts Options) Report {
	if opts.HTTPTimeout <= 0 {
		opts.HTTPTimeout = 5 * time.Second
	}
	d := &run{opts: opts}

	eng := d.checkDaemon(ctx)
	d.engineUp = eng != nil
	if eng != nil {
		defer eng.Close()
	}
	d.checkAgent(ctx, eng)
	d.checkNetworkMode()
	d.checkRouter(ctx, eng)
	d.checkPorts()
	d.checkEdge(ctx, eng)
	d.checkTLS()
	d.checkDNS(ctx)
	d.checkSSHConfig()
	d.checkLoginItem(ctx)
	d.checkBackup(ctx)
	d.checkPods(ctx, eng)
	d.checkOrphans(ctx, eng)
	d.checkStaleRegistrations()

	return d.report
}

// checkStaleRegistrations warns about registered projects whose folder no
// longer holds a tainer.yaml (moved or deleted by hand). Runs even when
// the stack is down: the registry is on disk, and the fix is a CLI
// command, not a running engine.
func (d *run) checkStaleRegistrations() {
	names := make([]string, 0, len(d.opts.ProjectPaths))
	for name := range d.opts.ProjectPaths {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		mp := filepath.Join(d.opts.ProjectPaths[name], manifest.FileName)
		if _, err := os.Stat(mp); errors.Is(err, fs.ErrNotExist) {
			d.add(Result{Name: "pod " + name, Status: StatusWarn,
				Detail: fmt.Sprintf("its folder is gone (no tainer.yaml at %s)", mp),
				Hint:   fmt.Sprintf("`tainer delete %s` clears the leftover registration", name)})
		}
	}
}

type run struct {
	opts   Options
	report Report
	// agentUp records whether the VM/agent answered — pod checks skip
	// when it didn't, even if the daemon socket itself is alive.
	agentUp bool
	// engineUp records whether the daemon socket answered.
	engineUp bool
	// edgeUp records whether host 443/80 answered — pod HTTP probes
	// skip when they didn't (they would all fail with the same
	// connection-refused, drowning the actual root cause).
	edgeUp bool
	// fixedInfra records that --fix started the daemon or restarted
	// the router THIS run — downstream checks give freshly-booted
	// plumbing a grace window instead of failing a race.
	fixedInfra bool
}

func (d *run) add(r Result) {
	d.report.Results = append(d.report.Results, r)
	if d.opts.Progress != nil {
		d.opts.Progress(r)
	}
}

func (d *run) start(name string) {
	if d.opts.Started != nil {
		d.opts.Started(name)
	}
}

// checkDaemon covers the first two layers: the cyberstackd process
// and its Docker-API socket. Returns a connected engine client when
// the socket answers (possibly after a --fix start), nil otherwise.
func (d *run) checkDaemon(ctx context.Context) *engine.Client {
	d.start("daemon")
	st := runtime.CurrentStatus(ctx, runtime.Options{})

	if st.Reachable {
		detail := "running"
		if st.PID > 0 {
			detail = fmt.Sprintf("pid %d", st.PID)
		}
		d.add(Result{Name: "daemon", Status: StatusOK, Detail: detail})
	} else if d.opts.Fix {
		eng, err := runtime.Engine(ctx, runtime.Options{AutoStart: true})
		if err != nil {
			if detail, hint, ok := platformDaemonDiag(st.Socket); ok {
				d.add(Result{Name: "daemon", Status: StatusFail, Detail: detail, Hint: hint})
				return nil
			}
			d.add(Result{Name: "daemon", Status: StatusFail,
				Detail: "not reachable and auto-start failed: " + err.Error(),
				Hint:   "check `cyberstackd` is installed at /opt/tainer/bin or on $PATH"})
			return nil
		}
		d.fixedInfra = true
		d.add(Result{Name: "daemon", Status: StatusOK, Detail: "was down — started", Fixed: true})
		return eng
	} else {
		detail := "not reachable at " + st.Socket
		if st.Running {
			// Process alive but socket dead — the historic vsock-wedge
			// signature. Worth calling out distinctly.
			detail = fmt.Sprintf("process alive (pid %d) but socket not answering", st.PID)
		}
		if pd, ph, ok := platformDaemonDiag(st.Socket); ok {
			d.add(Result{Name: "daemon", Status: StatusFail, Detail: pd, Hint: ph})
			return nil
		}
		d.add(Result{Name: "daemon", Status: StatusFail, Detail: detail,
			Hint: "run `tainer doctor --fix` (or any `tainer start`) to bring it up"})
		return nil
	}

	eng, err := engine.New()
	if err != nil {
		return nil
	}
	return eng
}

// checkAgent proves the whole daemon→VM→agent chain works by asking
// for the container list — that call round-trips through the vsock
// gRPC channel into the in-guest agent.
func (d *run) checkAgent(ctx context.Context, eng *engine.Client) {
	d.start("agent")
	if eng == nil {
		d.add(Result{Name: "agent", Status: StatusSkip, Detail: "waiting on tainer"})
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := pod.List(cctx, eng); err != nil {
		d.add(Result{Name: "agent", Status: StatusFail,
			Detail: "tainer is up but containers aren't answering: " + err.Error(),
			Hint:   "restart the stack: `pkill cyberstackd` then `tainer start`"})
		return
	}
	d.agentUp = true
	d.add(Result{Name: "agent", Status: StatusOK, Detail: "ready for your pods"})
}

// checkNetworkMode reports the persisted mode and verifies its helper
// processes are alive. Also flags the known-bad combination of perf
// mode + a VPN network extension (which black-holes the in-process
// NAT path).
func (d *run) checkNetworkMode() {
	d.start("network")
	if goruntime.GOOS == "linux" {
		// Network modes (perf/compat/hybrid) steer the macOS VM data
		// path; the native backend has neither VM nor gvproxy.
		d.add(Result{Name: "network", Status: StatusOK, Detail: "connected"})
		return
	}
	mode, err := network.ReadMode(network.DefaultModeFile())
	if err != nil {
		d.add(Result{Name: "network", Status: StatusWarn,
			Detail: "mode file unreadable — using the default: " + err.Error()})
		return
	}

	needsGvproxy := mode == network.ModeCompatibility || mode == network.ModeHybrid
	if needsGvproxy && !processRunning("gvproxy") {
		d.add(Result{Name: "network", Status: StatusFail,
			Detail: mode.Name() + " mode — tainer's network helper (gvproxy) isn't running",
			Hint:   "restart the stack: `pkill cyberstackd` then `tainer start`"})
		return
	}

	if mode == network.ModePerformance && vpnActive() {
		d.add(Result{Name: "network", Status: StatusWarn,
			Detail: "performance mode with a VPN active — sites may be unreachable",
			Hint:   "switch with `tainer network mode set hybrid`"})
		return
	}

	d.add(Result{Name: "network", Status: StatusOK, Detail: "running in " + mode.Name() + " mode"})
}

// checkRouter verifies both router containers are running; with Fix
// it re-ensures them (create-or-start, config rewrite, caddy reload).
func (d *run) checkRouter(ctx context.Context, eng *engine.Client) {
	d.start("router")
	if eng == nil || !d.agentUp {
		d.add(Result{Name: "router", Status: StatusSkip, Detail: "waiting on tainer"})
		return
	}
	down := routersDown(ctx, eng)
	if len(down) == 0 {
		d.add(Result{Name: "router", Status: StatusOK, Detail: "web + ssh traffic flowing"})
		return
	}
	if d.opts.Fix {
		if err := router.Ensure(ctx, eng, nil); err != nil {
			d.add(Result{Name: "router", Status: StatusFail,
				Detail: strings.Join(down, ", ") + " down; ensure failed: " + err.Error()})
			return
		}
		if remaining := routersDown(ctx, eng); len(remaining) > 0 {
			d.add(Result{Name: "router", Status: StatusFail,
				Detail: strings.Join(remaining, ", ") + " still down after ensure"})
			return
		}
		d.fixedInfra = true
		d.add(Result{Name: "router", Status: StatusOK,
			Detail: strings.Join(down, ", ") + " was down — restarted", Fixed: true})
		return
	}
	d.add(Result{Name: "router", Status: StatusFail,
		Detail: strings.Join(down, ", ") + " not running",
		Hint:   "run `tainer doctor --fix` to restart the router"})
}

func routersDown(ctx context.Context, eng *engine.Client) []string {
	var down []string
	for _, name := range []string{router.WebContainerName, router.SSHContainerName} {
		insp, err := eng.Inspect(ctx, name)
		if err != nil || insp.State == nil || !insp.State.Running {
			down = append(down, name)
		}
	}
	return down
}

// checkEdge verifies something is actually listening on the host's
// 443 and 80 — the last hop before the browser. On macOS those
// privileged ports are held by per-port forwarder child processes
// that a sleep/wake cycle (or a VPN network extension) can kill while
// every daemon-side layer stays healthy: the exact "stack looks fine
// but the browser says connection refused" failure. Distinguishing
// this from a pod problem matters because the remedy is different —
// restarting a pod won't bring the port back; restarting the stack
// (or waiting for the daemon's watchdog to respawn the child) will.
// edgeDial reaches one host edge port; tests repoint it.
var edgeDial = func(port string) (net.Conn, error) {
	return net.DialTimeout("tcp", "127.0.0.1:"+port, 2*time.Second)
}

// speaksHTTP sends one bare request down an open connection and reports
// whether anything that talks HTTP answers. The router's caddy answers
// every unknown host with an empty 200, so silence or a slammed
// connection means the process behind the port is wedged.
func speaksHTTP(conn net.Conn) bool {
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: doctor.probe.invalid\r\nConnection: close\r\n\r\n"); err != nil {
		return false
	}
	buf := make([]byte, 8)
	n, _ := conn.Read(buf)
	return strings.HasPrefix(string(buf[:n]), "HTTP/1.")
}

// probeEdge dials 443 and 80 and, on 80, checks HTTP actually comes back.
// dead names ports nothing listens on; wedged is a port 80 that accepted
// the dial and then served nothing — a running-but-broken router.
func probeEdge() (dead []string, wedged bool) {
	for _, port := range []string{"443", "80"} {
		conn, err := edgeDial(port)
		if err != nil {
			dead = append(dead, port)
			continue
		}
		if port == "80" && !speaksHTTP(conn) {
			wedged = true
		}
		conn.Close()
	}
	return dead, wedged
}

func (d *run) checkEdge(ctx context.Context, eng *engine.Client) {
	d.start("edge")
	dead, wedged := probeEdge()
	// When --fix just started the daemon or restarted the router, the
	// port forwarders spawn during the post-boot reconcile — a few
	// seconds behind us. Poll briefly instead of failing the race.
	if (len(dead) > 0 || wedged) && d.fixedInfra {
		deadline := time.Now().Add(12 * time.Second)
		for (len(dead) > 0 || wedged) && time.Now().Before(deadline) {
			time.Sleep(time.Second)
			dead, wedged = probeEdge()
		}
	}
	if wedged && len(dead) == 0 && d.opts.Fix && eng != nil {
		// The router accepted the dial and served nothing — seen after a
		// Linux boot resurrects the container with a broken caddy inside.
		// A bounce rebuilds its wiring; recreate stays with router.Ensure.
		stopErr := eng.Stop(ctx, router.WebContainerName)
		startErr := eng.Start(ctx, router.WebContainerName)
		if stopErr == nil && startErr == nil {
			d.fixedInfra = true
			deadline := time.Now().Add(12 * time.Second)
			for time.Now().Before(deadline) {
				if dead, wedged = probeEdge(); len(dead) == 0 && !wedged {
					break
				}
				time.Sleep(time.Second)
			}
			if len(dead) == 0 && !wedged {
				d.edgeUp = true
				d.add(Result{Name: "edge", Status: StatusOK,
					Detail: "the router answered the door but served nothing — restarted", Fixed: true})
				return
			}
		}
	}
	if len(dead) == 0 && !wedged {
		d.edgeUp = true
		d.add(Result{Name: "edge", Status: StatusOK, Detail: "listening on 443 + 80 — your sites are reachable"})
		return
	}
	if wedged && len(dead) == 0 {
		d.add(Result{Name: "edge", Status: StatusFail,
			Detail: "host port 80 accepts connections but serves nothing — the router is up yet wedged",
			Hint:   "run `tainer doctor --fix` to restart the router"})
		return
	}
	d.add(Result{Name: "edge", Status: StatusFail,
		Detail: "nothing listening on host port(s) " + strings.Join(dead, ", ") + " — the port forwarders likely died (sleep/wake or VPN)",
		Hint:   "restart the stack: `pkill cyberstackd` then `tainer start`"})
}

// checkTLS verifies the wildcard cert exists and isn't expired or
// about to be. The cert renews automatically: the first engine command
// of each day fetches a fresh one from get.tainer.dev (certsync), so
// this check also surfaces that machinery's last attempt.
func (d *run) checkTLS() {
	d.start("tls")
	certPath := config.CertFile()

	// refreshHint explains the automatic refresh state for fail/warn lines.
	refreshHint := func() string {
		out, ok := certsync.ReadLastOutcome()
		if ok && out.Err != "" {
			return "automatic refresh from " + certsync.BaseURL() + " is failing (last attempt " +
				out.CheckedAt.Format("2006-01-02 15:04") + "): " + out.Err
		}
		if ok {
			return "it renews automatically from " + certsync.BaseURL() + " (last check " +
				out.CheckedAt.Format("2006-01-02 15:04") + ")"
		}
		return "it renews automatically on the next tainer command; run one and re-check"
	}

	if !tainertls.CertExists(certPath) {
		d.add(Result{Name: "tls", Status: StatusFail,
			Detail: "certificate missing: " + certPath,
			Hint:   "the *.tainer.me certificate is fetched automatically on the next tainer command"})
		return
	}
	expiry, needsRenewal, err := tainertls.CheckExpiry(certPath)
	if err != nil {
		d.add(Result{Name: "tls", Status: StatusFail, Detail: "certificate unreadable: " + err.Error()})
		return
	}
	if time.Now().After(expiry) {
		d.add(Result{Name: "tls", Status: StatusFail,
			Detail: "certificate expired " + expiry.Format("2006-01-02"),
			Hint:   refreshHint()})
		return
	}
	if needsRenewal {
		d.add(Result{Name: "tls", Status: StatusWarn,
			Detail: "certificate expires " + expiry.Format("2006-01-02"),
			Hint:   refreshHint()})
		return
	}
	d.add(Result{Name: "tls", Status: StatusOK, Detail: "valid until " + expiry.Format("2006-01-02")})
}

// dnsRepairHint rewrites the resolver file the installer normally writes.
const dnsRepairHint = `sudo sh -c 'mkdir -p /etc/resolver && printf "nameserver 127.0.0.1\nport 7753\n" > /etc/resolver/tainer.me' (or reinstall tainer)`

// checkDNS verifies the OS resolver hook is installed AND that a live
// query against the embedded responder answers 127.0.0.1. The two can
// diverge: the file can exist while the daemon (and its DNS listener)
// is down, or vice versa after a half-finished install.
func (d *run) checkDNS(ctx context.Context) {
	d.start("dns")
	if goruntime.GOOS == "linux" {
		// Linux has no /etc/resolver; *.tainer.me resolves through the
		// system resolver (public wildcard → 127.0.0.1, or a local
		// override). The truth is whether that resolution works.
		sysAddr, sysErr := querySystemDNS(ctx, "doctor-probe.tainer.me")
		d.add(dnsResult(goruntime.GOOS, false, "", nil, sysAddr, sysErr))
		return
	}
	installed := dns.IsResolverInstalled(dnsPort)
	addr, qerr := queryLocalDNS(ctx, "doctor-probe.tainer.me")
	d.add(dnsResult(goruntime.GOOS, installed, addr, qerr, "", nil))
}

// querySystemDNS resolves host through the OS resolver and returns the
// first IPv4 address.
func querySystemDNS(ctx context.Context, host string) (string, error) {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil {
		return "", err
	}
	if len(ips) == 0 {
		return "", fmt.Errorf("no A records for %s", host)
	}
	return ips[0].String(), nil
}

// dnsResult decides the dns check from gathered facts. On darwin the facts
// are the /etc/resolver hook and a direct query to the embedded responder;
// on linux, a lookup through the system resolver.
func dnsResult(goos string, installed bool, respAddr string, respErr error, sysAddr string, sysErr error) Result {
	if goos == "linux" {
		switch {
		case sysErr == nil && sysAddr == "127.0.0.1":
			return Result{Name: "dns", Status: StatusOK, Detail: "*.tainer.me → 127.0.0.1 (system DNS)"}
		case sysErr != nil:
			return Result{Name: "dns", Status: StatusFail,
				Detail: "*.tainer.me does not resolve: " + sysErr.Error(),
				Hint:   "this network's resolver may filter answers pointing at 127.0.0.1 (DNS rebind protection) — try another network or add a local DNS override for tainer.me"}
		default:
			return Result{Name: "dns", Status: StatusFail,
				Detail: "*.tainer.me resolved to " + sysAddr + " (expected 127.0.0.1)",
				Hint:   "something on this network rewrites tainer.me answers — try another network or add a local DNS override"}
		}
	}
	switch {
	case installed && respErr == nil && respAddr == "127.0.0.1":
		return Result{Name: "dns", Status: StatusOK, Detail: "*.tainer.me → 127.0.0.1"}
	case installed && respErr != nil:
		return Result{Name: "dns", Status: StatusFail,
			Detail: "resolver installed but the local DNS responder isn't answering: " + respErr.Error(),
			Hint:   "tainer answers these lookups itself — bring it up with `tainer doctor --fix`"}
	case installed:
		return Result{Name: "dns", Status: StatusFail,
			Detail: "local DNS answered " + respAddr + " (expected 127.0.0.1)"}
	default:
		return Result{Name: "dns", Status: StatusFail,
			Detail: "OS resolver hook not installed for tainer.me",
			Hint:   dnsRepairHint}
	}
}

// checkSSHConfig warns when ~/.ssh/config exists but the user can't write it,
// which stops tainer adding its Include line (tainer ssh keeps working).
func (d *run) checkSSHConfig() {
	d.start("ssh config")
	home, err := os.UserHomeDir()
	if err != nil {
		d.add(Result{Name: "ssh config", Status: StatusOK, Detail: "no home directory"})
		return
	}
	d.add(sshConfigResult(home))
}

func sshConfigResult(home string) Result {
	const name = "ssh config"
	path := filepath.Join(home, ".ssh", "config")
	data, rerr := os.ReadFile(path)
	if rerr != nil && os.IsNotExist(rerr) {
		return Result{Name: name, Status: StatusOK, Detail: "nothing to set up yet"}
	}
	if rerr == nil && includeIsFirst(string(data)) {
		return Result{Name: name, Status: StatusOK, Detail: "tainer config in place"}
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return Result{Name: name, Status: StatusWarn,
			Detail: "~/.ssh/config is not writable, so tainer can't add its Include (tainer ssh still works)",
			Hint:   "fix with: sudo chown $USER ~/.ssh/config (or chmod u+w ~/.ssh/config)"}
	}
	f.Close()
	return Result{Name: name, Status: StatusOK, Detail: "ready to add the tainer config"}
}

// includeIsFirst reports whether the tainer Include is the first non-empty line.
func includeIsFirst(content string) bool {
	for _, ln := range strings.Split(content, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			return t == ssh.UserConfigIncludeLine
		}
	}
	return false
}

// checkPods probes each RUNNING pod's public URL end to end: DNS
// name, router TLS, reverse proxy, pod web container. Stopped pods
// aren't listed — stopped is a valid state and `tainer list` is the
// enumeration surface — they only feed Report.StoppedPods. A "mixed"
// pod (some containers up, some down) is genuinely unhealthy and
// still reports.
func (d *run) checkPods(ctx context.Context, eng *engine.Client) {
	if eng == nil || !d.agentUp {
		d.add(Result{Name: "pods", Status: StatusSkip, Detail: "waiting on tainer"})
		return
	}
	if !d.edgeUp {
		d.add(Result{Name: "pods", Status: StatusSkip, Detail: "edge ports down — HTTP probes would all fail for the same reason"})
		return
	}
	pods, err := pod.List(ctx, eng)
	if err != nil {
		d.add(Result{Name: "pods", Status: StatusFail, Detail: err.Error()})
		return
	}
	probed := 0
	runningNames := make(map[string]bool, len(pods))
	for _, p := range pods {
		name := "pod " + p.Name
		// The pinned control pod is infrastructure (it serves the
		// dashboard), not a user pod: probe it under its own name and
		// keep it out of every pod count.
		pinned := tainer.IsPinnedProject(p.Name)
		if pinned {
			name = "dashboard"
		}
		if p.State() == pod.StateStopped {
			if pinned {
				d.add(Result{Name: name, Status: StatusWarn,
					Detail: "not running",
					Hint:   "it starts with tainer — run `tainer doctor --fix`"})
				continue
			}
			d.report.StoppedPods++
			continue
		}
		runningNames[p.Name] = true
		if pinned {
			d.start(name)
			domain := podDomain(ctx, eng, p)
			code, err := d.probeHTTPS(ctx, domain)
			switch {
			case domain == "" || err != nil:
				d.add(Result{Name: name, Status: StatusFail,
					Detail: "the control dashboard is unreachable",
					Hint:   "try `tainer doctor --fix`"})
			case code >= 500:
				d.add(Result{Name: name, Status: StatusFail,
					Detail: fmt.Sprintf("https://%s → HTTP %d", domain, code),
					Hint:   "the dashboard is up but erroring — check its logs"})
			default:
				d.add(Result{Name: name, Status: StatusOK,
					Detail: fmt.Sprintf("https://%s → HTTP %d", domain, code)})
			}
			continue
		}
		probed++
		d.start(name)
		if p.State() == pod.StateMixed {
			d.add(Result{Name: name, Status: StatusFail,
				Detail: "some containers are down",
				Hint:   "try `tainer stop && tainer start` for this project"})
			continue
		}
		domain := podDomain(ctx, eng, p)
		if domain == "" {
			d.add(Result{Name: name, Status: StatusWarn,
				Detail: "running, but its manifest can't be located to find the domain"})
			continue
		}
		code, err := d.probeHTTPS(ctx, domain)
		// A pod that started seconds ago 502s briefly while PHP/node
		// boots behind the router. One short-fuse retry keeps doctor
		// from flagging a healthy-but-warming pod.
		if err == nil && (code == 502 || code == 503) {
			time.Sleep(2 * time.Second)
			code, err = d.probeHTTPS(ctx, domain)
		}
		switch {
		case err != nil:
			d.add(Result{Name: name, Status: StatusFail,
				Detail: fmt.Sprintf("https://%s unreachable: %v", domain, err),
				Hint:   "try `tainer stop && tainer start` for this project"})
		case code >= 500:
			d.add(Result{Name: name, Status: StatusFail,
				Detail: fmt.Sprintf("https://%s → HTTP %d", domain, code),
				Hint:   "the app is up but erroring — check its logs"})
		default:
			d.add(Result{Name: name, Status: StatusOK,
				Detail: fmt.Sprintf("https://%s → HTTP %d", domain, code)})
		}
	}
	// Registry-wide stopped figure: a project with no engine pod at all
	// is just as stopped as one whose containers exist. Keeps doctor's
	// numbers in line with `tainer list` and the dashboard (TAIN-119).
	if d.opts.RegisteredPods != nil {
		d.report.StoppedPods = countStopped(d.opts.RegisteredPods, runningNames)
	}
	if probed == 0 {
		detail := "no pods"
		if d.report.StoppedPods > 0 {
			detail = fmt.Sprintf("no running pods (%d stopped)", d.report.StoppedPods)
		}
		d.add(Result{Name: "pods", Status: StatusOK, Detail: detail})
	}
}

// podDomain resolves a pod's public domain via its manifest-path
// container label, mirroring what `tainer status` does.
func podDomain(ctx context.Context, eng *engine.Client, p pod.Pod) string {
	for _, c := range p.Containers {
		insp, err := eng.Inspect(ctx, c.Name)
		if err == nil && insp.Config != nil {
			if mp := insp.Config.Labels[pod.LabelManifestPath]; mp != "" {
				if m, merr := manifest.Load(mp); merr == nil {
					return m.Project.Domain
				}
			}
		}
	}
	return ""
}

// probeHTTPS GETs https://domain pinned to 127.0.0.1:443 so the probe
// tests the router path even if system DNS is broken (DNS gets its
// own check). The bundled *.tainer.me cert isn't in the system trust
// store, so verification is skipped — we're probing reachability and
// status codes, not trust.
func (d *run) probeHTTPS(ctx context.Context, domain string) (int, error) {
	dialer := &net.Dialer{Timeout: d.opts.HTTPTimeout}
	client := &http.Client{
		Timeout: d.opts.HTTPTimeout,
		Transport: &http.Transport{
			DialContext: func(dctx context.Context, netw, _ string) (net.Conn, error) {
				return dialer.DialContext(dctx, netw, "127.0.0.1:443")
			},
			TLSClientConfig: &tls.Config{ServerName: domain, InsecureSkipVerify: true},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// dnsPort mirrors the runtime package's embedded-DNS port. Kept as a
// local constant because runtime doesn't export it; if the daemon
// flag ever changes both must move together (grep: 7753).
const dnsPort = 7753

// queryLocalDNS asks the embedded responder directly on
// 127.0.0.1:7753, bypassing the OS resolver order, so the check
// isolates "is tainer's DNS answering" from "is the OS hook set up".
func queryLocalDNS(ctx context.Context, host string) (string, error) {
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(dctx context.Context, netw, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(dctx, netw, fmt.Sprintf("127.0.0.1:%d", dnsPort))
		},
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, err := r.LookupHost(cctx, host)
	if err != nil {
		return "", err
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("no answer")
	}
	return addrs[0], nil
}

// processRunning reports whether a process whose command line matches
// pattern is alive. pgrep -f matches the full command line, which is
// what we need for helpers spawned with absolute paths.
func processRunning(pattern string) bool {
	return exec.Command("pgrep", "-f", pattern).Run() == nil
}

// vpnActive detects VPN clients whose packet-filter/network-extension
// hooks are known to break the in-process NAT path. Deliberately
// conservative: only names we've verified cause trouble.
func vpnActive() bool {
	return processRunning("NordVPN")
}
