# Pod delete, destroy semantics, and the settings tab

**Status:** draft for review
**Repos:** core (CLI, menu app), tainer-control (dashboard)
**Research:** the full artifact inventory behind this design was captured from the
code on 2026-12-17 (destroy.go, initcmd.go, start.go, registry, router, secrets);
its key facts are restated inline so this document stands alone.

## Intent

Three user-reported gaps, one coherent fix:

1. `tainer destroy` unregisters the pod, so it vanishes from the dashboard while
   the menu app keeps showing a stale row. Leni's ruling: **destroy should not
   remove the pod** — it tears down the containers and nothing else. A destroyed
   pod stays listed everywhere, as stopped, and starts again from any surface.
2. There is **no way to actually delete a pod**, and the closest thing —
   `destroy --nuke` — is a hazard: it `os.RemoveAll`s every entry of whatever
   folder it resolves to, resolving by *walking up from cwd to the first
   tainer.yaml*. A manifest in ~/Documents means Documents gets emptied.
3. The pod's **disk location is shown nowhere**, and the settings tab's info
   cards mirror tainer.yaml's file structure instead of how a person thinks
   about their pod.

## Goals

- `destroy` = remove the pod's containers, keep everything else: registration,
  pod id/port pins, files, secrets. The pod stays visible and startable.
- A new `tainer delete` with three tiers, mirrored in the dashboard.
- Deletion is **whitelist-based**: it removes artifacts tainer knows by name,
  never "everything in the folder", never the folder itself, never an entry it
  doesn't recognise.
- The pod's path visible in the dashboard settings tab, and the settings cards
  reshaped into a Pod card and a Runtime card.
- The menu app drops rows that leave the registry (today nothing ever removes a
  row — the original "stale pod after destroy" sighting).

## Non-goals

- No change to `stop` (containers stay, stopped).
- No backup/restore changes beyond deleting the local per-pod config copies.
- No migration UI; CLI flags that disappear just error with the replacement.

## Anti-goals (what would make this a failure even if it "works")

- **The Documents scenario.** A pod created by accident in a folder full of
  unrelated user files must be deletable without touching those files or the
  folder. Any design that enumerates a directory and deletes what it finds is
  wrong, whatever its guards.
- A destructive operation that resolves its target by walking up the directory
  tree.
- A delete that silently skips cleanup and leaks router/secrets state (today's
  destroy leaks the Caddyfile site block and the sshpiper entry).

## Design

### 1. destroy keeps the pod

`pkg/tainer/pod/destroy.go` default mode stops removing the registry entry and
the slots entry. destroy = force-remove the pod's containers (by the
`tainer.pod` label) + rebuild the router config so the domain stops routing
(today it keeps routing until some other pod starts or stops). Nothing else.
Copy for the CLI result says what it did and that `tainer start` brings the pod
back.

`--clean` and `--nuke` move to `tainer delete` (Leni's ruling): they are
delete's tier flags now, not destroy's. `destroy --clean` / `destroy --nuke`
error with one line pointing at `tainer delete --clean` / `tainer delete
--nuke`. (`--keep-images` — already a no-op — goes too.)

The stale-registration work from 1.6.9 (doctor warn + destroy fallback for a
registered pod whose folder is gone) is unaffected: "registered, folder gone"
stays the anomaly; "registered, no containers" is now just a stopped pod.

### 2. `tainer delete <name>` — three tiers

Target resolution: **registry only.** `delete` takes a registered pod name (or,
with no argument, the registered pod whose path is exactly cwd). It never walks
up. The project folder is the registry's path, full stop. A registered pod
whose folder is gone gets tier 1 semantics regardless of the tier asked for
(there is nothing else left to delete) — same spirit as the destroy fallback.

The tier is the flag (Leni's ruling): bare `tainer delete <name>` is tier 1,
`tainer delete --clean` is tier 2, `tainer delete --nuke` is tier 3 — the
spellings users already know from destroy, now living where they belong. Each
invocation confirms its own tier (Mac-app-quality copy naming exactly what goes
and what stays, the pod's path shown); `--nuke` additionally requires typing
the pod's name. `--yes` skips confirmation; non-TTY (and `--nuke` under
`--json`) requires `--yes`, as nuke does today. JSON output lists what was
removed and what was kept.

The tiers, built strictly from the artifact inventory:

**Tier 1 — bare `delete`** ("leave the files; tainer just forgets the pod"):
- containers force-removed (a pod can't run unregistered), router config
  rebuilt + reloaded
- `projects.json` entry, `slots.json` entry
- `~/.config/tainer/backups/<name>/` (the local config-copy folder)
- the pod's path removed from `control-dev.json` approvals
- `~/.config/tainer/router/sshpiper/<name>/`
- files in the project folder: untouched, including tainer.yaml. (`tainer init`
  over the folder re-adopts it; this is the "free the name" path that destroy's
  unregister used to serve.)

**Tier 2 — `--clean`** ("delete the pod, keep your data"):
- **First, the export:** for a pod with a database role, the DB is dumped as a
  SQL file into `data/` before anything is removed (exec a dump in the db
  container; naming and mechanics are the builder's). If the dump cannot be
  made — engine unreachable, containers already destroyed — `db/` and the
  secrets file are KEPT instead and listed as kept, with one line saying to
  start the pod and run `delete --clean` again for the export. Tier 2's promise
  is "your data survives", and a dump that didn't happen never justifies
  deleting the only copy.
- Then tier 1, plus tainer's scaffolding in the project folder: `tainer.yaml`,
  `tainer.yaml.v1.bak`, `.tainer.local.yaml`, `.tainer-authorized_keys`,
  `.tainer.local.staging`; tainer's exact appended `.gitignore` lines (the file
  itself only if nothing else remains in it); plus `app/`, `db/`, `.env`,
  `app/.env`, nodejs starter files, and the secrets file
  `~/.cyberstack/tainer/secrets/<name>.env` (once the dump is in `data/`, the
  credentials have nothing left to unlock).
- KEPT: `data/` — now holding uploads/content *and* the SQL export. Rationale
  (Leni's ruling): source comes from the repo; deleting the pod means the app
  goes; the data, complete and readable, is what survives.

**Tier 3 — `--nuke`** ("delete everything"):
- Tier 2 minus the export (everything goes anyway), plus `data/`. `.git/` is
  removed only when tainer recorded creating it (wizard git-init; see
  provenance below) — never otherwise.
- NEVER: the project folder itself, or any entry in it not on the list above.
  A final listing of the folder after deletion is shown/returned, so leftovers
  (the user's stray files) are visible, with copy that says the folder and
  those files were left alone — that is the feature, not a failure.
- A pod with a pushed live site (`live.domain` set) keeps serving after local
  deletion; the tier-3 confirmation says so in one honest line (live teardown
  stays out of scope).

Deletion of each artifact is by exact path; a missing artifact is skipped
silently; a failure to remove one is reported per-item and does not abort the
rest. The summary (CLI and JSON) names what was removed and what was kept.

**Engine unreachable:** delete is best-effort end to end. It attempts engine
cleanup the way destroy does (AutoStart), but an unreachable or failing engine
does not block the rest of the tier — the registry, files and router state
still go (except tier 2's db-export guard above: no dump, no `db/` or secrets
removal), the summary says the containers could not be removed, and doctor
gains a check for orphaned containers (a `tainer.pod` label with no registry
entry) with `--fix` removing them. So the ghost-pod class this spec kills
cannot re-enter through a broken engine, and a user can always forget a pod.

### 3. Provenance going forward

init and start currently decide created-vs-adopted in memory and drop it. From
this change on, the registry entry records `created: [...]` — the artifact
names tainer actually created for this pod (`app/`, `data/`, `db/`, `.env`,
`app/.env`, `.git/`, starter files). **The record is written exactly once, at
registration (init or adopt), as a complete statement; start never appends to
it.** Record presence is binary: the key exists (post-provenance pod, record
governs) or it doesn't (pre-provenance pod, full whitelist governs). A folder
start later recreates keeps its init-time classification. Tiers 2 and 3 use the
record when present: an *adopted* `.env` or `app/` (pre-existing before
`tainer init` — the user's own files, not tainer's scaffolding) is kept and
listed as kept, even under `--nuke`. Pods registered before this change have no
record; for them the full whitelist above governs (the confirmation shows the
exact list either way, so the user approves specifics, not a concept). `.git/`
has no fallback: no record, no deletion.

### 4. Dashboard (tainer-control)

- **Reveal:** the Delete control is hidden until the reveal chord is held —
  ⌘⌥ on Mac, Ctrl+Alt on Linux/Windows — and hides again when released. It
  lives in the pod's settings tab. This is the house pattern for dangerous
  options from Cyber5's other apps; tainer-control has no implementation yet,
  so this spec is its reference definition in tainer.
- **Safe button:** the revealed button is a safe button — first click arms it
  (the label changes to a confirm form and it visibly counts down), a second
  click within 4 seconds fires; no second click and it disarms back to rest.
  Arming never acts by itself. Firing opens the modal.
- **Modal:** the three tiers as radio choices with the same copy voice as the
  CLI prompt, the pod's path displayed, tier 3 requiring the pod's name typed.
  The modal's primary action calls the gateway (`POST /v1/cli/delete`, which
  must join the gateway's allow-list in cyber-stack) with the matching flags +
  `--yes`, then the stack store reconciles — the existing `reconcile()` already
  drops rows the list no longer names.
- The destroyed-pod listing bug needs no dashboard change: with destroy keeping
  the registration, the pod remains in `tainer list --json` and the dashboard
  renders it as stopped, faithfully, as it already does.

### 5. Menu app row removal

The menu's `fold` merges watch events and list refreshes but never removes a
row. Fix: each `list --json` refresh replaces the set of registry-backed rows —
a name absent from the list (and not carried by a live watch event) leaves the
model. This covers delete (all tiers), and the original stale-row sighting.
The menu app does NOT grow a delete control: the tray window is the wrong
surface for a three-way destructive choice; its Manage action already opens the
dashboard, where delete lives. (Controller's call — flagged for Leni.)

### 6. Path exposure and the settings cards

- `tainer config --json` gains a top-level sibling field `path` (the project
  directory) next to `project` — NOT inside the `project` map, which the
  dashboard mirrors into cards and into the "Show tainer.yaml" block.
  `tainer list --json` already carries `path`.
- Settings tab reshape (PodDetail/pod-detail.ts): the per-manifest-section
  cards give way to two curated cards:
  - **Pod** (2/3 width): type, domain, **Pod Size**, **Path** (full path +
    copy button), **Packages** (runtime.packages).
  - **Runtime** (1/3): database type, node/PHP version, build dir, live
    domain — the moving parts.
  - Any other manifest sections a pod carries keep rendering as cards after
    these two, unchanged (nothing a user wrote in tainer.yaml disappears).
- The delete modal shows the same path (you deserve to see what folder you're
  acting on).
- The interactive "Change settings" card is untouched.

## Constraints

- Copy voice everywhere per core/CLAUDE.md; the confirmation prompts are copy,
  not plumbing. The reveal chord and safe button follow the house pattern from
  Cyber5's other apps; the definition in §4 is tainer's first implementation,
  built reusable (one component) since more destructive controls will want it.
- The gateway allow-list change lives in cyber-stack (`controlapi/server.go`
  `allowedCommands`); through the gateway, delete is always called with
  `--yes` and the tier flag the modal chose (bare = tier 1) — never
  interactive.
- `destroy` keeps refusing the pinned control pod; `delete` refuses it too
  (same guard).
- Development against the control-dev pod (devmy.tainer.me) with local tainer
  binaries; ships with the next core release + control image.

## Left to the builder

- Exact prompt/modal copy (within voice), the per-item removal report's shape
  in JSON, test layout.
- The tier-2 DB export's mechanics: which dump command per database role, the
  SQL file's name in `data/`, and how a failed dump is detected.
- Where the `created:` provenance list lives in the projects.json schema and
  its forward-compatibility handling.
- The menu app row-removal mechanics inside `fold`/listrefresh (whatever keeps
  the existing tests' semantics for live events).

## Rulings (Leni, 2026-12-17)

1. Tier 2 keeps `data/` only, and exports the DB as a SQL file into `data/`
   first; source comes from the repo, the app goes with the pod.
2. No delete control in the menu app; Manage opens the dashboard.
3. `--clean`/`--nuke` move from destroy to delete: bare `delete` = tier 1,
   `--clean` = tier 2, `--nuke` = tier 3. On destroy they error, pointing at
   their new home.
4. destroy rebuilds the router config.
5. Best-effort delete when the engine is unreachable; doctor gains the
   orphaned-container check + `--fix`.
6. Provenance is init-time-only and binary; start never appends.
7. Tier 3's confirmation notes a pushed live site keeps serving — `tainer
   delete` is for the dev environment only.
8. House pattern (⌘⌥/Ctrl+Alt reveal, 2-click 4s safe button, modal) as
   defined in §4 — tainer's first implementation of the house language.

## Remaining controller calls — flag on review

1. If tier 2's DB export cannot run (engine down, containers gone), `db/` and
   the secrets file are kept and listed as kept, with a retry hint — the dump
   never gets skipped silently.
2. Provenance guards tier 2 as well as tier 3: an *adopted* `app/` or `.env`
   (the user's own pre-existing files) is kept and listed, even under
   `--nuke`.

## Addendum (2026-12-18): where new pods live

Field testing 1.6.9 surfaced a pre-existing hazard, sibling to this spec's
Documents scenario: the dashboard's New Pod wizard sends `tainer init <type>
<name>` with no directory, the gateway runs CLI children with `cmd.Dir` set to
the operator's home, and init creates the pod in its cwd — so every pod created
from the dashboard or menu landed at `$HOME` (observed live: `Created at
/Users/lenineto/tainer.yaml`). Three-layer fix, ruled by Leni:

1. **`tainer init --dir <path>`** — inits there, creating the folder (and
   parents) if missing. Without the flag, init keeps today's cwd behaviour:
   a terminal user cd's first; the dashboard can't, so it always passes
   `--dir`.
2. **Init guard** — init refuses to make the project folder `$HOME` itself,
   or anything that is or contains the tainer config dir or `~/.cyberstack`
   (the delete fence's mirror). The error suggests `--dir` or cd'ing into a
   project folder. A *child* of `$HOME` is of course fine.
3. **The wizard gets a real folder picker.** Selecting a folder puts its full
   path in a text field; the user can keep typing to extend it (`/path/to/dir`
   + typing `/test` → `/path/to/dir/test`) and create the pod there. The field
   prefills `<default-dir>/<pod-name>`.
4. **`default-dir` host setting** — set once, used for every prefill.
   Defaults to `$HOME`. Lives in a new host-level settings store
   (`~/.config/tainer/settings.json`), readable/writable from the CLI and
   surfaced in the dashboard's settings panel.

Mechanism for the picker (controller's call — a browser cannot read host
paths, remote dashboards included): a new read-only listing command, `tainer
folders <path> --json`, returning the subdirectories of an absolute path
(directories only, dot-folders skipped, operator permissions; errors for
non-dirs). It joins the gateway allow-list and the dashboard relay like every
other command — no new exposure beyond the already-allowed `exec`. The wizard
renders it as a navigable folder browser feeding the path field.

Controller calls to check on review: command spellings (`tainer folders`,
`tainer settings get|set default-dir`), settings file name/shape, dot-folders
hidden, picker starting at `default-dir`.
