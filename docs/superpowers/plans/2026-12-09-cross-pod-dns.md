# Cross-pod DNS Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Inside any container, `*.tainer.me` resolves to the router container's IP, so pods reach each other (and themselves) by public URL through the real edge.

**Architecture:** The engine's agent stack gains a container-facing DNS responder on the bridge gateway (`:53`) that answers configured domain→container aliases with the named container's live IP and forwards everything else to the existing upstreams; containers' resolv.conf points at the gateway. The alias list enters as a repeatable daemon flag, reaches the native stack at construction and the VM agent via a new `Configure` RPC. tainer passes `tainer.me=tainer-router-web` when spawning the daemon.

**Tech Stack:** Go; github.com/miekg/dns (already vendored in cyber-stack); gRPC/protobuf (existing agent proto).

**Spec:** `docs/superpowers/specs/2026-12-09-cross-pod-dns-design.md` (ticket tain-136)

**Repos:** cyber-stack work on branch `TAIN-136-dns-alias` at `/Users/lenineto/dev/cyber5-io/cyber-stack`; tainer work on branch `TAIN-136-cross-pod-dns` at `/Users/lenineto/dev/cyber5-io/tainer/core`. Tasks 1–4 are cyber-stack; Task 5 is tainer.

## Global Constraints

- The engine carries no tainer names: `tainer.me` and `tainer-router-web` appear only in the tainer repo.
- A daemon started without `-dns-alias` behaves byte-for-byte as today (same resolv.conf, no responder).
- Old agent + new daemon must not crash: an `Unimplemented` Configure response is logged and ignored.
- Aliased A answers: TTL 5s, looked up per query. Aliased AAAA: empty NOERROR. Alias container missing/not running/no IP: forward upstream.
- Forwarder upstreams: VM mode `1.1.1.1:53`, `8.8.8.8:53`; native mode the nameservers `pickNative` selects.
- cyber-stack tests run with `-tags containers_image_openpgp`; everything must also pass `GOOS=linux go vet`.
- No Co-Authored-By/AI mentions in commits.

## Review Focus

- TCP queries: clients retry truncated UDP answers over TCP :53; a UDP-only responder breaks large responses. → Task 1 test `TestAliasResponderServesTCP`.
- First upstream dead: forwarding must fail over, not hang. → Task 1 test `TestForwardFailsOverToSecondUpstream`.
- Gateway :53 already bound (host dnsmasq on Linux): bind failure must log and leave containers on today's resolv.conf, never kill the daemon. → Task 2 test `TestResponderBindFailureFallsBack`.
- Trailing-dot and apex queries (`tainer.me.`, `app.tainer.me.`) must match the alias. → Task 1 test `TestAliasMatchesApexAndSubdomains`.
- Alias container exists but has no IP yet (starting): forward, don't answer empty. → Task 1 test `TestAliasWithoutIPForwards` (lookup returns `("", false)`).

---

### Task 1: Alias responder in `internal/dns` (cyber-stack)

**Files:**
- Create: `internal/dns/alias.go`
- Test: `internal/dns/alias_test.go`

**Interfaces:**
- Consumes: nothing (pure package; `internal/dns/responder.go` stays untouched).
- Produces:
  ```go
  func NewAliasResponder(listenAddr string, lookup func(container string) (ip string, ok bool), upstreams []string) (*AliasResponder, error)
  func (r *AliasResponder) SetAliases(m map[string]string) // domain -> container name; safe concurrently
  func (r *AliasResponder) Serve(ctx context.Context) error // UDP + TCP; returns on ctx cancel
  func (r *AliasResponder) Addr() string                    // actual listen addr (for :0 in tests)
  ```

- [ ] **Step 1: Write the failing tests** in `alias_test.go`. Start a fake upstream (miekg server on `127.0.0.1:0` answering `upstream.example. A 9.9.9.9`) and an AliasResponder on `127.0.0.1:0` with `lookup = func(c string)(string,bool){ if c=="edge" {return "10.113.0.7", true}; return "", false }`, then `SetAliases(map[string]string{"tainer.me":"edge"})`. Query with a miekg client:
  - `TestAliasMatchesApexAndSubdomains`: A for `tainer.me.` and `app.tainer.me.` → one answer `10.113.0.7`, TTL 5.
  - `TestAliasAAAAIsEmptyNoError`: AAAA for `app.tainer.me.` → Rcode NOERROR, zero answers.
  - `TestNonAliasForwards`: A for `upstream.example.` → `9.9.9.9`.
  - `TestAliasWithoutIPForwards`: `SetAliases({"gone.example":"missing"})`, A for `x.gone.example.` → forwarded (fake upstream answers it).
  - `TestAliasResponderServesTCP`: same A query over TCP → `10.113.0.7`.
  - `TestForwardFailsOverToSecondUpstream`: upstreams `{deadAddr, liveAddr}` where deadAddr is a bound-then-closed port → answer still arrives (allow ~2s).
  - `TestNoAliasesForwardsEverything`: before any SetAliases, A for `upstream.example.` forwards.
- [ ] **Step 2: Run tests, verify failure.** `go test -tags containers_image_openpgp ./internal/dns/` — FAIL: undefined NewAliasResponder.
- [ ] **Step 3: Implement `alias.go`.** One handler for UDP and TCP servers on the same address. Matching: trim trailing dot, lowercase; a query matches alias domain D when name == D or strings.HasSuffix(name, "."+D). Forwarding: `miekg.Client.Exchange` per upstream in order, ~1.5s timeout each, first good reply wins; all dead → SERVFAIL. Preserve the query ID/flags via `msg.SetReply`.
- [ ] **Step 4: Run tests, verify pass.** Also `GOOS=linux go vet -tags containers_image_openpgp ./internal/dns/`.
- [ ] **Step 5: Commit** `feat: DNS alias responder for container networks (tain-136)`.

### Task 2: Agent stack wiring — responder lifecycle, resolv.conf, container IP lookup (cyber-stack)

**Files:**
- Modify: `internal/agent/stack.go` (StackConfig + startup), `internal/agent/containerd/resolvconf.go`, `internal/agent/containerd/runtime.go` (resolv.conf call site ~line 1035; add IP lookup method)
- Test: `internal/agent/containerd/resolvconf_test.go` (extend or create), `internal/agent/stack_test.go` (extend if present, else create)

**Interfaces:**
- Consumes: Task 1's `NewAliasResponder`/`SetAliases`; `networkpkg.Params.GatewayIP` (`Resolved()` form); existing `vmResolvConf` constants and `pickNative`.
- Produces:
  ```go
  // StackConfig gains:
  DNSAliases map[string]string // domain -> container name; empty = feature off
  // Stack gains:
  func (s *Stack) SetDNSAliases(m map[string]string) // starts the responder on first non-empty call; later calls update it
  // Runtime gains:
  func (r *Runtime) ContainerIP(name string) (string, bool) // running container's IP, else ("", false)
  // resolvconf.go signature changes to:
  func resolvConfContent(native bool, pickNative func() ([]byte, error), gatewayNS string) ([]byte, error)
  // gatewayNS != "" → returns "nameserver <gatewayNS>\n"; "" → exactly today's output
  ```

- [ ] **Step 1: Write the failing tests.**
  - resolvconf: `TestResolvConfGatewayOverride` — `resolvConfContent(false, nil, "10.113.0.1")` == `"nameserver 10.113.0.1\n"`; `resolvConfContent(false, nil, "")` == vmResolvConf (unchanged flagless path, byte-for-byte).
  - stack: `TestResponderBindFailureFallsBack` — construct the responder-start helper with a listen address already bound by the test; SetDNSAliases must log and leave the "gateway NS" state empty (containers keep old resolv.conf), not panic or kill the stack. (Shape the helper so this is testable without a full Stack if NewStack needs root; a small `startAliasResponder(listen string, lookup, upstreams) (*dns.AliasResponder, error)` seam is fine.)
- [ ] **Step 2: Run tests, verify failure.**
- [ ] **Step 3: Implement.** Stack holds the responder and a `gatewayNS` string the Runtime reads when writing resolv.conf (plumb via the existing Stack→Runtime relationship; an atomic/getter is enough). Listen address: `net.JoinHostPort(cfg.Net.Resolved().GatewayIP, "53")`. Lookup func: `rt.ContainerIP`. Upstreams: native → parse nameserver lines from `pickNative()` output; VM → `{"1.1.1.1:53","8.8.8.8:53"}`. `ContainerIP` reads the runtime's existing container records (find where Create stores name and the allocated IP; return only when state is running). Native mode: `backend_native_linux.go:25` passes `DNSAliases` from daemon config into StackConfig, and NewStack calls SetDNSAliases itself when non-empty.
- [ ] **Step 4: Run package tests + full engine suite.** `go test -tags containers_image_openpgp ./internal/...` and `GOOS=linux go vet -tags containers_image_openpgp ./...`.
- [ ] **Step 5: Commit** `feat: container DNS aliases in the agent stack (tain-136)`.

### Task 3: Configure RPC — daemon→agent alias delivery in VM mode (cyber-stack)

**Files:**
- Modify: `internal/proto/agent.proto` (+ regenerate: find the repo's proto generation target — `grep -rn protoc Makefile` / `go:generate` — and use it), `internal/agent/server.go` (handler), `internal/daemon/client.go` (AgentClient method), `internal/daemon/daemon.go` (call site next to the SyncClock call ~line 621)
- Test: `internal/agent/server_test.go` (extend)

**Interfaces:**
- Consumes: Task 2's `Stack.SetDNSAliases`.
- Produces proto:
  ```proto
  rpc Configure(ConfigureRequest) returns (ConfigureResponse);
  message DNSAlias { string domain = 1; string container = 2; }
  message ConfigureRequest { repeated DNSAlias dns_aliases = 1; }
  message ConfigureResponse {}
  ```
  and `func (c *AgentClient) Configure(ctx context.Context, aliases map[string]string) error`.

- [ ] **Step 1: Write the failing test.** `TestConfigureSetsAliases`: call the agent server's Configure with `{{Domain:"tainer.me",Container:"edge"}}`, assert the stack received `{"tainer.me":"edge"}` (seam: the server already holds the stack; a fake/recording stack interface if one exists, else assert via a small getter).
- [ ] **Step 2: Run, verify failure** (after proto regen so it compiles).
- [ ] **Step 3: Implement.** Daemon: where SyncClock runs after agent (re)connect, also call `Configure` with the daemon's alias map when non-empty; on `codes.Unimplemented` log `"agent predates dns aliases; container DNS unchanged"` and continue. Called on every reconnect (agent restarts lose state).
- [ ] **Step 4: Run engine suite + linux vet.**
- [ ] **Step 5: Commit** `feat: Configure RPC carries dns aliases to the VM agent (tain-136)`.

### Task 4: Daemon flag `-dns-alias` (cyber-stack)

**Files:**
- Modify: `cmd/cyberstackd/main.go` (flag + plumbing to both backends)
- Create: `cmd/cyberstackd/dnsalias.go` + `cmd/cyberstackd/dnsalias_test.go` (parse helper, so it's testable)

**Interfaces:**
- Consumes: Task 2's StackConfig field (native), Task 3's daemon-side alias map (VM).
- Produces: `func parseDNSAliases(vals []string) (map[string]string, error)` — each val `domain=container`, both non-empty; duplicates: last wins.

- [ ] **Step 1: Write the failing tests.** `TestParseDNSAliases`: `["tainer.me=tainer-router-web"]` → map; `["bad"]` → error; `[]` → empty map, nil error.
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement.** Repeatable flag via a small `flag.Value` (append). Help text: `"answer DNS for this domain (and subdomains) with the named container's IP inside container networks; repeatable, domain=container"`. Wire: native backend → StackConfig.DNSAliases; VM backend → the map Task 3's connect hook sends.
- [ ] **Step 4: Run engine suite; build darwin + `GOOS=linux go build ./...`.**
- [ ] **Step 5: Commit** `feat: -dns-alias flag (tain-136)`.

### Task 5: tainer passes the alias; docs (tainer core)

**Files:**
- Modify: `pkg/tainer/runtime/runtime.go:189-197` (DaemonArgs), its test (find `DaemonArgs` in `pkg/tainer/runtime/*_test.go`), `CLAUDE.md` (one line in Quick Context: pods reach each other and themselves via their public URLs), `docs/superpowers/specs/2026-10-31-linux-bringup-checklist.md` (stage 10: expected container resolv.conf is now `nameserver <bridge gateway>`; tainer.me names answered by the engine responder)

**Interfaces:**
- Consumes: `router.WebContainerName` (`"tainer-router-web"`, `pkg/tainer/router/router.go:19`) — if importing router into runtime creates an import cycle, use the literal with a comment naming `router.WebContainerName`, matching the router package's own cycle-avoidance precedent.

- [ ] **Step 1: Extend the DaemonArgs test**: args must contain the pair `-dns-alias`, `tainer.me=tainer-router-web`.
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement** in DaemonArgs. Doctor check: skip (spec leaves it optional; the acceptance test below is the real check).
- [ ] **Step 4: Run** `go test ./pkg/tainer/runtime/` then the full suite `go test ./...`.
- [ ] **Step 5: Commit** `feat: cross-pod DNS — containers resolve *.tainer.me via the router (tain-136)`.

### Task 6: Acceptance on this Mac (manual, run by the session)

No new code. Dev-loop per `project_tainer_dev_loop` memory (CYBERSTACKD env override; SIGTERM, never kill -9).

- [ ] **Step 1:** Build both: `cd cyber-stack && make build` (or the dev target the Makefile offers) and `cd core && go build -o /tmp/tainer-dev ./cmd/tainer`.
- [ ] **Step 2:** Restart the stack on the dev daemon: `pkill cyberstackd` (TERM), then start a pod with `CYBERSTACKD=<dev cyberstackd> /tmp/tainer-dev start` in a test project.
- [ ] **Step 3:** With two pods up (use existing projects, e.g. c5test + control-dev):
  `/tmp/tainer-dev exec <pod1> curl -fsSI https://<pod2-domain>` → `HTTP/2 200`, no cert flag needed (valid wildcard cert).
  Self-call: `/tmp/tainer-dev exec <pod1> curl -fsSI https://<pod1-domain>` → 200.
  Unrelated name: `/tmp/tainer-dev exec <pod1> getent hosts example.com` → resolves (forwarding works).
- [ ] **Step 4:** Host unaffected: `curl -fsSI https://<pod2-domain>` from the Mac → 200; `tainer doctor` clean.
- [ ] **Step 5:** Merge both branches to main (fast-forward per branch workflow). Release (CyberStack 0.7.4 bump + tainer 1.6.5 channel release) is driven with the user after acceptance, not part of this plan.
