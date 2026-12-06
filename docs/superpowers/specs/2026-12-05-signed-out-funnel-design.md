# Signed-out Funnel — design

Status: DRAFT for Leni's review (2026-12-05).
Companion spec: `2026-12-05-settings-backup-design.md` (the backup the
welcome screen names as a benefit — build it first, ship together).
Context: `2026-10-31-tainer-accounts-design.md` (login never required for
local CLI/menu use; the dashboard requires it — that line is the funnel).

## Intent

Make the free account visible exactly three times, each framed around what
the user gains, and never again: a one-time welcome screen in the menu app
right after install, one quiet row in the menu while signed out, and a
dashboard login page that sells what's behind it. Nothing interrupts work.
A developer tool that nags gets uninstalled and complained about in
public — the anti-goal below is the most important line in this document.

## Goals

- Catch the post-install moment, when people are most willing to sign up.
- A persistent but static reminder in the menu for signed-out users.
- A login page that makes signing up feel like unlocking, not registering.
- Every surface says the account is free.

## Non-goals

- Any change to what requires login (the accounts spec's line stands:
  dashboard yes, CLI/menu local use never).
- Counters, badges, timed re-prompts, "maybe later" scheduling.
- A Windows/Linux welcome (no menu app there yet).

## Anti-goals

- Pop-ups, repeat dialogs, or anything that interrupts work. The welcome
  screen appears once, ever, per install. The menu row is a static line.
  No surface ever re-raises itself.
- Guilt wording. Everything is phrased around what the user gains.

## 1. Welcome screen (menu app)

A window the menu app (`apps/menu-macos`) shows once, on first launch
after a fresh install. The installer already auto-launches the menu app,
so this is the first thing a new user sees.

Content (final copy; builder lays it out):

- Headline: **"Tainer is running."**
- One line on what a free account adds: *"A free account adds the
  dashboard, backs up your settings, and will let you push sites live."*
- Primary button: **Create free account** → opens the browser at the
  dashboard signup (`https://my.tainer.me/signup`).
- Secondary button: **Sign in** → `https://my.tainer.me/login`.
- Plain link underneath: **Skip for now** → closes the window. No
  confirmation, no "are you sure".

Behaviour:

- Shown when `~/.config/tainer/menu-welcomed` does not exist; the file is
  written the moment the window shows (not on dismiss — a crash must not
  re-trigger it). Same pattern as the CLI's existing `welcomed` flag.
- **The stack auto-starts at the welcome moment** (Leni's decision,
  2026-12-05): the installer does not start the engine, so when the menu
  app launches and finds no `menu-welcomed` flag, it starts the engine
  and control pod in the background as the window appears — making the
  headline literally true and the buttons' target reachable. This
  auto-start happens only on that first flagged launch, not on every menu
  start. If a button is clicked before my.tainer.me answers, the window
  shows a brief starting state and opens the browser as soon as the
  router responds (the 1.5.x holding page covers the rest of the control
  pod's boot). Engine-start failure falls back to the existing
  DashboardGate behaviour and the window stays dismissible.
- Updates never touch `~/.config/tainer/`, so updates don't re-trigger.
  The uninstaller and the clean-slate script already remove the folder, so
  a genuine fresh install triggers again.
- Consequence, decided: a user upgrading from an older tainer also lacks
  the flag and sees the window once after that upgrade. Accepted — they
  are exactly the signed-out audience, and it is still once, ever.
- If the user is already logged in (flag missing but `whoami` says logged
  in), write the flag and show nothing.
- Re-showable any time via the menu entry below.

## 2. Menu rows

The dashboard link stays green, as is. Two additions, both plain rows:

- **Signed-out row**, directly before Quit, in the menu's accent blue,
  shown only when signed out: **"Sign in to open your dashboard (free)"**.
  Clicking opens `https://my.tainer.me/login`. It disappears once signed
  in. (Copy is Leni's two drafts merged: gain-framed, "free" kept.)
- **"Show Tainer Welcome Screen"**, before Quit, in the same grey as the
  utility rows, always present. Re-opens the welcome window (ignoring the
  flag; it does not rewrite it).

Live state: the menu re-checks login state via `tainer whoami --json`
each time the menu opens (NSMenu open is the natural hook — no polling
loop, run async off the open hook), and after the welcome window's
buttons are used. A login done in the CLI or browser is reflected the
next time the menu is opened; that lag is fine.

Ambiguity rules (offline, expired token, id.tainer.dev unreachable):
only a definite `loggedIn: false` shows the signed-out row, and only a
definite `loggedIn: true` suppresses the welcome window. Anything
ambiguous shows neither row change nor a welcome suppression — the
quiet default. The welcome's pre-check waits a bounded moment and fails
open to showing. The `menu-welcomed` flag mirrors the CLI `welcomed`
flag's semantics exactly (same base dir rules, unwritable means
welcomed).

## 3. CLI `tainer welcome`

Add one line to the existing quickstart screen, same register as the
rest: *"Optional: a free account adds the dashboard, settings backup, and
pushing sites live — `tainer signup`."* No behaviour change.

## 4. Dashboard (tainer-control)

- **Signup**: everywhere the signup line appears (login page link,
  `/signup` page heading), it says free — "Create your free account".
  No credit-card fields exist; the copy just has to say so.
- **Login page teaser**: the login page gains a short panel of what's
  inside — pods at a glance, start/stop from the browser, pod settings,
  updates — with a tasteful illustration. The illustration is the
  builder's (SVG, in-repo, matching the dashboard's dark default; no
  stock art, no external assets). Copy stays to one line per item.
- Email-verification expectation: after signup, the screen says plainly
  "we've sent a confirmation link — it brings you back here" (the mail's
  links land on my.tainer.me, which lands on the dashboard once
  verified/logged in). This is copy only; the flow already works.

## Order and release

Build the settings backup first (companion spec), then this funnel, and
release both in one tainer version + control image + menu update, so the
welcome screen's benefits line is true the day anyone sees it.

## What's left to the builder

- Welcome window layout, sizing, typography (match the menu app's
  existing style; it's a small fixed window, not a wizard).
- The login-page teaser's illustration and exact layout.
- Where the `/signup` route lives in tainer-control vs a redirect to the
  login page's signup tab — whatever the current routes make natural
  (`login`, `signup`, `forgot-password` routes all exist today).
- Testing: menu app logic in its existing test target; dashboard pages in
  tainer-control's vitest + browser-checks harness.

## Decisions made by Claude (flagged for Leni's veto)

- Upgraders without the flag see the welcome once (rationale above).
- Flag written at show-time, not dismiss-time.
- Welcome suppressed entirely for already-logged-in users.
- Menu login-state check on menu-open only; no background polling.
- Signed-out row opens the login page (not signup — people who have an
  account outnumber people mid-funnel at that row; the login page's
  teaser and signup link cover the rest).

## Revision — 2026-12-06 (Leni, after testing the built welcome window)

The dashboard already requires the account login (its auth runs the real
`tainer whoami`/`tainer login` on the host via the gateway), so a
signed-out "Open Control Dashboard" click lands on the login page. That
page is the funnel entrance; everything else was a second door to it.

- **Removed**: the native welcome window (gate, controller, flag, window),
  the blue signed-out menu row, the grey "Show Tainer Welcome Screen" row,
  and the menu's login-state tracking. The menu shows no login state.
- **Moved**: the welcome lives on the dashboard login page — it says that
  tainer is running, what the dashboard is, and that an account is free.
  Re-seeing it is just clicking Open Control Dashboard while signed out.
- **Kept**: the CLI `tainer welcome` account line, the "free" signup copy
  everywhere, the login-page teaser (now carrying the welcome copy), and
  the hidden `tainer control ensure --start` flag (a sound primitive,
  no longer called by the menu; the menu's watch stream still boots the
  stack on launch).
