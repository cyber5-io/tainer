# Cross-pod DNS: *.tainer.me resolves to the router inside containers

Ticket: tain-136. Repos: cyber-stack (mechanism), tainer (policy + checks).

## Intent

A pod must be able to reach a sibling pod on the same machine by its public
URL (`https://app2.tainer.me`) from inside its containers, behaving exactly
like an external visitor: same edge, same TLS certificate, same routing. The
first consumer is a Lighthouse pod that audits other pods over HTTP(S), but
the fix is general.

## The problem today

Containers resolve `*.tainer.me` through public DNS (VM mode bakes
`1.1.1.1`/`8.8.8.8` into resolv.conf; native mode follows the host's
upstreams), and the public `tainer.me` wildcard answers `127.0.0.1`. Inside a
container, 127.0.0.1 is the pod's own loopback — so every cross-pod request,
and every pod self-call by public URL (WordPress cron), dead-ends in the
calling pod.

Meanwhile the path that would work is one hop away: the router
(`tainer-router-web`, a caddy holding the wildcard `*.tainer.me` certificate,
terminating TLS and reverse-proxying by hostname to each pod's web container
on :80) lives on the same bridge (`cs0`) as every pod container. Only DNS is
wrong.

## Goals

- From any container, `curl https://<pod>.tainer.me` reaches that pod through
  the router, with the real wildcard cert validating — on macOS (VM mode)
  and Linux (native mode) alike.
- New pods work with zero per-pod bookkeeping (the router config already
  tracks pod lifecycle; DNS points at the router, not at pods).
- Pod self-calls by public URL start working (same mechanism).
- Traffic stays on the bridge: no hairpin through gvproxy/the host, so
  latency-sensitive callers (Lighthouse) measure the real app.
- Works offline (no dependency on public DNS for tainer.me names).

## Non-goals / anti-goals

- No change to inter-pod network isolation (containers on cs0 can already
  reach each other by IP; this feature neither widens nor narrows that).
- No per-pod DNS policy, no blocking a pod from resolving another.
- No IPv6/AAAA support beyond not breaking it (see Decisions).
- The host-side resolver path (`/etc/resolver/tainer.me` → host responder)
  is untouched.
- Anti-goal: baking tainer product names into the engine. The engine gains a
  generic mechanism; tainer supplies the names.

## Design

### Engine (cyber-stack): a generic DNS alias mechanism

1. **Daemon flag** `-dns-alias <domain>=<container-name>`, repeatable (or
   comma-separated). Generic: "answer A queries for `<domain>` and any
   subdomain with the current IP of the running container named
   `<container-name>`".
2. **Container-facing responder**: a second instance of the existing miekg
   responder (`internal/dns`), listening on UDP :53 on the bridge gateway IP
   (`Params.GatewayIP` — e.g. 10.113.0.1 native, 172.17.0.1 VM). In VM mode
   it runs in the agent (inside the VM, where the bridge lives); in native
   mode in the daemon. Both are root, so :53 binds.
3. **Answer logic**, per query:
   - Aliased domain (apex or any subdomain), qtype A: look up the alias's
     container by name; if running, answer its IP with TTL 5s. Lookup is per
     query (cheap, and survives router recreation); no cache invalidation
     machinery.
   - Aliased domain, container not running: forward upstream (public DNS
     answers 127.0.0.1 — today's behavior, graceful degradation).
   - Aliased domain, qtype AAAA: empty NOERROR (prevents IPv6 fallback
     races; my call).
   - Everything else: forward to the upstreams containers use today — VM
     mode `1.1.1.1`/`8.8.8.8`, native mode the `pickNative` selection
     (systemd-resolved aware). Plain UDP forward with a short timeout and a
     second upstream as fallback.
4. **resolv.conf**: `writeContainerResolvConf` writes
   `nameserver <GatewayIP>` in both modes (replacing the public resolvers /
   host-upstream copy). The existing upstream-selection logic moves behind
   the responder instead of into the container. Written at container start,
   as today.
5. **No aliases configured** → responder still runs and purely forwards
   (keeps resolv.conf uniform), or daemon skips it and writes the old
   resolv.conf — builder's choice, but the flagless path must behave exactly
   as today.

### tainer (policy)

6. When spawning cyberstackd (`pkg/tainer/runtime/runtime.go`), pass
   `-dns-alias tainer.me=tainer-router-web`. The router container name is
   already a constant in `pkg/tainer/router` (`WebContainerName`).
7. **Doctor check**: from the host, confirm the daemon carries the alias
   (surface it in an existing info/status endpoint if one fits, else skip —
   minor, builder's call). The authoritative end-to-end check stays
   `tainer exec <pod> curl -fsSI https://<other>.tainer.me`.
8. Docs: note in the README/CLAUDE.md that pods reach each other and
   themselves via their public URLs.

### Constraints

- The engine mechanism must carry no tainer names; `tainer.me` and
  `tainer-router-web` appear only in the tainer repo. (The engine's existing
  host responder and pf client keep their hardcoded `tainer.me` for now;
  migrating them onto the alias map is optional follow-up, not in scope.)
- A daemon started without the flag must behave byte-for-byte as today.
- VM mode: the alias list must reach the agent through the existing
  daemon→agent config channel, whatever that is (builder discovers; if the
  agent takes boot params, extend those).
- Old agent / new daemon (or vice versa) during an upgrade window must not
  crash — unknown config is ignored.

## Testing

- Engine unit tests: responder answers alias apex + subdomain with the
  container IP; TTL 5s; AAAA empty NOERROR; unknown names forwarded;
  stopped/missing alias container forwards; flagless daemon unchanged.
- tainer unit test: spawn args include the alias flag.
- Manual acceptance on this Mac (two pods app1, app2):
  `tainer exec app1 curl -fsSI https://app2.tainer.me` → 200, valid cert;
  same for a pod calling itself; host browsing unaffected; `tainer doctor`
  clean.
- Linux native path: compile-gated now, exercised on laptop day (bring-up
  checklist stage 10 covers resolv.conf variants — this design changes that
  stage's expectations: containers now get `nameserver <gateway>`; update
  the checklist).

## Release

CyberStack version bump (0.7.3 → 0.7.4) bundled into tainer 1.6.5 via the
normal channel (make release → publish-channel → promote).

## Left to the builder

- Flag parsing details (repeatable flag vs comma list) and internal plumbing
  shape.
- Where the forwarder's upstream list lives (reuse `vmResolvConf` constants
  and `pickNative`).
- Whether the responder runs always-on or only when aliases exist (point 5).
- The daemon→agent transport for the alias list in VM mode.
- Optional cleanup: `WriteDnsmasqConf`/`DnsmasqConf()` in the tainer router
  package are vestigial (nothing starts dnsmasq) — may remove if touched.
