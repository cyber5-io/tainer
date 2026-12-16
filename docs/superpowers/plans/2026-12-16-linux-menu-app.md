# Linux Menu App Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The tainer menu app on Linux (Debian/Ubuntu), matching the current macOS menu app's interface: tray icon with the four brand states, and a click-opened popup that mirrors the SwiftUI dropdown — status pill, pod rows with inline actions, dashboard button, doctor, branded footer.

**Architecture:** Two layers sharing one process. (1) The tray icon is StatusNotifierItem over D-Bus via the resurrected vendored `fyne.io/systray` fork, extended so a left click emits SNI `Activate` instead of opening a dbusmenu (right-click keeps a minimal context menu). (2) The popup is a small frameless **Gio** (gioui.org) window — immediate-mode, pixel-level control, so the macOS design transfers one to one; Gio also runs on Windows, so this window is the future Windows tray app's face too. State comes from the same `tainer watch --json` client the retired Go app already had (restored with its tests); actions shell out to the CLI exactly like the Mac app's ActionRunner. Gio needs cgo on Linux, so the menu binary is built by a GitHub Actions workflow (amd64 + arm64) and fetched into the `.deb` at release time; everything else in the pipeline is unchanged. Scope ruling (Leni, 2026-12-16): Debian/Ubuntu now, RedHat/SUSE later.

**Tech Stack:** Go, vendored `fyne.io/systray` (SNI/dbusmenu, patched), gioui.org, GitHub Actions (ubuntu-latest + ubuntu-24.04-arm), nfpm `.deb`, XDG autostart.

**Spec:** `docs/superpowers/specs/2026-10-31-menu-app-design.md` (Linux tray: "design transfers one to one; toolkit is the builder's call" — toolkit call made here: Gio popup + SNI icon) and `2026-10-31-host-bridge-design.md` §d. Visual reference: `apps/menu-macos/Sources/TainerMenu/Views/` (MenuContent, StatusHeader, PodRow, Theme) and the "Tainer UI Mockups" canvas.

## Global Constraints

- Copy voice (core/CLAUDE.md §Copy voice); status words exactly HEALTHY / RECOVERING / UNREACHABLE / CONNECTING; no podman/docker/engine/VM/container in any string.
- Reuse the macOS app's exact user-facing strings wherever the element exists there (ViewModels.swift / MenuContent.swift are the source); new strings only for Linux-only elements.
- No login, no account awareness, nothing beyond the spec's dropdown inventory.
- No AI attribution; core-repo commits carry no Co-Authored-By (repo rule overrides harness default).
- macOS untouched: `make pkg-*` identical, `apps/menu-macos` untouched, darwin `go test ./...` green.
- Brand links via `/go/` only (`tainer.dev/go/tainerapp`, `cyber5.io/go/tainerapp`); dashboard links `https://my.tainer.me` and `/pods/<name>`.
- Single-line shell commands in docs and scripts.
- Laptop ground truth (probed 2026-12-16): Ubuntu 26.04.1 LTS, GNOME Shell 50.1, Wayland, x86_64; `ubuntu-appindicators@ubuntu.com` ships preinstalled (pkg `gnome-shell-ubuntu-extensions`) but can be disabled — doctor hints, never auto-enables.

## Review Focus

- Appindicator extension disabled on GNOME (the laptop's actual state): the app self-heals once via the session bus and notifies; a re-disable is respected (marker) and becomes a doctor warn whose `--fix` re-enables. No customer ever types a GNOME command (Task 2 + Task 6 tests; Task 7 manual).
- Popup on Wayland: no self-positioning — window appears compositor-placed, frameless, and must close on focus loss so it never lingers as a zombie window (Task 3; manual on laptop).
- Watch stream dies / CLI absent: restored backoff tests pass unmodified; popup shows UNREACHABLE state, tray pulses per daemon timing (Task 1).
- Action failures: row reverts and a desktop notification names the pod (`notify-send` equivalent via D-Bus) — never an error dialog (Task 3 test on the view-model, manual for the notification).
- Many pods: the popup scrolls (no 16-slot limit in our own window); 0 pods shows the Mac app's empty state (Task 3 test).

---

### Task 1: Resurrect the watch client, icons, and vendored systray

**Files:**
- Restore from `6814069ec8^`: `third_party/systray/` (whole tree); `cmd/tainer-menu/watchclient.go`, `watchclient_test.go`, `icon.go`, `icon-mark.png`, `icon-source.svg`
- Create: `cmd/tainer-menu/main.go` (minimal: systray lifecycle + watch wiring; the popup arrives in Task 3)
- Modify: `go.mod`, `go.sum` (re-add `fyne.io/systray` + `replace` → `./third_party/systray` and godbus deps — the four lines `git show 6814069ec8 -- go.mod go.sum` removed)

**Interfaces:**
- Produces: `runWatch(ctx, cli, onEvent)`, `EngineData` + event types, `iconSet`/`buildIconsStyle` — unchanged from history; `cmd/tainer-menu` builds for linux (cgo-free until Task 3).

- [ ] **Step 1: Restore the files** — `git checkout 6814069ec8^ -- third_party/systray cmd/tainer-menu/watchclient.go cmd/tainer-menu/watchclient_test.go cmd/tainer-menu/icon.go cmd/tainer-menu/icon-mark.png cmd/tainer-menu/icon-source.svg` plus the go.mod/go.sum lines; write the minimal new `main.go` (systray.Run, bar icon from `iconSet`, tooltip, watch goroutine driving icon state — port that logic from the historical main.go's `onEvent`/`applyEngine` unchanged).
- [ ] **Step 2: Run the restored tests** — `go test ./cmd/tainer-menu/` — PASS (watchclient tests are pure Go; fix compile drift only, never test logic).
- [ ] **Step 3: Verify linux builds** — `GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/tainer-menu && GOOS=linux GOARCH=arm64 go build -o /dev/null ./cmd/tainer-menu && go build ./...` — all pass.
- [ ] **Step 4: Commit** — `git commit -m "feat(menu-linux): resurrect the watch client, state icons and vendored systray"`

### Task 2: Left click = Activate (our window), right click = context menu

**Files:**
- Modify: `third_party/systray/systray_unix.go`, `systray_notifier_unix.go` (the fork already carries a darwin patch; this is its linux twin)
- Modify: `cmd/tainer-menu/main.go`
- Test: `third_party/systray/activate_unix_test.go` (new)

**Interfaces:**
- Produces: `systray.SetActivateHandler(func())` — linux: SNI `ItemIsMenu=false`, D-Bus `Activate(x,y)` invokes the handler; other GOOS: no-op. Context menu (right click) still dbusmenu.

- [ ] **Step 0: Write the failing self-heal tests** — a customer never runs a GNOME command (Leni, 2026-12-16). Pure decision function in `cmd/tainer-menu/trayheal.go`: `trayHeal(ext extState, markerExists bool) healAction` where extState ∈ {enabled, disabled, absent, notGnome} → enabled/notGnome: nothing; disabled + no marker: enable + write marker + notify "tainer turned on the system tray so its icon has a home"; disabled + marker: nothing (the user's choice stands — doctor hints instead); absent: nothing (package missing is doctor's news). Marker: `~/.config/tainer/tray-enabled`. The enable itself calls `org.gnome.Shell.Extensions.EnableExtension("ubuntu-appindicators@ubuntu.com")` on the session bus at app startup when no StatusNotifierWatcher host is registered.
- [ ] **Step 1: Write the failing Activate test** — unit test on the notifier object: with a handler set, invoking the generated SNI `Activate` method calls it; `ItemIsMenu` property reports false iff a handler is set.
- [ ] **Step 2: Verify it fails** — `GOOS=linux go test -c ./third_party/systray` compiles, then run the test on darwin if the package allows, else `go vet` + the Task 7 laptop check carries runtime proof; minimum machine-checked gate: the new test compiles and passes under `go test ./third_party/systray/` if the package is buildable on darwin, otherwise under `GOOS=linux go build` + laptop.
- [ ] **Step 3: Implement** — trayheal.go (decision function + D-Bus enable + marker + notification), handler plumbing in the SNI export; context menu in main.go: `Open tainer` (same handler), `Run Doctor — check & heal`, `Quit tainer menu`.
- [ ] **Step 4: Builds + tests green** — `go build ./... && go test ./cmd/tainer-menu/ ./third_party/systray/...`
- [ ] **Step 5: Commit** — `git commit -m "feat(menu-linux): left click opens tainer, right click keeps a small menu"`

### Task 3: The popup window (Gio), one-to-one with the Mac dropdown

**Files:**
- Create: `cmd/tainer-menu/window.go` (Gio shell: frameless, dark/light from the desktop's color-scheme, closes on focus loss), `cmd/tainer-menu/view.go` (layout), `cmd/tainer-menu/viewmodel.go` (pure state→rows derivation), `cmd/tainer-menu/actions.go` (CLI spawns + desktop notification on failure)
- Test: `cmd/tainer-menu/viewmodel_test.go`, `cmd/tainer-menu/actions_test.go`
- Modify: `go.mod` (gioui.org)

**Interfaces:**
- Consumes: Task 1's `EngineData`/pod events; Task 2's activate handler (toggles the window).
- Produces: `buildView(s snapshot) viewState` — pure; `viewState` carries: header (version), status pill (word + color + "N of M pods running"), `[]podRow{Name, Domain, Running, Busy}`, button sets per row (running: open/restart/stop/manage; stopped: start/manage), empty-state text, footer. `runAction(ctx, cli, verb, pod string) error` streams the CLI and reports failure.

- [ ] **Step 1: Write the failing view-model tests** — pin: status pill word per state (the four ruled words, CONNECTING before the first hello); counts line; row ordering (running first, then alphabetical — match ListRefresher.swift); button sets per state; busy row shows working state; empty state copy taken verbatim from MenuContent.swift; overflow absent (scrolling, not slots).
- [ ] **Step 2: Verify they fail** — `go test ./cmd/tainer-menu/ -run ViewModel` — FAIL undefined.
- [ ] **Step 3: Implement viewmodel.go** — pure functions only; PASS.
- [ ] **Step 4: Write the failing action tests** — `runAction` spawns `<cli> <verb> <pod> --json`, failure surfaces pod name in the error; doctor action is `doctor --fix`. Fake the exec (same seam watchclient_test uses).
- [ ] **Step 5: Implement actions.go + notification** (D-Bus `org.freedesktop.Notifications`, body: the Mac app's failure copy from ViewModels.swift) — PASS.
- [ ] **Step 6: Implement window.go + view.go** — Gio layout mirroring MenuContent/StatusHeader/PodRow/Theme (spacing, pill colors, row anatomy from Theme.swift; logos from the restored assets); no machine gate beyond compile — visual verification is Task 7. Gate: `GOOS=linux CGO_ENABLED=1 go build ./cmd/tainer-menu` **inside a linux container or on CI** (cgo; expected not to link on the mac) and `go test ./cmd/tainer-menu/` for the pure parts on darwin with window.go excluded by `//go:build linux`.
- [ ] **Step 7: Commit** — `git commit -m "feat(menu-linux): the popup — the Mac dropdown, pixel for pixel, in Gio"`

### Task 3b: Dropdown parity completion (the Mac app grew past the 10-31 spec)

The current Mac dropdown carries four features the frozen spec inventory predates; Leni's ruling (2026-12-16) — "the menu app interface matches the mac menu app" — makes them requirements. Facts verified in the Mac sources: pod list = watch stream merged with `tainer list --json` (ListRefresher → StackState.applyList, stopped registered projects included); updates = `tainer update --check --json` on launch/daily/after-updates/manual (UpdateChecker.swift), per-pod update action `update <name> --yes --json` (ActionRunner.swift:224), bulk row visibility per BulkRowModel, `update resume` after tainer updates (ActionRunner.swift:237); Open Existing Project = folder/tainer.yaml pick (OpenProjectPanel.projectFolder) → `tainer start --plain` in that folder with OpenProjectCopy strings (ViewModels.swift:103, ActionRunner.swift:150-173); pagination: Mac pages by StackState.pageSize — RULED: Linux keeps scrolling instead (same information, a real window has no menu-height limit); note the deviation in the bring-up checklist.

**Files:**
- Modify: `cmd/tainer-menu/viewmodel.go` + test (listed-project merge, update badges, bulk row, check-for-updates row state)
- Create: `cmd/tainer-menu/listrefresh.go` + test (the `tainer list --json` merge, Mac cadence: on popup open and periodically while open)
- Create: `cmd/tainer-menu/updates.go` + test (UpdateChecker port: check cadence, per-pod + bulk update runs, `update resume`)
- Create: `cmd/tainer-menu/openproject.go` + test (portal file choice via org.freedesktop.portal.FileChooser, projectFolder validation logic ported, `start --plain` run with OpenProjectCopy strings)
- Modify: `cmd/tainer-menu/view.go`, `window.go` (menu rows: Check for updates with spinner, Open Existing Project…, per-pod Update buttons, bulk row)

**Interfaces:**
- Consumes: Task 3's `buildView`/`viewState`, `runAction`, notification sink; Task 1's watch state.
- Produces: viewState grows `updates` (checking flag, per-pod availability, bulk row model, tainer-release note line) and `listed` merge; on Linux the tainer self-update row is a passive availability note (self-update ships separately) — RULED, phrasing: "tainer <v> is out — update from your package manager".

- [ ] **Step 1: Failing viewmodel tests** — merge semantics (watch wins for live state, listed adds stopped projects), update badge sets, bulk-row visibility mirroring BulkRowModel, check-row spinner state.
- [ ] **Step 2–5:** implement each file TDD (RED→GREEN per piece); portal FileChooser behind an interface with a fake for tests; `projectFolder` validation as pure, tested logic.
- [ ] **Step 6: Gates** — `go test ./cmd/tainer-menu/` and `go test ./...` green on darwin, gofmt clean; linux cgo compile still deferred to Task 4.
- [ ] **Step 7: Commit(s)** — e.g. `feat(menu-linux): the dropdown learns what the Mac app learned — updates, open project, the full pod list`.

### Task 4: Build the cgo binary on the laptop

Ruling (Leni, 2026-12-16): no CI — compile on the Linux laptop (10.0.4.226, Ubuntu 26.04 amd64, SSH key auth, no passwordless sudo) or in a tainer instance. Laptop is primary; a tainer build pod is the fallback if arm64 cross-compiling from it fights back.

**Files:**
- Create: `scripts/build-menu-linux.sh` (runs ON a Debian/Ubuntu host: checks deps and prints the one `sudo apt-get install` line if missing — never sudoes itself; builds native-arch `tainer-menu`, and arm64 via `dpkg --add-architecture arm64` multiarch cross when the toolchain is present)
- Create: `scripts/menu-linux-remote.sh` (runs on the Mac: rsync the module to the laptop, run the build script there over ssh, scp binaries back to `dist/build/menu-linux/<arch>/tainer-menu`)
- Modify: `Makefile` (`menu-linux` target invoking the remote script; `linux-dist` stages the binaries and fails with a message naming `make menu-linux` when they're absent — binaries are cached, so the laptop is only needed when `cmd/tainer-menu` changed)

**Interfaces:**
- Consumes: Task 3's buildable-with-cgo `cmd/tainer-menu`.
- Produces: `dist/build/menu-linux/amd64/tainer-menu` (required) and `dist/build/menu-linux/arm64/tainer-menu` (best effort this task — if multiarch cross is blocked, the arm64 .deb ships without the menu app and the gap is recorded in the bring-up checklist for a follow-up via a tainer build pod).

- [ ] **Step 1: Write both scripts** (single-line commands; deps: golang-go or a pinned Go tarball under ~/.cache/tainer-build, libwayland-dev libx11-dev libxkbcommon-dev libxkbcommon-x11-dev libegl1-mesa-dev libgles2-mesa-dev libvulkan-dev).
- [ ] **Step 2: Verify amd64 end to end** — `make menu-linux` from the Mac; `file dist/build/menu-linux/amd64/tainer-menu` reports ELF x86-64; run `./tainer-menu --help`-equivalent smoke over ssh (binary starts and exits cleanly without a session bus? it should log and idle — smoke = exits 0 on `-version`; add a `-version` flag if absent).
- [ ] **Step 3: Attempt arm64 cross on the laptop** — record the outcome either way; wire into the same target when it works.
- [ ] **Step 4: Makefile staging + absent-binary message** — `make linux-dist` consumes the cache.
- [ ] **Step 5: Commit** — `git commit -m "build: the Linux menu binary builds on the Linux box and rides into the deb"`

### Task 5: Package it (.deb, Debian/Ubuntu)

**Files:**
- Create: `packaging/linux/tainer-menu.desktop`, `packaging/linux/tainer-menu-icon.png` (256×256 from `packaging/brand/` mark, committed)
- Modify: `packaging/linux/nfpm.yaml`

- [ ] **Step 1: Desktop entry** — `[Desktop Entry]` / `Type=Application` / `Name=tainer menu` / `Comment=Your pods, one click away` / `Exec=/opt/tainer/bin/tainer-menu` / `Icon=tainer-menu` / `Categories=Development;` / `X-GNOME-Autostart-enabled=true`.
- [ ] **Step 2: nfpm contents** — binary → `/opt/tainer/bin/tainer-menu` 0755; desktop file → `/etc/xdg/autostart/tainer-menu.desktop` and `/usr/share/applications/tainer-menu.desktop` 0644; icon → `/usr/share/icons/hicolor/256x256/apps/tainer-menu.png` 0644. `recommends: [gnome-shell-ubuntu-extensions]` is wrong outside Ubuntu — add nothing; doctor owns the hint (Task 6).
- [ ] **Step 3: Verify** — `make linux-dist` then `dpkg-deb -c dist/build/tainer_*_amd64.deb | grep tainer-menu` lists the four paths.
- [ ] **Step 4: Commit** — `git commit -m "build: tainer menu in the deb with session autostart"`

### Task 6: Doctor — menu app check on Linux

**Files:**
- Modify: the doctor login-item check site (follow where darwin's `login item` check lives; linux arm beside it)
- Test: `pkg/tainer/doctor/loginitem_linux_test.go` (new; injected paths/exec so it runs on darwin)

**Interfaces:**
- Check name stays `login item` (dashboard TITLES already maps it to "menu app").
- Produces on linux: SKIP "no menu app here" (binary absent); WARN "menu app won't start with your session" + hint "reinstalling the tainer package puts it back" (binary present, `/etc/xdg/autostart/tainer-menu.desktop` missing); on GNOME with the appindicator extension present-but-disabled: WARN "the menu icon has nowhere to appear" + hint "`tainer doctor --fix` turns the system tray on" — and `--fix` runs the same session-bus enable the menu app's self-heal uses (Task 2), then clears the self-heal marker so the app may heal again later; extension absent entirely (pure Debian GNOME): WARN with hint naming `gnome-shell-extension-appindicator` (installing packages is apt's job, not ours); otherwise OK "menu app starts with your session". Non-GNOME desktops skip the extension leg.

- [ ] **Step 1: Write the failing tests** — the five outcomes above, temp-dir paths + faked `gnome-extensions` output.
- [ ] **Step 2: Verify fail** — `go test ./pkg/tainer/doctor/ -run LoginItemLinux`
- [ ] **Step 3: Implement** — PASS, whole doctor package green.
- [ ] **Step 4: Commit** — `git commit -m "feat(doctor): the menu app check learns Linux — autostart and the GNOME tray"`

### Task 7: Laptop validation + bring-up notes

**Files:**
- Modify: `docs/superpowers/specs/2026-10-31-linux-bringup-checklist.md` (append "menu app" section)

- [ ] **Step 1: Append the checklist** — install the fresh .deb; enable `ubuntu-appindicators` (and confirm doctor's hint fires while disabled); icon shows the four states; left click opens the popup (anchoring note: Wayland places it, X11 anchors it); every row action works; failure notification appears (stop a pod underneath it); dashboard links open the browser; focus loss closes the popup; dark and light themes; autostart after logout/login; 0 pods and 20 pods.
- [ ] **Step 2: Run it on the laptop over SSH where possible** (install, doctor, service state) and hands-on for the visual items; record results in the checklist.
- [ ] **Step 3: Commit** — `git commit -m "docs: menu app bring-up results for Linux"`

---

## Self-review notes

- Spec coverage: dropdown inventory → Task 3 (popup mirrors MenuContent one to one — the spec's "design transfers one to one" is now literal); four icon states → Task 1 (restored renderer); watch client → Task 1 unchanged; zero-config install → Task 5 autostart; "shortcut, not a second dashboard" → viewmodel exposes only the inventory.
- Known deviations, all platform-forced and flagged to Leni (2026-12-16): **the menu is a regular window, not a popover: tainer's own teal title bar ("tainer menu", centred; a single close button; drag anywhere else on the bar — Mutter offers no server-side decorations and Gio's stock bar looked foreign; square corners, as Gio can't make window corners transparent), stays open until closed** — Wayland forbids a window placing itself by the tray, so a frameless popover landed wherever the compositor put it; Leni ruled a normal window over a fake popover (2026-12-16); tray left-click toggles it, Esc closes it; GNOME needs the (Ubuntu-preinstalled) appindicator extension enabled — doctor hints, nothing auto-enables; right-click context menu is a Linux extra (SNI idiom).
- Proportion: Tasks 1–2 restore tested code; Task 3 is the real build; CI (Task 4) exists because cgo ends mac-side cross-compiles — contained to the menu binary only.

### Task 3c: The window goes native — GTK4/libadwaita replaces Gio (ruled 2026-12-16)

Leni's ruling after three field passes flagged native-feel gaps (window behaviour, decorations, font rendering): "Gio is not right for the job and it must go." The original Gio rationale — cgo-free cross-compiles — died when Gio itself needed cgo and the laptop build pipeline was built; nothing is left to justify non-native rendering.

**Scope:** replace ONLY the window/drawing layer. Survives untouched: viewmodel.go (viewState derivation), actions.go, updates.go, listrefresh.go, openproject.go, trayheal*.go, the vendored systray + colour icons, watchclient.go, main.go's state plumbing. Removed: window.go, view.go (Gio), the Noto font embed, the 1.18 scale constant, the portal colour-scheme reader, the teal CSD bar, instance.go (GtkApplication's application-id machinery provides single-instance + remote activation natively — second launch Activates the primary, which presents the window).

**Decided hows:** gotk4 + gotk4-adwaita bindings; AdwApplicationWindow with AdwHeaderBar (native look, close-only is automatic for non-resizable); content as GtkListBox/GtkBox rows styled with GTK CSS using the brand palette; status pill = styled label; brand logos from the SVGs (librsvg) at native scale; dark/light follows AdwStyleManager automatically; watch events marshal to the main loop via glib.IdleAdd; tray left-click presents/hides the window in-process; Esc closes (GtkShortcut); updates/confirm/empty states driven from the unchanged viewState. Strings stay verbatim (the copy tests pin them). Build deps grow: libgtk-4-dev libadwaita-1-dev (+ their pkg-config graph); runtime libs stay Suggests (GNOME desktops ship GTK4/Adwaita; headless never runs the menu). First gotk4 compile is slow (large cgo bindings) — the laptop build cache absorbs it after once.

**Verification:** per-widget mapping tests where pure (viewState → row model already covered); on-device: all prior field checks repeated + text crispness vs a GTK app side-by-side; the render-harness tests that were Gio-specific are retired with Gio.
