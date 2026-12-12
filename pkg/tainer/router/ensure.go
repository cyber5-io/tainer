package router

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"

	"github.com/cyber5-io/tainer/pkg/tainer/config"
	"github.com/cyber5-io/tainer/pkg/tainer/engine"
)

const (
	// Use fully-qualified docker.io refs so cyberstackd's image
	// lookup (which is case-sensitive on the ref string) matches the
	// pulled image's stored name. Short refs like "caddy:2-alpine"
	// get normalized at pull time but lookup is exact, causing
	// "image not known" on create.
	caddyImage = "docker.io/library/caddy:2-alpine"
	// Pinned: upstream's moving `latest` broke amd64 (its 1.6.x workingdir
	// plugin dropped -allow-baduser-name while Macs ran a cached 1.5.4).
	// v1.5.4 is the version validated in production on macOS. Bump
	// deliberately, testing both arches (tain-141).
	sshpiperImage = "docker.io/farmer1992/sshpiperd:v1.5.4"
	caddyAdmin    = "127.0.0.1:2019"
)

func init() {
	ensureImpl = ensureRouter
}

func ensureRouter(ctx context.Context, eng *engine.Client, extraHTTPPorts []int) error {
	if err := ensureWeb(ctx, eng, extraHTTPPorts); err != nil {
		return err
	}
	if err := ensureSSH(ctx, eng); err != nil {
		return err
	}
	return nil
}

func ensureWeb(ctx context.Context, eng *engine.Client, extraHTTPPorts []int) error {
	wantPorts := append([]engine.PortMap{
		{Container: 80, Host: 80, Proto: "tcp"},
		{Container: 443, Host: 443, Proto: "tcp"},
		{Container: 2019, Host: 2019, Proto: "tcp"},
	}, extraPortMaps(extraHTTPPorts)...)

	insp, ierr := eng.Inspect(ctx, WebContainerName)
	exists := ierr == nil
	if !exists && !isNotFoundErr(ierr) {
		return ierr
	}
	if exists {
		// Check bindings match before deciding whether to reuse.
		// cyberstackd's inspect doesn't yet surface HostConfig so
		// nil-guard the map access — when HostConfig is unset, we
		// can't verify bindings and conservatively assume same
		// (so we don't endlessly recreate the router on every start).
		have := map[int]bool{}
		if insp.HostConfig != nil {
			for p := range insp.HostConfig.PortBindings {
				have[p.Int()] = true
			}
		}
		sameBindings := true
		if insp.HostConfig != nil {
			for _, w := range wantPorts {
				if !have[w.Container] {
					sameBindings = false
					break
				}
			}
		}
		if !sameBindings {
			// Bindings changed: recreate. Fetch the image first so a failed
			// download (offline) leaves the running router untouched.
			if err := eng.EnsureImages(ctx, caddyImage); err != nil {
				return fmt.Errorf("router web: %w", err)
			}
			if err := eng.Remove(ctx, WebContainerName, true); err != nil {
				return fmt.Errorf("router web: remove for recreate: %w", err)
			}
			exists = false
		} else {
			// Reuse the existing container. Start it if stopped;
			// nothing to do if already running.
			if insp.State == nil || !insp.State.Running {
				if err := eng.Start(ctx, WebContainerName); err != nil {
					return fmt.Errorf("router web: start existing: %w", err)
				}
			}
			return nil
		}
	}
	if err := eng.EnsureImages(ctx, caddyImage); err != nil {
		return fmt.Errorf("router web: %w", err)
	}
	spec := engine.RunSpec{
		Image:   caddyImage,
		Name:    WebContainerName,
		Mounts:  caddyMounts(),
		Ports:   wantPorts,
		Detach:  true,
		Restart: "unless-stopped",
		Cmd:     []string{"caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"},
	}
	if _, err := eng.Run(ctx, spec); err != nil {
		return fmt.Errorf("router web: run: %w", err)
	}
	return nil
}

// isNotFoundErr recognises cyberstackd's + Docker's "container doesn't
// exist" error wording.
func isNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "No such container") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "state.json: no such file")
}

var (
	sshPortMu  sync.Mutex
	sshPortVal int
	sshPortSet bool
)

// SSHHostPort is the host TCP port the ssh router publishes. Normally 22,
// so `ssh <pod>@ssh.tainer.me` connects with no -p flag — the whole point
// of the router. When the host's own sshd already owns :22 (macOS Remote
// Login, or openssh-server on Linux) we fall back to 2222 (`ssh -p 2222 …`).
// The choice is stable for the process lifetime; ensureSSH may pin it early
// from an existing router container (see adoptSSHPort).
func SSHHostPort() int {
	sshPortMu.Lock()
	defer sshPortMu.Unlock()
	if !sshPortSet {
		sshPortVal = 22
		if sshPortTaken() {
			sshPortVal = 2222
		}
		sshPortSet = true
	}
	return sshPortVal
}

// adoptSSHPort pins the port for this process, overriding any probe result.
func adoptSSHPort(port int) {
	sshPortMu.Lock()
	defer sshPortMu.Unlock()
	sshPortVal, sshPortSet = port, true
}

// publishedHostPorts lists the host ports an inspected router container
// publishes; nil when it does not exist or inspect omits HostConfig.
func publishedHostPorts(exists bool, insp container.InspectResponse) []string {
	var ports []string
	if exists && insp.HostConfig != nil {
		for _, binds := range insp.HostConfig.PortBindings {
			for _, b := range binds {
				ports = append(ports, b.HostPort)
			}
		}
	}
	return ports
}

// routerPublishes22 asks the engine whether our ssh router container
// already publishes host :22, so cold callers (status, hints, `tainer ssh`)
// agree with ensureSSH without relying on a probe that would see our own
// listener. It never starts the engine; any failure reads as "no".
func routerPublishes22() bool {
	eng, err := engine.New()
	if err != nil {
		return false
	}
	defer eng.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	insp, err := eng.Inspect(ctx, SSHContainerName)
	return publishesHostPort(publishedHostPorts(err == nil, insp), 22)
}

// shouldAdoptSSH22 reports whether an existing router that publishes :22
// should keep it. The router's own listener would fool a socket probe, so on
// Linux sshPortTaken consults the router first and returns false while it owns
// :22. On macOS sshPortTaken is the Remote Login check: once the user enables
// it we must not pin :22, so SSHHostPort falls to 2222 and ensureSSH recreates
// the router there.
func shouldAdoptSSH22(publishedPorts []string, portTaken func() bool) bool {
	return publishesHostPort(publishedPorts, 22) && !portTaken()
}

func publishesHostPort(hostPorts []string, port int) bool {
	want := strconv.Itoa(port)
	for _, p := range hostPorts {
		if p == want {
			return true
		}
	}
	return false
}

// chooseSSHPort returns preferred when nothing else is listening on it,
// otherwise fallback.
func chooseSSHPort(preferred, fallback string) string {
	if sshPortAvailable(preferred) {
		return preferred
	}
	return fallback
}

// sshPortAvailable reports whether a new listener could claim the port on
// the host. It dials loopback rather than binding: binding :22 needs root
// (EACCES would read as "taken" for ordinary users), while a refused dial is
// an unprivileged, reliable "nobody is listening" signal. A listener that
// greets with an SSHPiper banner is our own router and counts as available —
// secondary guard only; ensureSSH pins the port from the existing container
// first. The "SSH-2.0-SSHPiper" banner prefix is UNVERIFIED (confirm on a
// laptop against the real sshpiperd image).
func sshPortAvailable(port string) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", port), 500*time.Millisecond)
	if err != nil {
		return true
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	buf := make([]byte, 64)
	n, _ := conn.Read(buf)
	return strings.HasPrefix(strings.ToLower(string(buf[:n])), "ssh-2.0-sshpiper")
}

// SSHHint returns the exact command a user runs to reach a pod. The
// `tainer ssh` wrapper selects the host ssh port itself (see sshArgs /
// SSHHostPort), so the hint never carries a -p flag — emitting one here
// would be both redundant and unparseable by cmdSSH (which treats the
// first arg as the pod name).
func SSHHint(name string) string {
	return "tainer ssh " + name
}

// SSHBareHint returns the raw ssh command (no wrapper) to reach a pod, for
// users who prefer plain ssh. Unlike the wrapper, bare ssh can't self-select
// the host port, so -p is included when the host binds :2222.
func SSHBareHint(name string) string {
	if SSHHostPort() == 2222 {
		return "ssh -p 2222 " + name + "@ssh.tainer.me"
	}
	return "ssh " + name + "@ssh.tainer.me"
}

func ensureSSH(ctx context.Context, eng *engine.Client) error {
	insp, ierr := eng.Inspect(ctx, SSHContainerName)
	exists := ierr == nil
	if !exists && !isNotFoundErr(ierr) {
		return ierr
	}
	publishedPorts := publishedHostPorts(exists, insp)
	if shouldAdoptSSH22(publishedPorts, sshPortTaken) {
		adoptSSHPort(22)
	}
	sshPort := SSHHostPort()
	if exists {
		// Reuse the existing container only if it already publishes the
		// port we want. cyberstackd's inspect may not surface HostConfig;
		// when it doesn't we can't tell, so conservatively reuse (assume
		// match) rather than recreate on every start.
		match := true
		if len(publishedPorts) > 0 {
			match = publishesHostPort(publishedPorts, sshPort)
		}
		if match {
			// Start if stopped, no-op if running.
			if insp.State == nil || !insp.State.Running {
				if err := eng.Start(ctx, SSHContainerName); err != nil {
					return fmt.Errorf("router ssh: start existing: %w", err)
				}
			}
			return nil
		}
		// Port changed (e.g. Remote Login toggled): recreate so the new
		// binding takes effect. Fetch the image first so a failed download
		// (offline) leaves the running router untouched.
		if err := eng.EnsureImages(ctx, sshpiperImage); err != nil {
			return fmt.Errorf("router ssh: %w", err)
		}
		if err := eng.Remove(ctx, SSHContainerName, true); err != nil {
			return fmt.Errorf("router ssh: remove for recreate: %w", err)
		}
	}
	if err := eng.EnsureImages(ctx, sshpiperImage); err != nil {
		return fmt.Errorf("router ssh: %w", err)
	}
	spec := engine.RunSpec{
		Image: sshpiperImage,
		Name:  SSHContainerName,
		Mounts: []engine.Mount{
			{Source: config.SSHPiperDir(), Target: "/var/sshpiper"},
			{Source: config.SSHPiperHostKey(), Target: "/etc/ssh/ssh_host_ed25519_key", ReadOnly: true},
		},
		// The router listens on sshPort INSIDE the container and publishes
		// the SAME host port. Host port must equal the container port: in
		// compat mode cyberstackd forwards to the VM using the host port
		// number, and the in-VM DNAT targets the container's published
		// port — so a host≠container mapping dead-ends in the VM. Mirrors
		// how the web router publishes 80/443 (host==container).
		Ports:   []engine.PortMap{{Container: sshPort, Host: sshPort, Proto: "tcp"}},
		Detach:  true,
		Restart: "unless-stopped",
		// sshpiperd v1.5 CLI is `sshpiperd [global opts] <plugin> [plugin
		// opts]` — the daemon serves SSH and runs the plugin as its child
		// for routing. --port (a GLOBAL opt, before the plugin) sets the
		// listen port; --root/--no-check-perm/--allow-baduser-name are
		// workingdir-plugin opts. The server key
		// (/etc/ssh/ssh_host_ed25519_key, mounted above) is sshpiperd's
		// default. sshpiperd runs as root in this image, so it can bind a
		// privileged port (22) inside the container.
		Cmd: []string{
			"/sshpiperd/sshpiperd",
			"--port", strconv.Itoa(sshPort),
			"/sshpiperd/plugins/workingdir",
			"--root", "/var/sshpiper",
			"--no-check-perm",
			"--allow-baduser-name",
		},
	}
	if _, err := eng.Run(ctx, spec); err != nil {
		return fmt.Errorf("router ssh: run: %w", err)
	}
	return nil
}

func extraPortMaps(ports []int) []engine.PortMap {
	out := make([]engine.PortMap, 0, len(ports))
	for _, p := range ports {
		out = append(out, engine.PortMap{Container: p, Host: p, Proto: "tcp"})
	}
	return out
}

func caddyMounts() []engine.Mount {
	return []engine.Mount{
		{Source: config.CaddyfilePath(), Target: "/etc/caddy/Caddyfile"},
		{Source: config.CertFile(), Target: "/certs/tainer.me.crt", ReadOnly: true},
		{Source: config.KeyFile(), Target: "/certs/tainer.me.key", ReadOnly: true},
	}
}

// containerHasBindings reports (exists, sameBindings, err). Used to
// decide whether to recreate the container when extra HTTP ports
// change.
func containerHasBindings(ctx context.Context, eng *engine.Client, name string, want []engine.PortMap) (bool, bool, error) {
	insp, err := eng.Inspect(ctx, name)
	if err != nil {
		// Treat any "container doesn't exist" signal as not-present.
		// cyberstackd returns "open .../state.json: no such file or
		// directory" for missing containers; Docker proper returns
		// "No such container" or "not found".
		msg := err.Error()
		if strings.Contains(msg, "No such container") || strings.Contains(msg, "not found") ||
			strings.Contains(msg, "state.json: no such file") {
			return false, false, nil
		}
		return false, false, err
	}
	have := map[int]bool{}
	for p := range insp.HostConfig.PortBindings {
		have[p.Int()] = true
	}
	for _, w := range want {
		if !have[w.Container] {
			return true, false, nil
		}
	}
	return true, true, nil
}
