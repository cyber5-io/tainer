# Tainer Settings Backup — design

Status: DRAFT for Leni's review (2026-12-05).
Companion spec: `2026-12-05-signed-out-funnel-design.md` (the funnel whose
welcome screen names this backup as an account benefit). Ship both in the
same tainer release so the welcome screen's claims are true on day one.

## Intent

An encrypted cloud backup of tainer's own settings, per computer, attached
to the user's tainer account. The story it serves: you wipe your machine
(or it dies and is replaced by the same kind), reinstall tainer, log in,
and tainer offers to bring back this computer's settings. It is a backup,
not a live cross-machine sync: restoring targets the same computer, so
machine-specific state (network mode, project registrations) is correct to
include rather than a hazard.

This is also what makes the funnel's benefit line honest: "your settings
back up to your account" must be true when the welcome screen ships.

## Goals

- Everything tainer keeps for the user is backed up: machine-level files
  and the existing per-project config backups, secrets included.
- End-to-end encrypted: id.tainer.dev stores a blob it cannot read.
- Zero-effort steady state: quiet automatic pushes while logged in; no new
  required commands, no prompts.
- Restore is offered, never silently applied, and says what it brings back.
- Free-account feature; no plan gating.

## Non-goals (this phase)

- Live sync between two machines, or restoring machine A's backup onto
  machine B (the data model must not preclude it; the UI does not offer it).
- Backing up pod *data* (databases, site files). This is settings only —
  the accounts spec's "no per-user cloud storage of pod/project data"
  still stands; project config files are settings, site content is not.
- Backup browsing/management UI in the dashboard (a later dashboard page
  may list machines and timestamps; not built here).
- Linux/Windows. The design must not hard-code macOS, but v1 ships with
  the macOS client only (the ports are not landed yet).

## Anti-goals

- A recovery phrase, security questions, or any second secret the user
  can lose. The account password is the only unlock.
- Server-readable secrets. Never upload plaintext `.env` or private keys,
  not even transiently "for migration".
- Interrupting work. Backup failures are logged and surfaced in `doctor`,
  never as pop-ups or command failures: a failed backup must not fail the
  command that triggered it.

## What gets backed up

From `~/.config/tainer/` (the `config.BaseDir()` tree):

| Included | Why |
|---|---|
| `networks.json` | network mode choice (machine-specific, same machine restores correctly) |
| `projects.json` | project registrations and paths |
| `backups/` | the existing per-project config backups (`tainer.yaml`, `.env`, `.tainer-authorized_keys`, `.tainer.local.yaml`), plus `.git/config` when the project has one (added to `config.Backup`'s file list by this work; it carries the remotes that make re-materialized projects recoverable) |
| `keys/` | SSH keys (sshpiper host key, tainer_rsa) — restoring them keeps pod SSH identities stable |
| `templates/` | user templates, if any |

Excluded: `certs/` (re-fetched daily from get.tainer.dev), `control*`
state/log/lock files, `release-check.json`, `update-resume*`, `*.lock`,
`*.log`, `*.bak*`, the `welcomed` flags (a fresh install should welcome),
and `account.json` (the session must never round-trip through a backup).
The builder maintains this as an allowlist, not a denylist: only named
files/dirs are packed, so future state files are excluded by default.

Format: a tar of the allowlisted paths, compressed, then encrypted (below).
A one-byte-versioned envelope header on the blob so the format can evolve.

## Encryption

- A random 256-bit **data key** per user encrypts backups
  (XChaCha20-Poly1305 or age; builder's pick, standard library or
  filippo.io/age — no hand-rolled crypto).
- The data key is wrapped by a **KEK derived from the account password**
  with argon2id (parameters pinned in the spec constants; builder picks
  sane 2026 defaults and records them).
- The wrapped data key is stored server-side alongside the user record;
  the plaintext data key is cached locally (0600 file under
  `~/.config/tainer/`, or keychain — builder's pick, file is acceptable)
  so quiet backups never need the password.
- At login (CLI, and the dashboard login relayed through the host
  gateway), the client has the password in hand: it derives the KEK,
  unwraps (or first-creates) the data key, and refreshes the local cache.
  First-create is conditional on the server (create-if-absent on
  `PUT /v1/backup-key`), so two machines logging in concurrently cannot
  mint divergent data keys: the loser fetches and unwraps the winner's.
- **Already-logged-in users** (the existing base) have no password-in-hand
  moment until they next log in, so they get no backups until then —
  accepted, no prompts. `tainer doctor` and `tainer backup status` say
  plainly: "settings backup is off on this machine — run `tainer login`
  to turn it on". Nothing nags.
- Password **change**: no change surface exists anywhere today (tainer-id
  v1 is signup/login/reset only), and this work builds none. The rule is a
  requirement on the *future* password-change feature: whichever surface
  gains it must re-wrap the same data key with the new KEK so old backups
  stay readable, and must do the crypto client-side. Until then, the only
  password-recovery path is reset, below.
- Password **reset** (forgotten password): the data key is unrecoverable.
  The server deletes the wrapped key and marks stored backups stale; the
  next login creates a fresh data key and the restore screen says plainly
  that backups from before the reset can't be opened. Acceptable failure:
  the user is exactly where a fresh install would put them.
- **Key id, so stale clients can't orphan uploads.** Every data key
  carries a server-issued id, stored in the backup-key record and cached
  with the plaintext key. Every `PUT /v1/backups/{machine}` sends it; the
  server refuses (409 `key_mismatch`) when it doesn't match the current
  wrapped key. A machine still logged in after a password reset therefore
  stops pushing instead of silently replacing honest generations with
  blobs nothing can ever decrypt; the client surfaces the 409 in `doctor`
  and `backup status` as "log in again to resume backups".

## Machine identity

- Key: the hardware UUID (macOS `IOPlatformUUID`), hashed (SHA-256) before
  it leaves the machine — the server never sees the raw UUID.
- Label: the computer's hostname at backup time, sent alongside (inside
  the encrypted blob's metadata AND as a plaintext label so a future
  dashboard page can list machines without decrypting — the hostname is
  the one deliberately plaintext field).
- Surviving a wipe: the hardware UUID survives OS reinstall on the same
  hardware. If it ever doesn't match (new logic board, new machine), the
  restore offer simply doesn't appear; cross-machine restore is the
  non-goal above.

## When backups happen

- After settings-changing commands, when logged in and a data key is
  cached: `init`, `destroy`, `config set`, `network set`, and project
  config backup events (the existing `config.Backup` call sites). Push is
  debounced (one upload per few minutes at most) and runs best-effort in
  the command's background; failure logs to a state file and surfaces in
  `tainer doctor` as a warning, never breaks the command.
- On `tainer login`: an immediate backup (first) or restore offer (below).
- No daemon, no timer. A machine that runs no tainer commands pushes no
  backups.
- `tainer backup` (new, small): `tainer backup now` forces a push,
  `tainer backup status` shows last push time and result. JSON-capable
  like the rest of the CLI (added to the `tainer api` allowlist).

## Restore

- Trigger: after a successful `tainer login` (CLI or via the gateway),
  when the server holds a backup for this machine's hashed hardware UUID
  **and** the local tree looks fresh (no `projects.json` or an empty one).
  If local state exists, no offer — `tainer backup restore` exists for
  forcing it, and it refuses to overwrite without `--overwrite`.
- The offer names what it brings back ("settings for this computer backed
  up 2026-12-01: 4 projects, network mode, SSH keys") and requires a yes.
  In the menu-app flow the gateway relays the same offer to the dashboard.
- **Restore re-materializes projects** (Leni's decision, 2026-12-05): for
  each restored registration whose folder is missing, restore recreates
  the folder and seeds it from that project's backed-up config files
  (`tainer.yaml`, `.env`, `.tainer-authorized_keys`, `.tainer.local.yaml`).
  When a `.git/config` was backed up, restore runs `git init` there and
  installs it, so the remotes are wired and a `git pull` brings the code
  back. The restore summary says exactly that: config and remotes are
  back, the code comes from git (or the user's own file backup). A folder
  that already exists is never touched.
- Restore unpacks the allowlist only, refuses path traversal, and writes
  through temp files + rename. Files restore with 0600/0700 permissions.
- Caution for the builder: `registry.SelfHeal` prunes registry entries
  whose path lacks a `tainer.yaml`. It is uncalled today outside tests;
  nothing in this work may start calling it, or it would silently undo a
  restore whose project folders don't exist yet.

## Server side (tainer-id)

- `PUT /v1/backups/{machine}` — upload a blob (auth: access token).
  Enforces a per-blob size cap (8 MiB) and per-user total (10 machines ×
  3 retained generations). 413 / 429-style refusals with plain codes.
- `GET /v1/backups` — list: machine hash, label, size, created_at, stale.
- `GET /v1/backups/{machine}` — latest blob (or `?gen=` for an older one).
- `DELETE /v1/backups/{machine}` — remove a machine's backups.
- Wrapped-key endpoints: `GET/PUT /v1/backup-key` (the wrapped data key,
  set at first use, replaced on password change; deleted by password
  reset, which also marks the user's backups stale).
- Storage: Postgres `bytea` is fine at these sizes (settings tars are
  kilobytes to low megabytes); table `backups(user_id, machine_hash,
  label, generation, blob, created_at, stale)`. Keep the last 3
  generations per machine, prune on upload.
- Rate limit uploads per user (builder picks; generous — the client
  already debounces).

## What's left to the builder

- Exact crypto library and argon2id parameters (recorded in the code and
  this spec when chosen).
- Debounce interval, retry/backoff on failed pushes.
- Data-key cache location (file vs keychain) and its exact path.
- The restore "looks fresh" heuristic details and `tainer backup restore`
  flag surface.
- Wire format of the envelope header and blob metadata.
- Where the backup push hooks into existing command paths.

## Decisions made by Claude (flagged for Leni's veto)

- Password-wrapped key with reset-loses-backups semantics (no recovery
  phrase) — discussed and approved in conversation.
- Password change is out of scope (none exists today); the re-wrap rule
  binds the future feature that adds it.
- Existing logged-in users get no backups until their next login; doctor
  and `backup status` say how to turn it on, nothing prompts.
- Uploads carry a data-key id; the server 409s mismatches so a
  post-reset machine can't orphan or clobber generations.
- Hostname is the single plaintext label field.
- 3 retained generations, 10 machines, 8 MiB cap — sized by feel, cheap
  to change server-side.
- Restore only offered onto a fresh-looking install; manual command for
  everything else.
