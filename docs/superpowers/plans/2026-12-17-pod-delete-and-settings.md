# Pod delete, destroy semantics, and settings tab — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** destroy keeps the pod; a new three-tier `tainer delete` (bare / `--clean` / `--nuke`) that only ever removes artifacts tainer knows by name; pod path exposed in `config --json` and the dashboard; settings cards reshaped; delete reachable from the dashboard behind the house chord-reveal + safe-button pattern; menu app drops unregistered rows.

**Architecture:** core gains a registry provenance record (written once at init), a `pkg/tainer/pod` delete engine with a per-item report, and a thinner destroy. The dashboard calls delete through the existing CLI relay (gateway allow-list change in cyber-stack). All deletion is whitelist-by-exact-path; nothing ever enumerates a folder to delete its contents, and the project folder itself is never removed.

**Tech Stack:** Go (core, cyber-stack), SvelteKit/TypeScript (tainer-control).

**Spec:** `docs/superpowers/specs/2026-12-17-pod-delete-and-settings-design.md` — binding authority for every task.

**Repos:** Tasks 1–8 in core (this repo). Task 9 in `/Users/lenineto/dev/cyber5-io/cyber-stack`. Tasks 10–12 in `/Users/lenineto/dev/cyber5-io/tainer/tainer-control`.

## Global Constraints

- Copy voice per core/CLAUDE.md everywhere; confirmation prompts and modal copy are copy, not plumbing. No "engine", "docker", "container" in happy-path user copy (prompts may say "containers" when naming what delete removes — that is the artifact's real name; keep it to the detail lines).
- No Co-Authored-By or AI mentions in core commits.
- Deletion is by exact path from a whitelist; never enumerate-and-delete; never remove the project folder; never walk up from cwd to find a target.
- `delete` resolves targets from the registry only: a registered name, or (no argument) the registered pod whose path == cwd exactly.
- Any non-TTY invocation of delete requires `--yes` (the gateway runs the CLI with stdin from /dev/null — an interactive prompt would read EOF).
- The registry rewrites `projects.json` whole from a Go struct on every save: unknown JSON keys do not survive. New fields must be struct fields.
- Error codes stay kebab-case, in the `{error:{code,message}}` envelope.

## Review Focus

1. `tainer delete` run with no argument from a *subdirectory* of a pod — must error `project-not-found` (cwd is not exactly a registered path), never resolve the parent. Test pinned in Task 5.
2. `tainer delete --clean` on a stopped pod with a database — the dump cannot run, so `db/` and the secrets file must survive, listed as kept with the retry hint. Test pinned in Task 4.
3. `destroy` then `start` — the pod must come back: registration and slots intact, containers recreated, domain routing again. Covered by Task 3's unit tests + the integration smoke test update.
4. `--nuke` on a pre-provenance pod whose `.env`/`app/` predate init — whitelist governs, and the confirmation names the exact paths, so the user approves specifics. Test pinned in Task 4.
5. Deleting the control pod from its own dashboard — refused twice: `guardPinned` in the CLI, and `endsOwnPod` in the relay. Tests pinned in Tasks 5 and 10.

---

### Task 1: Registry provenance field (core)

**Files:**
- Modify: `pkg/tainer/registry/registry.go`
- Test: `pkg/tainer/registry/registry_test.go` (extend)

**Interfaces:**
- Produces: `Project.CreatedFiles *[]string` with JSON tag `createdFiles,omitempty` — nil = pre-provenance pod (no record), non-nil (even empty) = record governs. Values are project-dir-relative paths, dirs with a trailing slash: `"app/"`, `"data/"`, `"db/"`, `".env"`, `".git/"`, `"app/package.json"`, `"app/server.js"`.
- Produces: `func SetCreatedFiles(name string, files []string) error` — Get + Put under the existing lock; stores `&files` (callers pass `[]string{}` for "recorded, nothing created"). Error if the name is not registered.
- Changes: `Add(name, path, projType, domain string) error` — when an entry already exists at the same path, preserve its `Created`, `ImageVersion`, and `CreatedFiles` instead of wiping them (today's Add replaces the whole struct, so start's re-register backfill at `cmd/tainer/main.go:1329` would erase the record).

- [ ] **Step 1: Write failing tests** — `TestCreatedFilesRoundTrip` (SetCreatedFiles then Get returns the list; a pod never given one returns nil; an empty record returns non-nil empty), `TestAddPreservesProvenanceAndMetadata` (Add → SetCreatedFiles → Add again same path → CreatedFiles, Created, ImageVersion all intact). Use `t.Setenv("XDG_CONFIG_HOME", t.TempDir())` like `cmd/tainer/destroy_test.go`.
- [ ] **Step 2: Run tests, verify they fail** — `go test ./pkg/tainer/registry/` — FAIL: field/function undefined.
- [ ] **Step 3: Implement** the field, `SetCreatedFiles`, and the Add merge.
- [ ] **Step 4: Verify** — `go test ./pkg/tainer/registry/` PASS, then `go test ./...`.
- [ ] **Step 5: Commit** — `feat: registry records which files tainer created`

### Task 2: Init writes the provenance record (core)

**Files:**
- Modify: `pkg/tainer/initcmd/initcmd.go` (end of `RunIn`, after the `.gitignore` step)
- Modify: `cmd/tainer/main.go:1173-1179` (wizard git-init path)
- Test: `pkg/tainer/initcmd/initcmd_test.go` (extend)

**Interfaces:**
- Consumes: Task 1's `registry.SetCreatedFiles`.
- Produces: every `RunIn` ends by writing the record — exactly the `Steps` entries with `Action == StepCreated` and `Kind` in {KindFile, KindDir}, as project-relative paths (dirs get the trailing slash); `tainer.yaml` itself included. Written once, complete; adopt-everything pods get `[]string{}`. A registry-write failure warns (same tone as the existing `registry.Add` warning) and does not fail init.
- Produces: the wizard, immediately after a successful `gitsetup.InitRepo`, appends `".git/"` via Get + `SetCreatedFiles` (still init-time; this is the only post-RunIn touch, and start never appends — the spec's §3 rule).

- [ ] **Step 1: Write failing tests** — `TestInitRecordsCreatedFiles` (fresh dir, nodejs type: record contains `tainer.yaml`, `app/`, `data/`, `.env`, `app/package.json`, `app/server.js`), `TestInitRecordsAdoptedAsAbsent` (pre-create `app/` and `.env`: neither appears in the record, record itself non-nil).
- [ ] **Step 2: Run, verify failure** — `go test ./pkg/tainer/initcmd/` FAIL.
- [ ] **Step 3: Implement** both write points.
- [ ] **Step 4: Verify** — package tests PASS, `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: init records what it created in the registry`

### Task 3: destroy keeps the pod (core)

**Files:**
- Modify: `pkg/tainer/pod/destroy.go`, `pkg/tainer/pod/destroy_test.go`
- Modify: `cmd/tainer/main.go` (destroy wiring :1767-1961), `cmd/tainer/destroy_test.go`
- Modify: `cmd/tainer/testdata` destroy snapshots, `cmd/tainer/jsonsnap_test.go:175-176`, `cmd/tainer/jsonenv_test.go:279,300`, `cmd/tainer/api_test.go`
- Modify: `docs/api/cli-json-v1.md` (destroy section)

**Interfaces:**
- Produces: `func Destroy(ctx context.Context, eng *engine.Client, podName string) error` — force-removes the pod's containers by label, then rebuilds the router exactly as `stop.go:14-35` does (`List` → `runningOnly` → `buildEndpoints` → `router.UpdateConfig`). No registry.Remove, no FreePodID, no file removal, no secrets removal. `DestroyMode`, `cleanProjectDir`, `wipeProjectDirContents`, `confirmNuke`, `tainerManagedFiles` are deleted from this file (Task 4 owns the whitelist).
- Produces: CLI `destroy --clean|--nuke|--keep-images` each error with code `use-delete` and one line pointing at the `tainer delete` equivalent (`--keep-images` points at plain destroy: it never did anything). The typed-name confirmation and `requireNukeConfirmation` leave destroy entirely (destroy is now reversible — `start` brings the pod back — so bare destroy keeps only the existing y/N-free flow it has today for default mode). JSON success shape becomes `{v:1, pod, destroyed:true, elapsedMs}`; copy on success says the pod is stopped-and-cleared and `tainer start <name>` brings it back.

- [ ] **Step 1: Write failing tests** — in `pkg/tainer/pod/destroy_test.go` replace the nuke/clean tests with `TestDestroySignatureKeepsRegistration` (compile-level: the new signature; registry entry untouched — unit-test the non-engine parts), in `cmd/tainer/destroy_test.go` add `TestDestroyMovedFlagsPointAtDelete` (each of the three flags → `use-delete` code, message names the delete spelling).
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement** destroy.go + wiring; update snapshots/golden files (`destroy-cancelled` snapshot is removed with the confirmation), api_test expectations, and the `cli-json-v1.md` destroy section.
- [ ] **Step 4: Verify** — `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: destroy tears down containers and nothing else`

### Task 4: The delete engine (core, pkg)

**Files:**
- Create: `pkg/tainer/pod/delete.go`
- Test: `pkg/tainer/pod/delete_test.go`

**Interfaces:**
- Consumes: `registry.Get/Remove`, `Project.CreatedFiles` (Task 1), `FreePodID` (pod/registry.go), `DBExport` (db.go:17), `router.UpdateConfig` + `router.RemoveSSHPiperEntry` (sshpiper.go:47 — first caller), `config.SSHPiperDir()`, backups dir (`config/backup.go`), control-dev approvals (`pkg/tainer/controldev`).
- Produces:
  ```go
  type DeleteTier int // TierForget, TierClean, TierNuke
  type DeleteItem struct { Path string `json:"path"`; Note string `json:"note,omitempty"` }
  type DeleteReport struct {
      Removed  []DeleteItem `json:"removed"`
      Kept     []DeleteItem `json:"kept"`
      Export   string       `json:"export,omitempty"` // path of the SQL dump, tier 2 only
      Warnings []string     `json:"warnings,omitempty"`
  }
  func Delete(ctx context.Context, eng *engine.Client, podName string, tier DeleteTier) (*DeleteReport, error)
  // eng may be nil: engine-dependent steps are skipped with a warning (best-effort).
  func DeletePlan(podName string, tier DeleteTier) (remove []DeleteItem, keep []DeleteItem, err error)
  // what WOULD go/stay — feeds the CLI confirmation and the JSON `--json` dry view; same whitelist code path as Delete.
  ```
- Tier semantics (the spec's §2, restated as the implementation contract):
  - **Every tier**: containers force-removed by `tainer.pod` label (skip + warn if eng nil/unreachable); router config rebuilt + reloaded (best-effort); `RemoveSSHPiperEntry`; registry entry; slots entry (`FreePodID`); `~/.config/tainer/backups/<name>/`; the pod's path dropped from control-dev approvals. Tier 1 touches nothing inside the project folder.
  - **TierClean**: if the manifest has a database — run `DBExport` into `data/<name>-<UTC ts>.sql` (same timestamp format as db export's default) *before any removal*; it requires the db container running, so when the export cannot run (container absent, eng nil, dump error) `db/` and the secrets file are KEPT, each with a Note carrying the retry hint ("start the pod and run tainer delete --clean again to export it"). On export success (or no database): remove scaffolding — `tainer.yaml`, `tainer.yaml.v1.bak`, `.tainer.local.yaml`, `.tainer-authorized_keys`, `.tainer.local.staging` — plus `app/`, `db/`, `.env`, and the secrets file `SecretsPath(name)`; strip tainer's exact `.gitignore` lines (initcmd's overlay marker block and gitsetup's `# Tainer (local dev)` block), deleting `.gitignore` only when nothing else remains. `data/` is always kept (it now holds the export).
  - **TierNuke**: TierClean minus the export, plus `data/` and — only when the provenance record contains `".git/"` — `.git/`.
  - **Provenance guard (tiers 2+3)**: when `CreatedFiles` is non-nil, `app/`, `data/`, `db/`, `.env`, `.git/` are each removed only if recorded; an unrecorded (adopted) one is KEPT with Note "yours before tainer — left alone". `app/.env` follows `app/` (it lives inside it); recorded starter files (`app/package.json`, `app/server.js`) are removed individually even when an adopted `app/` is kept. Nil record = the full whitelist governs (pre-provenance pod). `.git/` never falls back: no record, no deletion.
  - **Never**: the project folder itself, or any path not named above. Missing artifacts are skipped silently; a removal error becomes a Warning and the rest proceeds.
  - **Folder gone** (registry path's manifest missing): every tier behaves as TierForget (nothing else exists to delete) — mirror of destroy's manifest-gone tolerance at `main.go:254-256`.

- [ ] **Step 1: Write failing tests** (table-driven over a temp project tree + temp XDG home; engine-dependent steps exercised with `eng == nil`):
  - `TestForgetLeavesProjectFiles` — tier 1 removes registry/slots/backups/sshpiper dir, leaves every file in the folder including tainer.yaml.
  - `TestCleanKeepsDataAndExport` — with a recorded pod: app/, db/, .env, scaffolding, secrets gone; data/ and a stray `notes.txt` intact; folder intact.
  - `TestCleanWithoutDumpKeepsDBAndSecrets` — database manifest, eng nil: db/ + secrets present in Kept with the retry note (Review Focus 2).
  - `TestNukeRespectsProvenance` — record lacking `app/` and `.env`: both kept with notes; `data/` recorded: removed; `.git/` unrecorded: kept.
  - `TestNukeWhitelistOnPreProvenancePod` — nil record: whitelist all removed, stray file and folder survive, `.git/` survives (Review Focus 4).
  - `TestGitignoreStrippedNotDeleted` — user lines survive, tainer blocks gone; all-tainer file deleted.
  - `TestDeletePlanMatchesDelete` — DeletePlan's remove set equals what Delete removed.
- [ ] **Step 2: Run, verify failures** — `go test ./pkg/tainer/pod/ -run Delete` (and the new names) FAIL.
- [ ] **Step 3: Implement** `delete.go`. The export call goes through `DBExport` with a context deadline; controldev/backup-dir helpers: use the existing packages' path functions, add a small remove helper beside them if one doesn't exist.
- [ ] **Step 4: Verify** — package tests PASS, `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: three-tier pod delete engine with per-item report`

### Task 5: `tainer delete` CLI (core, cmd)

**Files:**
- Create: `cmd/tainer/delete.go`, `cmd/tainer/delete_test.go`
- Modify: `cmd/tainer/main.go` (command dispatch + help text), `cmd/tainer/api_test.go`, `cmd/tainer/jsonsnap_test.go` + testdata (new `delete` snapshots)
- Modify: `docs/api/cli-json-v1.md` (new `delete` section + `config` unchanged here)

**Interfaces:**
- Consumes: Task 4's `Delete`, `DeletePlan`, tiers; `guardPinned` (pinned.go:34); `stripPinnedOverride`; `confirm` (confirm.go:14); `tui.ParseOutputFlags`.
- Produces: `cmdDelete(args []string)`:
  - Flags: `--clean`, `--nuke` (mutually exclusive; both set → `flag-conflict`), `--yes`/`-y`.
  - Target: positional name → `registry.Get` (missing → `project-not-found`); no positional → `registry.FindByPath(cwd)` with cwd resolved via `filepath.EvalSymlinks`; not found → `project-not-found` with copy telling the user to name the pod (Review Focus 1: a subdirectory never resolves).
  - `guardPinned` refuses the control pod (`pod-pinned`).
  - Confirmation (TTY, no `--yes`): print tier, the pod's path, then the DeletePlan as "Goes:"/"Stays:" lists; tiers 1–2 confirm via `confirm()`; `--nuke` requires typing the pod's name — extract destroy's old typed-name prompt into a shared `confirmTypedName(name string, outMode tui.OutputMode) bool` in confirm.go. Copy voice: the prompt is a safety moment, warm and exact ("This deletes … Your files in <path> stay put." for tier 1, etc.).
  - Non-TTY or `--json` without `--yes` → `confirmation-required`.
  - JSON success: `{v:1, pod, tier:"forget|clean|nuke", deleted:true, export?, removed:[{path,note?}], kept:[{path,note?}], warnings?, elapsedMs}`. Error code `delete-failed`.
  - Styled/plain success ends with the kept-leftovers line when the folder still has entries (tier 3): the folder and those files were left alone — the feature, not an apology. Tier 3 confirmation includes the live-site line when `live.domain` is set.

- [ ] **Step 1: Write failing tests** — `TestDeleteTargetRegistryOnly` (subdir cwd → project-not-found; exact cwd resolves; named pod resolves), `TestDeleteTierFlags` (bare/clean/nuke mapping; both flags → flag-conflict), `TestDeletePinnedRefused`, `TestDeleteJSONRequiresYes` (via the failureHarness pattern of jsonenv_test.go).
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement**, add snapshots + the `cli-json-v1.md` delete section (document the envelope above and that the gateway always passes `--yes`).
- [ ] **Step 4: Verify** — `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: tainer delete — forget, clean, or nuke a pod`

### Task 6: doctor finds orphaned containers (core)

**Files:**
- Modify: the doctor command implementation (find via `grep -rn "doctor" cmd/tainer --include="*.go" -l`) and its test file, following the existing check/fix structure.

**Interfaces:**
- Consumes: `pod.List` (pod.go:68), `registry.All()`.
- Produces: a doctor check "orphaned containers" — any container whose `tainer.pod` label names no registered project. Warn with the names; `--fix` force-removes them. Engine unreachable → the check reports "couldn't look" in doctor's existing degraded style, never an error.

- [ ] **Step 1: Write failing test** — doctor-check unit test in the established doctor test style: registry with pod A, engine listing pods A and B → B flagged; with --fix → remove called for B's containers only.
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Verify** — `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: doctor spots containers no pod owns, --fix clears them`

### Task 7: `config --json` carries the path (core)

**Files:**
- Modify: `cmd/tainer/json_gaps.go:163-176`, `cmd/tainer/logs_config.go:183-185`, `cmd/tainer/json_gaps_test.go:116`, `docs/api/cli-json-v1.md:391-401`

**Interfaces:**
- Produces: `func emitConfigJSON(m *manifest.Manifest, dir string) error` emitting `{v:1, path:"<project dir>", project:{...}}` — `path` a top-level SIBLING of `project`, never inside it (the dashboard mirrors `project`'s keys into cards and the yaml view). Caller passes `filepath.Dir(path)` from `loadManifestFor`.

- [ ] **Step 1: Extend `TestConfigJSONShape`** to assert a top-level `path` equal to the fixture dir and that `project` has no `path` key; run — FAIL.
- [ ] **Step 2: Implement; update the doc's config example.**
- [ ] **Step 3: Verify** — `go test ./...` green.
- [ ] **Step 4: Commit** — `feat: config --json names the project folder`

### Task 8: Menu app drops unregistered rows (core)

**Files:**
- Modify: `cmd/tainer-menu/listrefresh.go:50` (`refreshList`)
- Test: `cmd/tainer-menu/listrefresh_test.go` (extend)

**Interfaces:**
- Produces: after a successful `parseList`, `refreshList` replaces `a.listed` (as today) AND prunes `a.pods` to entries whose Name appears in the new list. Use the same synchronization refreshList already uses for `a.listed` (match the existing pattern — the list loop and the event loop already share `a`). A live Pod event can still re-add a name (fold upserts, unchanged); the next refresh prunes it again if it stays unregistered. A failed list keeps everything (last-good-list semantics preserved).

- [ ] **Step 1: Write failing test** — `TestRefreshListDropsRowsTheRegistryForgot`: seed `a.pods` with X and Y, refresh with a list naming only X → `a.pods` holds only X; a refresh that fails leaves both.
- [ ] **Step 2: Run, verify failure** — `go test ./cmd/tainer-menu/`.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Verify** — package + `go test ./...` green.
- [ ] **Step 5: Commit** — `fix: menu forgets pods the registry forgot`

### Task 9: Gateway allows delete (cyber-stack)

**Files:**
- Modify: `internal/controlapi/server.go:53-58`, `internal/controlapi/server_test.go:310-320`

**Interfaces:**
- Produces: `"delete"` in `allowedCommands` (22 entries). `buildArgv` already prepends `--json`; args pass through; stdin is /dev/null so the CLI's `confirmation-required` protects a flagless call. `TestGatewayAllowlistExact`'s want-string and count updated; `TestGatewayCapabilities` derives automatically (the dashboard feature-gates on it).

- [ ] **Step 1: Update `TestGatewayAllowlistExact` first** (want + 22); run `go test ./internal/controlapi/` — FAIL.
- [ ] **Step 2: Add `"delete"`; run — PASS; `go test ./...` green.**
- [ ] **Step 3: Commit** — `feat(controlapi): allow tainer delete through the gateway`

### Task 10: Dashboard relay learns delete (tainer-control)

**Files:**
- Modify: `app/src/routes/api/cli/[cmd]/+server.ts:8-21` (`ALLOWED`), `app/src/lib/server/own-pod.ts:6` (`SELF_ENDING`), `app/src/lib/own-pod.ts:2` (message copy now covers delete: it can't stop, restart **or delete** itself from inside), `app/src/lib/pod-actions.ts` (typed wrapper), `app/src/lib/pod-detail.ts:95-102` (`OPS` gains `'db-export': 'Exporting database'` if absent — delete's tier 2 emits that progress op)
- Test: the existing server test files covering the allow-list/own-pod (`app/src/lib/server/*.test.ts` — extend whichever asserts `unsupported-command`/`endsOwnPod`)

**Interfaces:**
- Produces: `deletePod(name: string, tier: 'forget'|'clean'|'nuke', opts?)` in pod-actions.ts → `cliCall('delete', [name, ...tierFlags, '--yes'], opts)` where tierFlags is `[]`, `['--clean']`, or `['--nuke']`.

- [ ] **Step 1: Write failing tests** — relay accepts `delete`; `endsOwnPod('delete',[own],own)` is true.
- [ ] **Step 2: Run the app's test command, verify failure; implement; verify green** (run the repo's full `npm test` / `vitest` suite).
- [ ] **Step 3: Commit** — `feat: dashboard can call tainer delete`

### Task 11: Settings cards reshape + path (tainer-control)

**Files:**
- Modify: `app/src/lib/pod-detail.ts` (`toConfigView` :155-190, `ConfigView`/`DetailData` types), `app/src/lib/components/PodDetail.svelte:461-519` (settings branch), `app/src/routes/(app)/pods/[name]/+page.server.ts:33` (pass the new top-level `path` through)
- Create: `app/src/lib/components/CopyButton.svelte`
- Test: pod-detail unit tests (extend the file testing `toConfigView`, or create one beside it)

**Interfaces:**
- Consumes: Task 7's `config --json` top-level `path` (absent on an older CLI → the Path row shows nothing; no crash).
- Produces: `toConfigView(doc)` returns `path: string` and curated `sections`:
  - **Pod** — rows: Type, Domain, Pod Size (name via `SIZES`/`DEFAULT_SIZE` like the overview tile), Path (rendered as `<code>` in the break-all style of PodDetail.svelte:404-406, with CopyButton), Packages (`runtime.packages` joined; row omitted when none).
  - **Runtime** — rows: Database, Node/PHP version, Build dir, Live domain — from the existing `settings{}`; rows omitted when absent.
  - Every other top-level manifest key except `project`, `pod`, `runtime`, `version` still renders as a generic card after these two (nothing a user wrote in tainer.yaml disappears).
  - Layout: the cards grid becomes `grid-cols-1 md:grid-cols-3` for this block, Pod `md:col-span-2`, Runtime `md:col-span-1`, generic cards below in the existing auto-fill grid. Visual style stays the `panel` constant.
- `CopyButton.svelte`: props `{ text: string; label?: string }`, `navigator.clipboard.writeText`, brief "Copied" state (~1.5s), `btn-ghost`-derived compact styling, accessible name.

- [ ] **Step 1: Write failing tests** for the reshaped `toConfigView` (Pod/Runtime sections' rows from a representative manifest doc with `path`; generic extra section preserved; packages row omitted when absent).
- [ ] **Step 2: Run, verify failure; implement; verify** — full suite green, `npm run check` (or the repo's typecheck) clean.
- [ ] **Step 3: Commit** — `feat: settings shows where the pod lives`

### Task 12: Delete in the dashboard — house pattern (tainer-control)

**Files:**
- Create: `app/src/lib/components/SafeButton.svelte`, `app/src/lib/components/DeleteModal.svelte`, `app/src/lib/chord.svelte.ts` (chord-held rune/store)
- Modify: `app/src/lib/components/PodDetail.svelte` (danger zone at the settings tab's bottom, after the go-live strip), `app/src/routes/(app)/pods/[name]/+page.server.ts` (feature-gate: `canDelete` from `capabilities()` the way signup gates at `routes/signup/+page.server.ts:10`)
- Test: component logic tests where the repo's harness allows (chord store, SafeButton timing with fake timers)

**Interfaces:**
- Consumes: Task 10's `deletePod`; Task 11's path display.
- Produces (this is tainer's reference implementation of the house pattern — spec §4):
  - `chord.svelte.ts`: exports a reactive `chordHeld` — true while the reveal chord is down (`metaKey && altKey` when `navigator.platform` contains "Mac", else `ctrlKey && altKey`), via window keydown/keyup listeners; resets on `blur` and `visibilitychange` so a missed keyup never leaves it stuck.
  - `SafeButton.svelte`: props `{ label, armedLabel, onfire, disabled? }`. Rest → click arms (danger styling from the db-import confirm: `bg-danger` family) and starts a visible 4-second countdown; second click inside the window calls `onfire`; timeout or Escape disarms. Arming alone never acts.
  - `DeleteModal.svelte`: `role="dialog"` + `aria-modal`, focus trapped, Escape closes (follow the alertdialog pattern at PodSettingsForm.svelte:406-437 and the radiogroup at :359-385). Contents: the three tiers as radios — copy voice, each naming what goes and what stays in one line; the pod's path shown as code; the nuke tier reveals a text input that must equal the pod's name before the primary button enables; the live-site line shown on nuke when the pod has a live domain. Primary action calls `deletePod(name, tier)`; while pending, disable everything; on success close + `goto('/pods')` (the row disappears on the store's next reconcile); on error show the message in the modal's own `banner banner-danger`.
  - PodDetail settings tab: a danger zone visible only when `canDelete && !own`; inside it the Delete control renders only while `chordHeld` (one quiet hint line when not held is allowed — builder's copy call); the SafeButton's fire opens the modal.

- [ ] **Step 1: Write failing tests** — chord store (keydown/keyup/blur transitions), SafeButton (arm, fire-within-4s, auto-disarm after 4s with fake timers).
- [ ] **Step 2: Run, verify failure; implement; verify** — full suite + typecheck green.
- [ ] **Step 3: Commit** — `feat: delete a pod from the dashboard — chord-revealed, safe-buttoned, confirmed`

---

## Self-review notes

- Spec coverage: §1→Task 3; §2→Tasks 4–5 (+9 for the gateway path); §3→Tasks 1–2; §4→Tasks 10, 12 (+9); §5→Task 8; §6→Tasks 7, 11; doctor backstop→Task 6.
- The integration smoke test (`pkg/tainer/integration/smoke_test.go`, tag `integration`) walks init→destroy; Task 3's implementer updates its destroy expectations if they assert unregistration (it runs only against a live daemon — note it in the task report if untestable locally).
- Field verification against control-dev with local binaries happens after the branch review, with Leni, per the dev-loop memory (`CYBERSTACKD` override, `sudo cp` reminder) — not a plan task.
