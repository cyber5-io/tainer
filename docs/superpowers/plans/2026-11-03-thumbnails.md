# Pod Thumbnails Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pod cards show real screenshots of each running site, refreshed on the cadence chosen in Settings.

**Architecture:** The capture service in the control pod (`tainer-control/html/src/lib/server/capture.ts`, built and tested, never able to run) gets the two things it lacks: a browser, from a dedicated control app image (the node app image plus Chromium, still one app container), and a route to the sites, from a new `tainer network router --json` command whose address Chromium uses via `--host-resolver-rules=MAP *.tainer.me <ip>`. URLs, TLS and certificates stay `https://<name>.tainer.me`. A Settings cadence (when a pod starts / daily / only when I ask) gates the automatic captures; a server-side hourly tick handles daily.

**Tech Stack:** Go (tainer CLI), Alpine Containerfile + GitHub Actions (tainer-images), SvelteKit 3 / Svelte 5 / Tailwind v4 / vitest (tainer-control).

**Spec:** `docs/superpowers/specs/2026-10-31-control-webapp-design.md`, section "Thumbnails: the capture service". Decisions agreed with Leni on 2026-11-03, binding on this plan:
- The browser comes from a **dedicated control app image**, never a runtime install. The control pod keeps the same parts (web + app); only the app container's image changes. Other pods never carry a browser.
- In-pod, `*.tainer.me` resolves to `127.0.0.1`; the router (`tainer-router-web`) answers on the pod bridge (observed `172.17.0.2`, not stable), so the address is looked up per capture, never cached across router restarts.
- Cadence values: `start` (default: capture after a successful start from the dashboard), `daily` (start + refresh every running pod whose thumbnail is ≥ 24h old), `manual` (camera button only).
- **Publishing the image to ghcr waits for Leni's explicit go.** No pushes to any remote in any task.

## Global Constraints

- Repos and paths: tainer `/Users/lenineto/dev/cyber5-io/tainer`, tainer-images `/Users/lenineto/dev/cyber5-io/tainer-images`, tainer-control `/Users/lenineto/dev/cyber5-io/tainer-control` (webapp in `html/`). Each task names its repo; branch per repo named `thumbnails`, except Task 7's `control-image-switch`.
- Go: gofmt + go vet clean; cgo-linking tests need `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer SDKROOT=$(xcrun --show-sdk-path)`. Suite: `go test ./...`.
- Webapp: `npx vitest run` (404 tests at start), `npx svelte-check --threshold error`, `npx prettier --check src`. Tests select by data-*/aria only; text sizes as `text-[length:var(--text-*)]`; shared classes over bespoke CSS.
- **Never `npm run build` on the host in tainer-control/html** — it is the live pod mount. Build inside the pod: `./bin/tainer exec control app -- sh -c 'cd /var/www/html && TAINER_DOMAIN=my.tainer.me npm run build'`, then `timeout 240 ./bin/tainer restart control`, then verify the served CSS hash.
- User-facing copy never says podman/docker/engine/VM/container/image/Chromium/browser. Vocabulary: "previews".
- JSON envelope `"v": 1`; new shapes documented in `docs/api/cli-json-v1.md` with the existing drift-guard test pattern.
- Commits: no Co-Authored-By, no AI mentions. No pushes.
- Kill processes with SIGTERM, never -9.

## Review Focus

- Router restarted (new bridge IP) after the control pod started: the next capture must use the new address — the address is fetched per capture (Task 4 test: two captures, two lookups, each launch gets its own address).
- `tainer network router` with the router missing or stopped returns the standard error envelope (code `router-unavailable`), and the capture route turns that into `unavailable`, not a 500 (Tasks 1 and 4 tests).
- A router address that is not a plain IPv4 literal (empty, IPv6, `1.2.3.4 --foo`, hostname) never reaches Chromium's argv; capture proceeds without the rule and ends `unavailable` (Task 4 test).
- Cadence `manual` must stop the start hook's capture server-side, so an old tab or the menu app cannot bypass it (Task 5 test hitting the route with `?reason=start`).
- A capture request for a pod that is not running (stale tab, menu app, a pod stopped between the click and the request): never starts the pod and never launches Chromium; returns `not-running` (Task 4 test). Stopped cards keep their last preview if one exists and their camera stays disabled (Task 5 test).
- Daily tick while a manual capture is running: `capture` returns `cooldown`, the tick stops for this hour and leaves the rest for the next tick — no tight loop, no second Chromium (Task 6 test).

---

### Task 1: `tainer network router` (tainer repo)

**Files:**
- Modify: `pkg/tainer/engine/client.go` (add `ContainerIP`), `pkg/tainer/pod/start.go:653-690` (use it), `cmd/tainer/main.go` (`cmdNetwork` at ~3413: new `router` subcommand + usage line), `docs/api/cli-json-v1.md` (+ drift-guard test and golden alongside the existing network docs)
- Test: `pkg/tainer/engine/client_test.go` (or the package's existing pure-helper test file), `cmd/tainer/` alongside the existing network/json tests

**Interfaces:**
- Produces: `func ContainerIP(insp container.InspectResponse) string` — first non-empty `NetworkSettings.Networks[*].IPAddress`, else `NetworkSettings.IPAddress`, else `""` (nil-safe on `NetworkSettings`). `buildEndpoints` uses it instead of its inline loop.
- Produces: `tainer network router [--json]` → `{"v":1,"address":"172.17.0.2"}`; styled output prints the address. Router container `router.WebContainerName` missing, not running, or with no IP → exit non-zero with the standard error envelope, code `router-unavailable`, message `The tainer router is not running. Run tainer doctor.`

- [ ] **Step 1:** Failing tests: `ContainerIP` — Networks entry wins; empty Networks falls back to top-level; nil NetworkSettings → `""`. Command — JSON golden for the success shape; router-missing → `router-unavailable` envelope (follow the cmd package's existing fake-engine pattern for inspect).
- [ ] **Step 2:** `go test ./pkg/tainer/engine/ ./cmd/tainer/` → FAIL.
- [ ] **Step 3:** Implement; replace `buildEndpoints`' inline loop with `engine.ContainerIP`.
- [ ] **Step 4:** `go test ./...` → PASS; gofmt/vet clean. Document the shape in cli-json-v1.md under `network`.
- [ ] **Step 5:** Commit `feat(cli): tainer network router reports the router's pod-network address`.

### Task 2: Control app image (tainer-images repo)

**Files:**
- Create: `control-app/Containerfile`
- Modify: `.github/workflows/build-images.yml` (every matrix that lists `nodejs-app-22` gets a `control-app-22` sibling: per-arch build and manifest jobs), `docs/0.9-images.md` (one row)

**Interfaces:**
- Produces: image `ghcr.io/cyber5-io/tainer-control-app:node-22` (multi-arch, same tag scheme as `tainer-nodejs-app:node-22`).

- [ ] **Step 1:** Containerfile:
  ```
  ARG NODE_VERSION=22
  FROM ghcr.io/cyber5-io/tainer-nodejs-app:node-${NODE_VERSION}
  RUN apk add --no-cache chromium nss freetype harfbuzz ttf-freefont font-noto-emoji
  ENV TAINER_CHROMIUM_PATH=/usr/bin/chromium
  ```
  Header comment in the house style (see `node-app/Containerfile`): the control pod's app container — node app plus a headless browser for pod previews; no other project type uses it. Entrypoint/CMD inherited.
- [ ] **Step 2:** Matrix entries: `name: control-app-22`, `file: control-app/Containerfile`, `tag: control-app`, `build-args: NODE_VERSION=22`, `version-tag: "node-22"`, `latest: true`. The build job must run after the `nodejs-app` manifest exists — mirror how other derived images (e.g. `react-app` on `tainer-node`) order their dependency in this workflow.
- [ ] **Step 3:** Validate: `python3 -c "import yaml,sys; yaml.safe_load(open('.github/workflows/build-images.yml'))"` → no error; `grep -c control-app .github/workflows/build-images.yml` ≥ the number of matrices touched. (No local engine can build images; CI validates the build on publish, and Task 8's in-pod proof validates the package set on the same Alpine 3.24 base.)
- [ ] **Step 4:** Commit `feat(control-app): control pod app image with a headless browser for previews`. **Do not push.**

### Task 3: Settings document grows a cadence (tainer-control repo)

**Files:**
- Modify: `html/src/lib/server/settings.ts`, `html/src/routes/api/settings/+server.ts`, `html/src/routes/(app)/+layout.server.ts`
- Test: `html/src/lib/server/settings.test.ts`, `html/src/routes/api/settings/settings.test.ts`

**Interfaces:**
- Produces: `type PreviewCadence = 'start' | 'daily' | 'manual'`; `Settings { typeColors: Record<string,string>; previews: PreviewCadence }`; `readSettings(dir?)` defaults `previews: 'start'` (unknown value → `'start'`); `saveSettings(patch: unknown, dir?): Promise<Settings>` merges only the valid fields present in the patch (`typeColors` replaced wholesale when present, `previews` when valid) and writes atomically. `saveTypeColors` is removed; PUT `/api/settings` calls `saveSettings(body)`. Layout data gains `previews`.

- [ ] **Step 1:** Failing tests: default `previews` is `'start'`; `saveSettings({ previews: 'daily' })` keeps existing typeColors; `saveSettings({ typeColors: {...} })` keeps existing previews; `previews: 'hourly'` is ignored; route PUT `{ previews: 'manual' }` → 200 `{ v:1, typeColors:{}, previews:'manual' }`. Update existing tests for the new shape.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** full vitest PASS. **Step 5:** Commit `feat(settings): preview cadence in the settings document`.

### Task 4: Captures reach pods through the router (tainer-control repo)

**Files:**
- Create: `html/src/lib/server/capture-pod.ts`, `html/src/lib/server/capture-pod.test.ts`
- Modify: `html/src/lib/server/capture.ts`, `html/src/routes/api/thumbnail/[name]/+server.ts`
- Test: `html/src/lib/server/capture.test.ts`, `html/src/routes/api/thumbnail/[name]/thumbnail.test.ts`

**Interfaces:**
- Produces (capture.ts): `export function resolverRule(address: string | undefined): string | null` → `--host-resolver-rules=MAP *.tainer.me <address>` only for a strict dotted-quad IPv4 (each octet 0-255, no leading/trailing space); else `null`. `CaptureDeps.routerAddress?: string`; `Launcher` options gain `args: string[]` (the existing four flags, plus the rule when non-null); `defaultLauncher` passes `args` through.
- Produces (capture-pod.ts): `export async function capturePod(name: string, deps?: { cli?: typeof cli; capture?: typeof capture }): Promise<CaptureResult | 'not-running'>` — `cli('status',[name])` for `state` and the domain; `state !== 'running'` (including a status lookup that fails) → `'not-running'` with no router lookup and no capture, so a preview never starts a pod; otherwise domain → `thumbnailUrl`; `cli('network',['router'])` for `address` (a `GatewayError` or missing field → `undefined`); then `capture(name, url, { routerAddress })`. No URL → `'unavailable'` without calling capture. POST `/api/thumbnail/[name]` delegates to it.

- [ ] **Step 1:** Failing tests: `resolverRule` accepts `172.17.0.2`; rejects `''`, `undefined`, `::1`, `256.1.1.1`, `1.2.3.4 --foo`, `router.local`, ` 1.2.3.4`. Capture passes the rule in launcher `args` when given an address and omits it otherwise (fake launcher records args). `capturePod`: two consecutive calls with the router lookup returning `172.17.0.2` then `172.17.0.9` hand capture those two addresses in order; router lookup throws `GatewayError` → capture still called with `routerAddress: undefined`; status lookup with no domain → `'unavailable'`, capture not called; `state: 'stopped'` and `state: 'partial'` → `'not-running'`, neither the router lookup nor capture called; status lookup throwing `GatewayError` → `'not-running'`. Route test: POST for a stopped pod → 202 `{ status: 'not-running' }`. Route test keeps its existing behaviour through the delegate.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** full vitest PASS. **Step 5:** Commit `feat(previews): reach pod sites through the router`.

### Task 5: Cadence in Settings and the start hook (tainer-control repo)

**Files:**
- Modify: `html/src/lib/components/SettingsPanel.svelte` (replace the disabled `[data-thumbnails]` select), `html/src/routes/(app)/settings/+page.svelte` (pass `previews`), `html/src/lib/pod-actions.ts` (`thumbnailHook.refresh` → `?reason=start`), `html/src/routes/api/thumbnail/[name]/+server.ts`
- Test: `html/src/lib/components/ControlPages.reactivity.test.ts` (settings block), `html/src/routes/api/thumbnail/[name]/thumbnail.test.ts`, `html/src/lib/pod-actions.test.ts`

**Interfaces:**
- Consumes: Task 3 `PreviewCadence`, `readSettings`, PUT `/api/settings`; Task 4 `capturePod`.
- Produces: SettingsPanel prop `previews?: PreviewCadence` (default `'start'`); a radiogroup `aria-label="Preview refresh"` styled exactly like the Theme control, options labelled `When a pod starts` / `Daily` / `Only when I ask`, each `data-preview-cadence="<value>"`; choosing one PUTs `{ previews }` and shows the hint line for the current choice (`Previews refresh after a pod starts.` / `Previews also refresh once a day for running pods.` / `Previews refresh only when you press the camera on a pod.`). Save failure shows the same error style as the colour picker, `data-cadence-error`. POST `/api/thumbnail/[name]?reason=start` with cadence `manual` → 202 `{ status: 'skipped' }` and no capture; without `reason`, always captures (the camera button).

- [ ] **Step 1:** Failing tests: radiogroup renders with `start` checked by default and the matching hint; clicking `Daily` PUTs `{ previews: 'daily' }` and checks it; failed PUT shows `[data-cadence-error]`; the old `[data-thumbnails]` select is gone (update the existing settings test). Route: manual + `reason=start` → skipped, capturePod not called; manual + no reason → capturePod called. pod-actions: the start hook POSTs `/api/thumbnail/<name>?reason=start`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** full vitest + svelte-check + prettier PASS. **Step 5:** Commit `feat(settings): choose when pod previews refresh`.
- [ ] **Step 6 (stopped cards, `html/src/lib/components/PodCard.svelte`, test in `PodCard` tests):** a stopped or unknown card tries the saved preview (`GET /api/thumbnail/<name>`, same `<img>` path as a running card) and shows it dimmed (`grayscale` + reduced opacity, transition off under reduced motion) with the existing `stopped`/`unknown` label as a small overlay pill, `data-stopped-preview`; when the image fails to load (404), it falls back to today's stopped placeholder (pods icon + label). The camera button stays `disabled` whenever the pod is not running, with title `Start the pod to refresh its preview`. Failing tests first: stopped card renders an `<img>` with the thumbnail src; after its `error` event the pods-icon placeholder renders; the camera button is disabled for stopped and partial pods and its click never calls `onaction`. Commit `feat(previews): stopped pods keep their last preview`.

### Task 6: Daily refresh tick (tainer-control repo)

**Files:**
- Create: `html/src/lib/server/preview-scheduler.ts`, `html/src/lib/server/preview-scheduler.test.ts`
- Modify: `html/src/hooks.server.ts` (add `export const init`)

**Interfaces:**
- Consumes: Task 3 `readSettings`; Task 4 `capturePod`; `thumbnailDir()`; `cli('list')` → `{ v:1, projects:[...] }` (shape in tainer's `docs/api/cli-json-v1.md` § `list`).
- Produces: `export async function refreshStale(deps: { settings: () => Promise<Settings>; running: () => Promise<string[]>; age: (name: string) => Promise<number | null>; capture: (name: string) => Promise<CaptureResult>; now: () => number }): Promise<string[]>` — returns the names captured. Does nothing unless `previews === 'daily'`. A pod is stale when `age` is `null` (no file) or `now - mtime ≥ 86_400_000`. Sequential; the first `'cooldown'` ends the tick. `export function startPreviewScheduler(intervalMs = 3_600_000): () => void` — first tick after 60s, then every interval, timers `unref()`'d, idempotent across HMR via a `globalThis` symbol; returns a stop function. Wire the real deps (running = list rows that are running, by name; age = `stat(thumbnailDir()/<name>.png).mtimeMs`). Every error inside a tick is swallowed (logged once per tick to stderr) so the server never crashes.

- [ ] **Step 1:** Failing tests (fake deps, fake clock): cadence `start` → no captures; daily with pods `a` (no file), `b` (25h old), `c` (1h old) → captures `['a','b']` in order; `capture` returning `'cooldown'` on `a` → returns `[]` and `b` never attempted; `running` throwing → resolves `[]`; `startPreviewScheduler` called twice registers one timer (use vitest fake timers) and its stop function clears it.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** full vitest + svelte-check PASS. **Step 5:** Commit `feat(previews): daily refresh for running pods`.

### Task 7: Control pod uses the control image (tainer repo, branch `control-image-switch`, NOT merged until the image is published)

**Files:**
- Modify: `pkg/tainer/pod/types.go` (`ImageRef`, RoleApp case)
- Test: `pkg/tainer/pod/types_test.go` (existing ImageRef table)

**Interfaces:**
- Produces: `ImageRef(m, RoleApp)` for a manifest whose `Project.Name` satisfies `tainer.IsPinnedProject` → `<repo>/tainer-control-app:node-<m.Runtime.Node>`; every other project and role unchanged; `TAINER_IMAGE_REPO`, smoke and legacy modes unchanged. `update --check` picks it up through ImageRef with no further change.

- [ ] **Step 1:** Failing table rows: control/nodejs/node 22 → `ghcr.io/cyber5-io/tainer-control-app:node-22`; a non-pinned nodejs project still gets `tainer-nodejs-app:node-22`; control's web role still `tainer-caddy-web:2-alpine`.
- [ ] **Step 2:** FAIL. **Step 3:** Implement. **Step 4:** `go test ./...` PASS. **Step 5:** Commit `feat(pod): the control pod runs the control app image` on `control-image-switch`. Leave unmerged; the ledger records it as waiting on publish.

### Task 8: End-to-end proof (controller, with Leni)

No code. Ordered, each step needs the previous:
- [ ] Leni swaps the binary built from tainer `thumbnails` (Task 1 merged, Task 7 NOT merged): `sudo rm /opt/tainer/bin/tainer && sudo cp /Users/lenineto/dev/cyber5-io/tainer/bin/tainer /opt/tainer/bin/tainer`.
- [ ] Temporary browser in the running control pod (lost on the next recreate — proof only): `./bin/tainer exec control app -- apk add --no-cache chromium nss freetype harfbuzz ttf-freefont font-noto-emoji`. Expected: installs on Alpine 3.24 with no missing packages (this validates Task 2's package set).
- [ ] In-pod build + restart control (Global Constraints sequence); verify served CSS hash.
- [ ] Leni presses the camera on two running pods (one WordPress, one Node). Expected: both cards show screenshots within ~15s; `data/thumbnails/<name>.png` exists for each. Measure the control pod's peak memory during a capture against its 1G budget (report the number; > 800M is a finding).
- [ ] Settings → `Only when I ask`, stop/start a pod from the dashboard → no new capture (png mtime unchanged).
- [ ] With Leni's explicit go: push tainer-images, let CI publish `tainer-control-app:node-22`, merge `control-image-switch`, rebuild the binary, Leni swaps it again, `tainer update control`, repeat the camera check on the published image.
