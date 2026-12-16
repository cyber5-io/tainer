# Linux Menu App (tray) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship the tainer tray app on Linux — the menu-bar face of tainer, in the `.deb` — by resurrecting the retired Go systray app as a Linux-first client of `tainer watch --json`.

**Architecture:** The Go app deleted in `6814069ec8` ("build: ship the SwiftUI menu app and retire the Go one") was already the spec's designated Linux implementation: a watch-stream client over the vendored `fyne.io/systray` (pure-Go StatusNotifierItem + dbusmenu over D-Bus on Linux, no cgo). We restore it from the parent commit, strip its darwin-only custom views, align its copy with the current voice, and add it to the Linux packaging. macOS packaging and the SwiftUI app are untouched.

**Tech Stack:** Go, vendored `fyne.io/systray` fork (`third_party/systray`), nfpm `.deb`, XDG autostart.

**Spec:** `docs/superpowers/specs/2026-10-31-menu-app-design.md` (§Platform sequencing: Linux tray "consuming the identical watch stream; design transfers one to one; toolkit is the builder's call") and `docs/superpowers/specs/2026-10-31-host-bridge-design.md` §d (the Go systray app is the reference watch client). Toolkit call made here: the resurrected Go app, not a new GTK/Qt build.

## Global Constraints

- Copy voice (core/CLAUDE.md §Copy voice): user-facing strings never say podman/docker/engine/VM/container; status words are exactly HEALTHY / RECOVERING / UNREACHABLE / CONNECTING (Leni, 2026-12-14).
- No login, no account awareness, no features beyond the spec's dropdown inventory.
- No AI attribution anywhere; commit messages carry no Co-Authored-By per repo rule — **core repo rule overrides the harness default**.
- macOS is untouched: `make pkg-*` output identical, `apps/menu-macos` untouched, `go test ./...` on darwin stays green.
- Single-line shell commands in docs and scripts.
- Brand links only via `/go/` redirects: `https://tainer.dev/go/tainerapp`, `https://cyber5.io/go/tainerapp`.
- Dashboard deep links: `https://my.tainer.me` (front door), `https://my.tainer.me/pods/<name>` (pod detail).

## Review Focus

- GNOME without the AppIndicator extension: no SNI host on the bus — the app must keep running quietly (watching, ready for when a host appears), never crash or spin; the bring-up doc names the extension. (Task 5 doc; Task 1 keeps systray's stock behaviour, verify on laptop.)
- Watch stream dies or CLI missing: icon goes CONNECTING→UNREACHABLE via daemon-side timing; the restored backoff tests in `watchclient_test.go` must still pass unmodified (Task 1).
- More pods than slots (17+): extras are silently invisible in the slot model — the last slot must become "… and N more — open the dashboard" linking to my.tainer.me (Task 2 test).
- Daemon down at app launch: status shows CONNECTING, doctor row still works (it can wake the stack) (Task 2 manual step; watch tests cover the state).
- Light and dark trays: `TAINER_MENU_ICON` style env carries over; default must be legible on both — laptop checklist item (Task 5).

---

### Task 1: Resurrect the app and the vendored systray, Linux-first

**Files:**
- Restore: `cmd/tainer-menu/` (main.go, icon.go, watchclient.go, watchclient_test.go, preview.go, icon-mark.png, icon-source.svg, logo sources) from `6814069ec8^`
- Restore: `third_party/systray/` (whole tree) from `6814069ec8^`
- Modify: `go.mod`, `go.sum` (re-add `fyne.io/systray` + `replace` → `./third_party/systray`, godbus deps — copy the four lines removed by `6814069ec8`)
- Modify: `cmd/tainer-menu/main.go`

**Interfaces:**
- Produces: `cmd/tainer-menu` building for `linux/amd64` and `linux/arm64`; `runWatch(ctx, cli, onEvent)` and the `EngineData`/event types unchanged for Task 2.

- [ ] **Step 1: Restore the trees**

Run: `git checkout 6814069ec8^ -- cmd/tainer-menu third_party/systray` then re-add the go.mod/go.sum lines that commit removed (`git show 6814069ec8 -- go.mod go.sum` shows them).

- [ ] **Step 2: Run the restored tests to establish the baseline**

Run: `go test ./cmd/tainer-menu/`
Expected: PASS (watchclient tests are pure Go; fix only compile breakage from the current tree — e.g. moved packages — never test logic).

- [ ] **Step 3: De-darwin the app code**

In `main.go`: replace both `SetBrandView` rows with plain menu items — header `tainer <version>` (tooltip "Open tainer.dev", click → tainerURL) and footer `tainer is a Cyber5 product` (click → cyber5URL); version comes from the existing `-X main.version` ldflag (add `var version = "dev"` if absent). Replace `exec.Command("open", u)` with a GOOS switch: `xdg-open` on linux, `open` on darwin (darwin kept only so `go test ./...` runs on the dev Mac).

- [ ] **Step 4: Verify builds**

Run: `go test ./cmd/tainer-menu/ && GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/tainer-menu && GOOS=linux GOARCH=arm64 go build -o /dev/null ./cmd/tainer-menu && go build ./...`
Expected: all succeed (systray's linux path is pure Go — no cgo, cross-compiles from macOS).

- [ ] **Step 5: Commit**

`git add -A cmd/tainer-menu third_party/systray go.mod go.sum && git commit -m "feat(menu-linux): resurrect the Go tray app as the Linux menu app"`

### Task 2: Dropdown parity and current copy

**Files:**
- Modify: `cmd/tainer-menu/main.go`
- Test: `cmd/tainer-menu/menu_test.go` (new — pure functions only)

**Interfaces:**
- Consumes: Task 1's restored `EngineData`, `podInfo`, slot model.
- Produces: `statusLine(state appState, running, total int) string`, `overflowLine(hidden int) string` — exported-in-package pure helpers the tests pin.

- [ ] **Step 1: Write the failing tests**

```go
func TestStatusLine(t *testing.T) {
	cases := []struct{ s appState; run, tot int; want string }{
		{stateActive, 2, 5, "HEALTHY — 2 of 5 pods running"},
		{stateIdle, 0, 3, "HEALTHY — nothing running"},
		{stateRecovering, 0, 3, "RECOVERING — bringing tainer back"},
		{stateFailed, 0, 3, "UNREACHABLE — run doctor"},
	}
	for _, c := range cases {
		if got := statusLine(c.s, c.run, c.tot); got != c.want {
			t.Fatalf("statusLine(%v,%d,%d) = %q, want %q", c.s, c.run, c.tot, got, c.want)
		}
	}
}

func TestOverflowLine(t *testing.T) {
	if got := overflowLine(3); got != "… and 3 more — open the dashboard" {
		t.Fatalf("got %q", got)
	}
}
```

- [ ] **Step 2: Run to verify they fail**

Run: `go test ./cmd/tainer-menu/ -run 'TestStatusLine|TestOverflowLine'`
Expected: FAIL (undefined functions).

- [ ] **Step 3: Implement**

Extract the status-line text into `statusLine`, wire it where the status item is set. Add an **Open Control Dashboard** item (above the doctor row, click → `https://my.tainer.me`). Rename the doctor row to `Run Doctor — check & heal` (match the SwiftUI app). When pods exceed the slots, render the last slot as `overflowLine(hidden)` with a click → my.tainer.me (no submenu). Quit item: `Quit tainer menu` stays (quits the app, never the stack).

- [ ] **Step 4: Run the package tests**

Run: `go test ./cmd/tainer-menu/`
Expected: PASS, including the restored watchclient tests.

- [ ] **Step 5: Commit**

`git add cmd/tainer-menu && git commit -m "feat(menu-linux): dashboard row, overflow row, and the current voice"`

### Task 3: Ship it in the .deb

**Files:**
- Create: `packaging/linux/tainer-menu.desktop` (one file, installed to both XDG locations)
- Create: `packaging/linux/tainer-menu-icon.png` (256×256, rendered once from `packaging/brand/` mark SVG; committed)
- Modify: `Makefile` (linux-dist stages `tainer-menu` per arch), `packaging/linux/nfpm.yaml`

**Interfaces:**
- Consumes: Task 1's buildable `cmd/tainer-menu`.
- Produces: `.deb` containing `/opt/tainer/bin/tainer-menu`, `/etc/xdg/autostart/tainer-menu.desktop`, `/usr/share/applications/tainer-menu.desktop`, `/usr/share/icons/hicolor/256x256/apps/tainer-menu.png`.

- [ ] **Step 1: Desktop entry**

```ini
[Desktop Entry]
Type=Application
Name=tainer menu
Comment=Your pods, one click away
Exec=/opt/tainer/bin/tainer-menu
Icon=tainer-menu
Categories=Development;
X-GNOME-Autostart-enabled=true
```

- [ ] **Step 2: Makefile + nfpm**

In `linux-dist`'s per-arch loop, build `cmd/tainer-menu` alongside `tainer` into `$(LINUX_STAGE)` with the same LDFLAGS. Add the four nfpm `contents` entries (binary 0755, desktop file twice 0644, icon 0644).

- [ ] **Step 3: Verify the package**

Run: `make linux-dist` then `dpkg-deb -c dist/build/tainer_*_amd64.deb | grep -E 'tainer-menu'`
Expected: the four paths listed. (If `make linux-dist` needs the cyber-stack cross artifacts, run `make -C ../cyber-stack cross` first — engine code is unchanged.)

- [ ] **Step 4: Commit**

`git add Makefile packaging/linux && git commit -m "build: the Linux menu app rides in the deb with session autostart"`

### Task 4: Doctor knows about the menu app on Linux

**Files:**
- Modify: `pkg/tainer/doctor/platform_other.go` (or the linux check site — follow where `login item` is skipped off-darwin)
- Test: `pkg/tainer/doctor/loginitem_linux_test.go` (new; plain `_test.go` with a path override if the check reads a fixed path — mirror how `loginitem_test.go` fakes darwin)

**Interfaces:**
- Consumes: doctor `Result`/`add` plumbing; check name stays `login item` (dashboard TITLES maps it to "menu app" already).
- Produces: on linux, `login item` → OK "menu app starts with your session" when `/etc/xdg/autostart/tainer-menu.desktop` exists, WARN "menu app won't start with your session" + hint "reinstalling the tainer package puts it back" when the binary exists but the autostart file is missing, SKIP "no menu app here" when neither exists. Paths come through an overridable var/Options field so tests use a temp dir.

- [ ] **Step 1: Write the failing test** (three cases above, temp-dir paths)
- [ ] **Step 2: Run to verify it fails** — `go test ./pkg/tainer/doctor/ -run LoginItemLinux`
- [ ] **Step 3: Implement the check** (compiled for linux and darwin, selected by a GOOS guard or injected paths, so the test runs on the dev Mac)
- [ ] **Step 4: Run** `go test ./pkg/tainer/doctor/` — PASS
- [ ] **Step 5: Commit** — `git commit -m "feat(doctor): the menu app's session autostart gets a check on Linux"`

### Task 5: Laptop bring-up notes

**Files:**
- Modify: `docs/superpowers/specs/2026-10-31-linux-bringup-checklist.md` (append a "menu app" section)

- [ ] **Step 1: Append the manual checklist** — install the fresh .deb; KDE: icon appears natively; GNOME: needs the AppIndicator extension (`gnome-shell-extension-appindicator`) — name it as a known requirement, decide on laptop day whether the .deb should `Recommends:` it; verify the four icon states, pod actions, dashboard links, autostart after logout/login, dark and light trays, 17+ pods overflow row.
- [ ] **Step 2: Commit** — `git commit -m "docs: menu app bring-up steps for laptop day"`

---

## Self-review notes

- Spec coverage: dropdown inventory (brand header, status line, pod rows with actions, dashboard row, doctor, quit, footer) → Tasks 1–2; watch-stream client → restored unchanged (Task 1); packaging → Task 3; "zero login/config, icon is there after install" → Task 3 autostart; four icon states → restored `icon.go` unchanged.
- Deliberate deviations from the macOS dropdown, allowed by the spec's "toolkit is the builder's call": actions live in a submenu per pod (dbusmenu has no inline icon buttons), brand rows are text (no NSView equivalent), version sits in the header text rather than a chip.
- Non-goal honoured: no new features beyond the inventory; the overflow row is the spec's named builder decision.
