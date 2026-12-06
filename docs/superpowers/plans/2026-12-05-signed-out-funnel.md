# Signed-out Funnel Implementation Plan

> **SUPERSEDED IN PART (2026-12-06):** after testing, the native welcome
> window, both menu rows, and the menu's login-state tracking (Tasks 2–5)
> were removed again in commit e2923a7c47 — the dashboard login page is the
> funnel. See the spec's "Revision — 2026-12-06" section. The CLI welcome
> line (Task 1) and the tainer-control copy/teaser (Task 6, now carrying
> the welcome copy) shipped as planned.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A one-time welcome window in the menu app, a signed-out menu row, an account line in CLI `tainer welcome`, and dashboard signup/login-page copy — all gain-framed, nothing interrupting.

**Architecture:** The menu app (SwiftUI, `apps/menu-macos`) gains login-state awareness via `tainer whoami --json` on menu open, a welcome window gated by a `menu-welcomed` flag file, and two menu rows; the stack auto-starts at the welcome moment through the existing CLI-action plumbing. tainer-control gains copy changes and a login-page teaser panel.

**Tech Stack:** Swift/SwiftUI (menu app, XCTest target exists), Go (one copy change in `cmd/tainer/welcome.go`), SvelteKit + vitest + browser-checks (tainer-control).

**Spec:** `docs/superpowers/specs/2026-12-05-signed-out-funnel-design.md`

**Prerequisite:** the settings-backup plan is built first (same release); the welcome copy names the backup.

## Global Constraints

- No pop-ups, no repeat dialogs, no counters; the welcome shows once per flag lifetime, every other surface is a static row.
- Only a definite `loggedIn: false` shows the signed-out row; only a definite `loggedIn: true` suppresses the welcome. Ambiguity (engine down, offline, parse failure) changes nothing.
- Exact copy, fixed by the spec: headline **"Tainer is running."**; benefit line **"A free account adds the dashboard, backs up your settings, and will let you push sites live."**; buttons **"Create free account"**, **"Sign in"**, link **"Skip for now"**; menu row **"Sign in to open your dashboard (free)"**; grey row **"Show Tainer Welcome Screen"**.
- URLs: signup `https://my.tainer.me/signup`, sign-in/row `https://my.tainer.me/login`.
- User-facing output never says "podman", "docker", or "engine" — the welcome's starting state says "Starting Tainer…".
- No Co-Authored-By or AI mentions in commits.

## Review Focus

Tests pinned to their owning tasks:

1. `whoami` returning garbage or a non-zero exit must count as ambiguous — row hidden, welcome not suppressed (Task 2: `testWhoamiGarbageIsAmbiguous`).
2. An unwritable config dir must mean "already welcomed", never a window on every launch (Task 3: `testUnwritableFlagDirMeansWelcomed`, mirroring `cmd/tainer/welcome.go`).
3. Clicking a welcome button before the router answers must show the starting state and still open the browser exactly once when it does (Task 4: `testButtonBeforeReadyOpensOnce`).
4. The re-show menu entry must not rewrite the flag nor re-trigger the auto-start (Task 4: `testReshowDoesNotAutostart`).
5. The login page teaser must not break the existing login form submit (Task 6: browser-check still passes).

---

### Task 1: CLI welcome line

**Files:**
- Modify: `cmd/tainer/welcome.go` (tainer repo)
- Test: extend its existing test (`cmd/tainer/welcome_test.go` or the golden it uses)

**Interfaces:** none new.

- [ ] **Step 1: Write the failing test** asserting the rendered welcome contains: `Optional: a free account adds the dashboard, settings backup, and pushing sites live — tainer signup`.
- [ ] **Step 2: Run to verify failure** — `go test ./cmd/tainer/ -run Welcome -v`.
- [ ] **Step 3: Implement** the one line, same register/styling as the screen's existing lines.
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(welcome): mention the free account`

### Task 2: Login state in the menu app

**Files:**
- Create: `apps/menu-macos/Sources/TainerMenu/AccountState.swift`
- Modify: `apps/menu-macos/Sources/TainerMenu/AppModel.swift` (hold it), the menu-open hook (where the menu already refreshes state on open)
- Test: `apps/menu-macos/Tests/.../AccountStateTests.swift` (same test target layout as the existing tests)

**Interfaces:**
- Produces: `enum LoginState { case signedIn(email: String?), signedOut, unknown }`; `struct AccountState { static func parse(whoamiJSON: Data?, exitCode: Int32) -> LoginState }` — `loggedIn: true` → signedIn, `loggedIn: false` with exit 0 → signedOut, anything else → unknown.
- Produces: `AppModel.loginState: LoginState` refreshed asynchronously on menu open via the existing CLI-runner (`tainer whoami --json`, the same invocation pattern `ListRefresher`/`ActionRunner` use), and after welcome-window button use.

- [ ] **Step 1: Write failing tests**: `testWhoamiLoggedInParses`, `testWhoamiLoggedOutParses`, `testWhoamiGarbageIsAmbiguous` (malformed JSON → .unknown), `testWhoamiNonZeroExitIsAmbiguous`.
- [ ] **Step 2: Run to verify failure** — `cd apps/menu-macos && swift test --filter AccountState`.
- [ ] **Step 3: Implement** parse + AppModel wiring (async off the open hook; state applies on the main actor).
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(menu): login state from tainer whoami`

### Task 3: Welcome flag and show-decision

**Files:**
- Create: `apps/menu-macos/Sources/TainerMenu/WelcomeGate.swift`
- Test: `WelcomeGateTests.swift`

**Interfaces:**
- Consumes: `LoginState` (Task 2).
- Produces: `struct WelcomeGate { let flagURL: URL; func shouldShow(login: LoginState) -> Bool; func markWelcomed(); }` — flag file `menu-welcomed` in the same base dir the CLI uses (`$XDG_CONFIG_HOME/tainer` else `~/.config/tainer`); semantics mirror `cmd/tainer/welcome.go`: missing + writable → show; `.signedIn` → markWelcomed and don't show; unwritable dir → treat as welcomed. `markWelcomed()` is called the moment the window shows.
- Produces: the decision runs once at app launch after a bounded (≤ 2 s) wait for the whoami pre-check; timeout counts as `.unknown` → show.

- [ ] **Step 1: Write failing tests**: `testShowsWhenFlagMissing`, `testSuppressedWhenFlagPresent`, `testSignedInWritesFlagAndSuppresses`, `testUnwritableFlagDirMeansWelcomed`, `testMarkWelcomedCreatesFile` (0644, parent created).
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(menu): welcome gate flag`

### Task 4: Welcome window and auto-start

**Files:**
- Create: `apps/menu-macos/Sources/TainerMenu/Views/WelcomeWindow.swift`, `apps/menu-macos/Sources/TainerMenu/WelcomeController.swift`
- Modify: `apps/menu-macos/Sources/TainerMenu/TainerMenuApp.swift` (launch hook), `AppModel.swift`
- Test: `WelcomeControllerTests.swift`

**Interfaces:**
- Consumes: Tasks 2, 3; the existing `ActionRunner` (CLI invocation), `DashboardGate` readiness (`Views/ViewModels.swift:86`) as the "my.tainer.me answers" signal; the existing dashboard-open URL plumbing.
- Produces: `final class WelcomeController { func onLaunch(); func showWelcome(autostart: Bool); }` — `onLaunch()`: WelcomeGate says show → `showWelcome(autostart: true)`, which (a) marks welcomed, (b) kicks the stack once in the background (run `tainer status --json` through ActionRunner — any engine command boots the daemon and ensures the control pod; the implementer may substitute whichever existing menu action the dashboard path already uses if one fits better), (c) presents the window. Button actions: open the spec URL immediately when `DashboardGate` reports ready; otherwise flip the window to a one-line starting state ("Starting Tainer…" + spinner, reusing the menu's existing spinner style) and open the browser exactly once on readiness, with a 90 s cap that falls back to opening the URL anyway (the holding page or the browser's own error is then honest). "Skip for now" closes, nothing else. Window: small fixed layout, app icon, headline, benefit line, two buttons, link — match the menu app's existing visual style; not a wizard.
- Produces: the grey menu row (Task 5) calls `showWelcome(autostart: false)` — no flag write, no stack kick.

- [ ] **Step 1: Write failing tests** (controller logic with a fake runner/gate, not UI): `testOnLaunchShowsOnceAndMarks` (second onLaunch → no second show), `testAutostartKicksStackOnce`, `testButtonBeforeReadyOpensOnce` (ready fires after click → exactly one browser-open call), `testButtonAfterReadyOpensImmediately`, `testReshowDoesNotAutostart`.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement** controller + SwiftUI window (browser-open behind a protocol so tests can fake it; real impl `NSWorkspace.shared.open`).
- [ ] **Step 4: Run to verify pass** — `swift test` whole package.
- [ ] **Step 5: Commit** — `feat(menu): welcome window with stack auto-start`

### Task 5: Menu rows

**Files:**
- Modify: the menu construction in `apps/menu-macos/Sources/TainerMenu/Views/` (where the Quit item and the green dashboard row are built)
- Test: extend the existing menu/view-model tests

**Interfaces:**
- Consumes: `AppModel.loginState` (Task 2), `WelcomeController.showWelcome(autostart: false)` (Task 4).
- Produces: directly before Quit, in order: the signed-out row **"Sign in to open your dashboard (free)"** (menu accent blue, shown only when `loginState == .signedOut`, opens `https://my.tainer.me/login`), then **"Show Tainer Welcome Screen"** (the grey utility style, always present).

- [ ] **Step 1: Write failing tests**: row present for `.signedOut`, absent for `.signedIn` *and* `.unknown`; welcome row always present; ordering before Quit.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to verify pass**, then `make menu-app` builds clean.
- [ ] **Step 5: Commit** — `feat(menu): signed-out row and welcome re-show entry`

### Task 6 (tainer-control): dashboard copy and login teaser

**Files:**
- Modify: `app/src/routes/login/+page.svelte`, `app/src/routes/signup/+page.svelte` (tainer-control repo)
- Create: `app/src/lib/assets/login-teaser.svg` (or inline component `LoginTeaser.svelte` beside the login page)
- Test: extend the login/signup page tests; run the browser-checks harness

**Interfaces:** none new; copy only plus one presentational component.

- [ ] **Step 1: Write failing tests**: signup heading/CTA renders "Create your free account"; post-signup state renders "we've sent a confirmation link — it brings you back here"; login page renders the teaser items "Your pods at a glance", "Start and stop from the browser", "Pod settings", "Updates" (one line each).
- [ ] **Step 2: Run to verify failure** — `cd app && npx vitest run src/routes/login src/routes/signup`.
- [ ] **Step 3: Implement** copy + teaser panel with an original in-repo SVG illustration (dark-default palette matching `app.css` tokens; no stock art, no external requests).
- [ ] **Step 4: Run to verify pass**, then `npm run test:browser` — the login form must still submit (Review Focus 5).
- [ ] **Step 5: Commit** — `feat(ui): free-signup copy and login teaser`

### Task 7: Release wiring check

- [ ] **Step 1:** Full test sweep: tainer `go test ./... -count=1`, `gofmt -l .`, `go vet ./...`; menu `swift test`; tainer-control `npx vitest run` + `npm run test:browser`.
- [ ] **Step 2:** Manual pass on this machine: remove `~/.config/tainer/menu-welcomed`, relaunch the menu app, watch the welcome appear with the stack booting, click "Sign in" before readiness and confirm single browser open onto the holding page → login; sign in and confirm the blue row disappears on next menu open; "Show Tainer Welcome Screen" re-opens without re-booting the stack.
- [ ] **Step 3: Commit** fixes — `fix(menu): findings from manual pass`. Release of both plans together happens via the normal `make release` + control image flow, outside this plan.
