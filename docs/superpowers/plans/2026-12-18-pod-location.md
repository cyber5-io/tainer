# Where New Pods Live — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tainer init --dir` + an init guard against $HOME/config dirs; a host `default-dir` setting; a `tainer folders` listing command; and a folder picker in the dashboard's New Pod wizard and settings panel — so a dashboard-created pod never again lands at `$HOME`.

**Architecture:** the delete fence's path logic moves to `pkg/tainer/config` as the shared guard; a host settings store follows controldev's locked-JSON pattern; the picker is a gateway-relayed directory browser (a browser cannot read host paths).

**Tech Stack:** Go (core, cyber-stack), SvelteKit/TypeScript (tainer-control).

**Spec:** `docs/superpowers/specs/2026-12-17-pod-delete-and-settings-design.md` — the 2026-12-18 Addendum is the binding section; the main spec binds shared conventions (copy voice, error-code style, fence semantics).

**Repos:** Tasks 1–4 in core. Task 5 in `/Users/lenineto/dev/cyber5-io/cyber-stack`. Tasks 6–8 in `/Users/lenineto/dev/cyber5-io/tainer/tainer-control` (app in `app/`, tests `npm test` from `app/`, install only with `npm ci`).

## Global Constraints

- Copy voice per core/CLAUDE.md; no Co-Authored-By or AI mentions in commits; error codes kebab-case in the `{error:{code,message}}` envelope.
- The guard refuses a project folder that IS `$HOME`, or is/contains `config.BaseDir()` or `~/.cyberstack` — identical semantics to delete's fence (symlink-resolved; a child of `$HOME` is fine). Error code `unsafe-folder`.
- Registry paths are stored absolute: `--dir` goes through `filepath.Abs` before anything uses it.
- Counts after this plan: cyber-stack `allowedCommands` 22→24 (`folders`, `settings`), core `apiCommands` 23→25, tainer-control `ALLOWED` 13→15.
- `settings.json` writes are locked + atomic (tmp + rename, 0600), like controldev.
- The gateway relays args untouched and runs children in the operator's home; nothing in this plan changes cyber-stack except the allow-list.

## Review Focus

1. `tainer init --dir ./rel/path` — the registry entry must hold the absolute path (list/config/delete all key off it). Test pinned in Task 3.
2. Bare `tainer init` (and the wizard) run with cwd = `$HOME` — must refuse `unsafe-folder`, not scaffold into home. Test pinned in Task 3.
3. `tainer folders` pointed at a file, a missing path, or a permission-denied dir — clean one-line error, never a crash or partial listing. Test pinned in Task 2.
4. The picker's path field hand-edited to a path whose parent chain doesn't exist — init `MkdirAll`s it and succeeds; edited to an existing FILE — init fails with a clean error, nothing created. Tests pinned in Task 3 (CLI side) and Task 7 (field allows typing).
5. `default-dir` unset or pointing at a since-deleted folder — the wizard prefill falls back to `$HOME/<name>` and the picker opens at `$HOME` without erroring. Tests pinned in Tasks 1 and 7.

---

### Task 1: Shared guard + host settings store (core)

**Files:**
- Modify: `pkg/tainer/config/paths.go` (add `SettingsFile()`), `pkg/tainer/config/home.go` (if sharing `resolveExisting`)
- Create: `pkg/tainer/config/guard.go`, `pkg/tainer/config/settings.go`
- Modify: `pkg/tainer/pod/delete.go:161-215` (preflight switches to the shared guard; behavior identical)
- Test: `pkg/tainer/config/guard_test.go`, `pkg/tainer/config/settings_test.go`; existing delete fence tests keep passing

**Interfaces:**
- Produces: `func UnsafeProjectDir(dir string) error` in config — nil when safe; a typed error (exported sentinel or error type carrying code `unsafe-folder`) with copy naming why and suggesting another folder. Internals: port `canonicalPath`/`isWithin` from delete.go (reuse `resolveExisting` from home.go where it fits).
- Produces: `func LoadSettings() (Settings, error)` and `func SetDefaultDir(dir string) error` with `type Settings struct { V int ``json:"v"``; DefaultDir string ``json:"defaultDir,omitempty"`` }` stored at `SettingsFile()` = `BaseDir()/settings.json`, controldev's lock+atomic pattern (reuse a shared file-lock helper if the repo has one; otherwise copy controldev's `lockFile` pair). `LoadSettings` on a missing file returns zero-value settings, no error. `DefaultDirOrHome() string` helper: `DefaultDir` when it exists and is a directory, else `$HOME`.
- `SetDefaultDir` validates: absolute path, existing directory, and NOT inside/equal to `BaseDir()` or `~/.cyberstack` (`$HOME` itself is allowed — it's the default parent).
- `pod/delete.go` preflight delegates to `UnsafeProjectDir` and wraps the result in its existing `DeleteRefusedError`.

- [ ] **Step 1: Write failing tests** — guard: refuses `$HOME`, config dir, a dir containing the config dir, `~/.cyberstack`, a symlink to `$HOME`; accepts `$HOME/child` (temp-home via env). Settings: missing file → zero value; Set→Load round-trip; `SetDefaultDir` rejects relative, missing, and config-dir paths; `DefaultDirOrHome` falls back when the stored dir is gone (Review Focus 5).
- [ ] **Step 2: Run, verify failure.** `go test ./pkg/tainer/config/`
- [ ] **Step 3: Implement; switch delete.go's preflight over.**
- [ ] **Step 4: Verify** — config + pod package tests, then `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: shared unsafe-folder guard and a host settings file`

### Task 2: `tainer settings` and `tainer folders` commands (core)

**Files:**
- Create: `cmd/tainer/settings.go`, `cmd/tainer/folders.go`, tests beside them
- Modify: `cmd/tainer/main.go` (dispatch + usage), `cmd/tainer/api.go:20-44` (+2 entries), `cmd/tainer/api_test.go` golden, `docs/api/cli-json-v1.md`

**Interfaces:**
- Consumes: Task 1's `LoadSettings`/`SetDefaultDir`/`DefaultDirOrHome`.
- Produces: `tainer settings` (show), `tainer settings set default-dir <path>`; `--json` on the bare form emits `{v:1, settings:{defaultDir:"<effective value>"}}` (the effective value — `DefaultDirOrHome()` — so the dashboard never computes fallbacks). Unknown key → `unknown-setting`; set failure → the guard/validation error's code.
- Produces: `tainer folders <path>`; `--json` emits `{v:1, path:"<abs>", folders:[{name,path}...]}` — immediate subdirectories only, dot-folders skipped, sorted by name, symlinks-to-dirs included as dirs. Errors: missing arg `folder-required`; not a directory / doesn't exist `not-a-folder`; unreadable `folder-unreadable`. Plain mode prints names one per line.
- Both join `apiCommands` (`{"folders", true, false}`, `{"settings", true, false}` → 25 entries) and the doc's command table + sections.

- [ ] **Step 1: Write failing tests** — settings show/set/json round-trip through the command layer (temp XDG home); folders: lists dirs only, skips dotfolders, sorted; file / missing / unreadable → the three codes (Review Focus 3); JSON shapes via the goldens/snapshot style used by delete.
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement + api table + docs.**
- [ ] **Step 4: Verify** — `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: tainer settings and tainer folders — the host answers where pods live`

### Task 3: `tainer init --dir` + the init guard (core)

**Files:**
- Modify: `cmd/tainer/main.go` — flag loop :1080-1093 (add `--dir`), `cmdInit` :1071-1130, `runInitStyled`/`runInitPlain`/`runInitJSON` :1198/:1257/:1288 (each gains `dir string`, calls `initcmd.RunIn(opts, dir)`), `effectiveInitName` :3632 (basename of the target dir), `runInitWizard` :1145 (guard only; wizard stays cwd)
- Modify: `docs/api/cli-json-v1.md` (init section: `--dir`, `unsafe-folder`)
- Test: `cmd/tainer/init_dir_test.go` (new), existing init tests keep passing

**Interfaces:**
- Consumes: Task 1's `config.UnsafeProjectDir`.
- Produces: `--dir <path>`: `filepath.Abs` first; `config.UnsafeProjectDir` check (code `unsafe-folder`, copy suggests another folder); `os.MkdirAll(dir, 0755)` (RunIn does NOT create the dir — verified); if the path exists as a non-directory → clean `not-a-folder` error, nothing created (Review Focus 4); then `RunIn(opts, dir)`. Without `--dir`, dir = cwd and the SAME guard applies (bare init in `$HOME` now refuses — Review Focus 2); the wizard path guards cwd the same way before running. Name default and `guardInitName` use the target dir's basename.

- [ ] **Step 1: Write failing tests** — `--dir` with a relative path registers the absolute path (Review Focus 1); `--dir` creates a missing chain; `--dir` pointing at a file → `not-a-folder`, nothing created; init with cwd=$HOME → `unsafe-folder`; `--dir $HOME` → `unsafe-folder`; `--dir ~/child` works; default name from dir basename.
- [ ] **Step 2: Run, verify failure.**
- [ ] **Step 3: Implement; update the init docs section.**
- [ ] **Step 4: Verify** — `go test ./...` green.
- [ ] **Step 5: Commit** — `feat: init takes --dir and refuses folders that are not a project's`

### Task 4: Menu/API doc coherence pass (core)

**Files:**
- Modify: `docs/api/cli-json-v1.md` — one read-through: the three new/changed commands (`init --dir`, `settings`, `folders`) present, examples real, guard table rows accurate.

- [ ] **Step 1:** Run the doc-related tests (`go test ./cmd/tainer/ -run 'API|Doc'`) and fix any drift; read the doc top to bottom once.
- [ ] **Step 2: Commit** — `docs: cli json v1 covers settings, folders and init --dir` (fold into Task 3's commit if empty).

### Task 5: Gateway allows folders + settings (cyber-stack)

**Files:**
- Modify: `internal/controlapi/server.go:53-58`, `internal/controlapi/server_test.go:311-321` (want string + 22→24)

- [ ] **Step 1: Update `TestGatewayAllowlistExact` first** (both words, 24); run — FAIL.
- [ ] **Step 2: Add both entries; `go test ./internal/controlapi/` then `go test ./...` green.**
- [ ] **Step 3: Commit** — `feat(controlapi): the dashboard can ask where pods may live`

### Task 6: Relay + typed wrappers (tainer-control)

**Files:**
- Modify: `app/src/routes/api/cli/[cmd]/+server.ts:8-22` (`ALLOWED` += folders, settings → 15), `app/src/routes/api/cli/[cmd]/relay.test.ts:44-57` (the `relays %s` list)
- Create: `app/src/lib/host-settings.ts` + test

**Interfaces:**
- Produces: `listFolders(path: string): Promise<{path: string; folders: {name: string; path: string}[]}>` via `cliCall('folders', [path])`; `getDefaultDir(): Promise<string>` via `cliCall('settings', [])` reading `settings.defaultDir`; `setDefaultDir(path: string)` via `cliCall('settings', ['set', 'default-dir', path])`. Each parses defensively (missing keys → sensible empties) in the style of `toInitResult`.

- [ ] **Step 1: Failing tests** (relay accepts both; wrapper arg shapes + parsing).
- [ ] **Step 2: Implement; full `npm test` + `npm run check` green.**
- [ ] **Step 3: Commit** — `feat: dashboard can browse host folders and the default pod home`

### Task 7: FolderPicker + wizard field (tainer-control)

**Files:**
- Create: `app/src/lib/components/FolderPicker.svelte` (+ test)
- Modify: `app/src/lib/components/NewPodWizard.svelte` (folder field between Name and Type), `app/src/lib/new-pod.ts:42` (`initArgs` gains `dir` → appends `'--dir', dir`), `app/src/lib/new-pod.test.ts`, `app/src/lib/components/ControlPages.reactivity.test.ts` (wizard describe block)

**Interfaces:**
- Consumes: Task 6's `listFolders`/`getDefaultDir`.
- Produces: `FolderPicker.svelte` — a modal dialog following DeleteModal's accessibility pattern exactly (window-level Tab/Escape trap, focusin guard, backdrop refocus, `role="dialog"` + aria-modal): a current-path header, a ".. up" row, the subfolder list (from `listFolders`; a `folder-unreadable`/`not-a-folder` error shows inline and the list stays), Select and Cancel. Props `{ start: string; onpick: (path: string) => void }`. Opens at `start`; falls back to listing `$HOME`... the effective default-dir already IS the fallback (Task 2), so on a listing error for `start` it retries once at the home the server reported.
- Wizard: a "Folder" field — text input holding the full target path + a Browse button opening the picker. Prefill: `<defaultDir>/<name>` where defaultDir comes from `getDefaultDir()` once on mount; the suffix tracks the typed pod name until the user edits the field by hand (then it's theirs — picker Select replaces the folder part but re-appends nothing). Hand-typing beyond a picked folder is the spec's explicit flow (`/path/to/dir` + typing `/test`). `create()` passes the field to `initArgs(type, name, size, dir)`. An `unsafe-folder` or `not-a-folder` error from init lands in the existing error banner, message shown as-is (CLI copy is already friendly).
- The success card already shows `manifestPath` — now in the chosen folder.

- [ ] **Step 1: Failing tests** — initArgs appends --dir; prefill tracks name until touched; picker lists/navigates/selects (mock cliCall as the wizard tests do); listing-error fallback (Review Focus 5); field hand-editable after a pick (Review Focus 4).
- [ ] **Step 2: Implement; full suite + check green.**
- [ ] **Step 3: Commit** — `feat: new pods ask where to live — folder picker in the wizard`

### Task 8: default-dir in the settings panel (tainer-control)

**Files:**
- Modify: `app/src/lib/components/SettingsPanel.svelte` (+ its test file)

**Interfaces:**
- Consumes: Task 6's `getDefaultDir`/`setDefaultDir`; Task 7's `FolderPicker`.
- Produces: a "New pods" section (same `section` card style): copy like "New pods live in…", the current effective default-dir, a Browse button (FolderPicker) + Save via `setDefaultDir`; optimistic update with the panel's existing inline-failure pattern (`chooseCadence` :61-73 is the model). Guard the panel's window-level `closeOnEscape`/`closeOutside` (:26-31, :76) while the picker is open (bail when the picker is open, or close the colour chooser before opening it) — the known interference from the recon.

- [ ] **Step 1: Failing tests** — section renders the current value; save calls the relay; a failed save shows the inline message; Escape with the picker open doesn't also act on the panel.
- [ ] **Step 2: Implement; full suite + check green.**
- [ ] **Step 3: Commit** — `feat: choose once where new pods live`

---

## Self-review notes

- Addendum coverage: §1 `--dir` → Task 3; §2 guard → Tasks 1+3; §3 picker → Tasks 6–7; §4 default-dir → Tasks 1, 2, 6, 8; picker mechanism (`tainer folders`) → Tasks 2, 5, 6.
- Type consistency: `UnsafeProjectDir(dir) error` (T1→T3); `DefaultDirOrHome()` (T1→T2); JSON shapes `{v, settings:{defaultDir}}` and `{v, path, folders:[{name,path}]}` (T2→T6); `listFolders`/`getDefaultDir`/`setDefaultDir` (T6→T7/T8); `initArgs(type, name, size, dir)` (T7).
- The wizard keeps cwd semantics for the TERMINAL wizard only; the dashboard wizard always sends `--dir` — matching Leni's ruling 1.
- Proportion: 8 tasks over ~280 lines against a 40-line addendum riding a full spec — the picker UI carries most of the weight.
