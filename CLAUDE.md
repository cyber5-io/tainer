# Tainer

The fresh-build tainer, replacing the podman fork. **The rebuild is complete**: `dev/v1` merged to `main` on 2026-10-30 (tag `v1.3.0`) and the old podman-fork tree was removed — it is preserved on the `legacy-archive` branch (read-only reference; never develop against it).

## Quick Context

- **Owner**: Cyber5 IO (cyber5.io) — UK company
- **License**: BSL 1.1 (the podman-inherited tree on `legacy-archive` is Apache 2.0)
- **Module path**: `github.com/cyber5-io/tainer`
- **Engine**: CyberStack (separate repo at `/Users/lenineto/dev/cyber5-io/cyber-stack`, private). Tainer talks to `cyberstackd`'s Docker-compatible Unix socket; users never see "VM" or "engine" in the UX.
- **Cross-pod URLs** (from 1.6.5): pods reach each other and themselves via their public `*.tainer.me` URLs; tainer starts cyberstackd with `-dns-alias tainer.me=tainer-router-web`, so the engine's DNS answers those names with the router container's IP.
- **Hypervisor**: Apple Virtualization.framework on macOS (via vfkit), wrapped by cyberstackd. Linux runs containers natively (no VM). Windows TBD.
- **Task tracker**: TAIN project in the Cyber5 Tracker (ops.cyber5.io; local dev instance at the `cyber5-ops` tainer project, `/Users/lenineto/dev/websites/cyber5.io/ops`). Jira is retired — tasks were migrated 2026-07-24 keeping their numbers (`tain-1`…`tain-97` carry the original Jira payload in `jira_raw`). Create/update tasks via `POST`/`PATCH /api/v1/tracker/tasks` against **ops.cyber5.io (prod), never the dev instance**, with the production `OPS_API_TOKEN` bearer — it lives in the ops site's `app/.env` on the Enhance server (ask Leni for it; the token in the local `ops/app/.env` is the dev instance's and prod rejects it). Read boards via `GET /api/v1/tracker/tasks?project=TAIN` with the same bearer.
- **Current version**: 1.7.1 (CyberStack 0.7.7, control image 1.0.15). 1.7.1: Linux self-update — latest.json grows a linux block (own version, per-arch deb url+sha256); tainer update core on Linux downloads the deb and installs via pkexec, and the menu note becomes a click-to-update button; publish-channel merges the linux block and tolerates re-runs. 1.7.0: the delete overhaul — tiered `tainer delete` (forget/clean/nuke) from CLI and dashboard, a clean starts a stopped pod to export its database first, running containers stop gracefully before removal, and a pod whose folder is gone gets an honest dashboard banner with a Forget-only modal; `tainer status` names the pod's folder; new-pod wizard appends the pod name to picked folders and keeps typed names legal; pod facts share one right edge with copy icons for domain and path; pod starts/stops no longer cut live streams through the router (caddy `stream_close_delay 12h`); gateway grew delete + pod-locations endpoints (CS 0.7.7). (1.6.9 was a local-only build during this wave, never published.) 1.6.8: gateway identity fix — on native Linux the control gateway's CLI children now run as the operator (SO_PEERCRED-learned uid), not root, and the control-ensure hook is a no-op when the daemon is root; fixes the dashboard self-destruct after browser login (tain-142). 1.6.7: Linux bring-up fixes — image uid-collision fix (tainer-images + control 1.0.7 rebuild), sshpiperd pinned v1.5.4, systemd activation-env scrub, HOME fallback, control-file ownership handover via socket peer credentials, Linux-aware doctor. 1.6.6: `runtime.packages` in tainer.yaml — declared OS packages kept installed in the app container (check-then-install at start, warn-only). The update channel is live on get.tainer.dev (`latest.json` + `releases/<v>/` — one full pkg per release, no separate menu pkg); a release is `make release` (settings in untracked `release.local.mk`; auto-summarised notes are poor — pass `RELEASE_NOTES` to `make release-files`) then `make publish-channel` (pushes latest.json + the pkg asset to the `tainer-get` repo); deploying is `scripts/promote vX.Y.Z` in `../tainer-get`, which moves its `live` tag and Enhance redeploys get.tainer.dev. 1.5.5/1.5.6 highlights: pod settings editable from the dashboard and `tainer config set`, `tainer update core` with download progress, menu updates badge + own spinner + "Check for updates", holding page on my.tainer.me while the dashboard starts. Highlights by release: **self-contained control pod**, **account sign-up and password reset** (`tainer signup`, `tainer password-reset`), **pod previews** and the fix for updates failing on often-restarted pods (tain-101) in 1.4.0 (specs dated 2026-11-05 and 2026-11-07); **smart pods** in 1.2.0 (one absolute budget per pod — nano 512M/1cpu … xxl 16G/8 — on a shared cgroup `tainer-<project>`, containers burst within it; spec `docs/superpowers/specs/2026-07-23-smart-pods-design.md`); **hands-free pkg upgrades** in 1.2.x; **auto-renewing tainer.me certs** (certsync ← get.tainer.dev), **react app role** and the **svelte type** in 1.3.0 (specs dated 2026-10-30).

## Architecture

```
Host:
  tainer CLI           (short-lived, per command — this repo)
  cyberstackd          (long-lived daemon, spawned by tainer on first use — cyber-stack repo)
    |
    +-- VM (managed by cyberstackd)
          cyberstack-agent  (long-lived, in-guest)
          crun              (short-lived, per container)
```

- `tainer` CLI talks to `cyberstackd` over a Unix socket exposing the Docker Engine API.
- `cyberstackd` lives at `/opt/tainer/bin/cyberstackd` (signed + entitled, bundled in the tainer .pkg).
- The boot disk and agent ship alongside (paths TBD during Step 11 of the rebuild plan).

## Reference plan

The rebuild is governed by [`docs/superpowers/specs/2026-04-23-tainer-rebuild-cyberstack-design.md`](./docs/superpowers/specs/2026-04-23-tainer-rebuild-cyberstack-design.md). It was briefly retargeted to 0.9.0 mid-rebuild (Step 8 design) but shipped as **1.0.0** — the rebuild milestone itself. CyberStack steps 1-4 shipped as `v0.1.0`–`v0.4.0` (see status notes in the spec); steps 5-12 landed as tainer 1.0.0. The smart-pods capstone — originally deferred pending engine support — **shipped in tainer 1.2.0 / CyberStack 0.7.0** (see the 2026-07-23 smart-pods spec + plan).

Each milestone gets a plan in `docs/superpowers/plans/` written via the `superpowers:writing-plans` skill, executed via `superpowers:subagent-driven-development` or `superpowers:executing-plans`.

## Supported Project Types

wordpress, php, nodejs, nextjs, nuxtjs, nestjs, react, svelte, sveltekit, kompozi. react and svelte are the SPA types (`StaticBundle` in the typespec): caddy serves the built bundle (`TAINER_BUILD_DIR`, default `dist`, override via `runtime.build-dir`), and the app role is an sshd + node-tooling workbench outside the request path (TAIN-98). sveltekit (alias kit) is the server-side svelte type — nextjs shape: caddy proxies to the SvelteKit dev server.

## Branch Workflow

- `main` is the development and release branch (since the 2026-10-30 rebuild merge, tag `v1.3.0`).
- Feature work: branch from `main` (named after the Tracker task, e.g. `TAIN-98-react-app-role`), merge back fast-forward, tag releases from `main`.
- `legacy-archive` holds the pre-rebuild podman-fork tree (with `legacy/` intact) — read-only reference.
- `dev/v1` is retired (fully merged); safe to delete once nothing external references it.

## Coding Standards

- Follow Go community conventions (gofmt, golint, go vet clean).
- Use `Containerfile` (not Dockerfile) for project type images — but cyberstackd accepts either via the Docker API.
- User-facing CLI output never says "podman", "docker", or "engine". Tainer is the only product surface.
- No Co-Authored-By or AI mentions in commits.

## Copy voice (all user-facing text, every tainer repo)

tainer talks like a sharp friend who happens to run your infrastructure: smart, warm, a little playful, never mechanical. Reference lines that hit the mark: "Mission control for your projects", "Paused while you read", "Check your email: we've sent a confirmation link — it brings you back here."

- Write to "you", in plain English. Name the benefit, not the mechanism: "Renews itself" beats "auto-renewal enabled".
- Precision is for problems. When something is broken, be exact — paths, codes, the command that fixes it. When everything is fine, be brief and human; nobody reads a green status twice.
- One wink per screen is charm; one per line is noise. Put the humour where the user pauses (empty states, waits, success moments), not in dense status grids.
- Happy-path copy never exposes plumbing: no socket paths, no uids, no internal names.
- Marketing punch means confidence, not exclamation marks: short verbs, concrete outcomes ("Push sites live", "Start and stop with one click").
- Read new copy aloud as if replying to a customer. If it sounds like a server inventory, rewrite it.
- Release notes (`RELEASE_NOTES` → get.tainer.dev `latest.json` → the dashboard's update card) are copy too: one or two short sentences, user-visible benefit first, no platform internals. They render in a small card next to an Update button, not in a changelog. `release-files.sh` ships only the first paragraph and refuses one over 220 characters, so full notes can be pasted — the card line is the paragraph before the first blank line.

## Related Repos

- **CyberStack** (engine): `/Users/lenineto/dev/cyber5-io/cyber-stack`
- **Kompozi** (CMS): `/Users/lenineto/dev/cyber5-io/kompozi`
- **tainer.dev** (website): `/Users/lenineto/dev/websites/tainer.dev/app/`
- **tainer-images** (project type images): `github.com/cyber5-io/tainer-images`

## Open handoffs

- `docs/handoff/2026-09-08-dev-pod-resilience.md` — dev-pod bugs found while building cyber5-io-comms. Still open, on the live tracker: the node-app dev server is OOM-killed and never restarted (`tain-107`, tainer-images); `pod.size` changes ignored for existing pods (`tain-108`, tainer — the 1.5.x manifest-hash recreate may already cover it, verify). Fixed in 1.4.0: busy-mount destroy. (The handoff doc's old tain-99/100/101 numbers were on the retired dev tracker; the live tracker reused them for other tasks.)
