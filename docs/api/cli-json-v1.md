# Tainer CLI JSON contract, v1

This is the single reference for anything that consumes `tainer ... --json`: the control webapp, the menu app, and scripts. Build against this page, not against the code.

Applies from tainer 1.4 (CyberStack with the host bridge). Everything here is version `"v":1`.

## Which test guards which example

Examples are copied from the tests' own golden strings, so the page and the code cannot drift apart silently. `TestAPIDocMatchesGolden` additionally fails if the `tainer api` and error-envelope examples below stop matching the code.

| Example in this page | Guarded by |
| --- | --- |
| `tainer api --json` output | `TestAPIListsAllJSONCommands` (`cmd/tainer/api_test.go`) |
| Error envelope | `TestJSONErrorEnvelopeAndExit` (`cmd/tainer/jsonenv_test.go`) |
| `delete` documents and refusals | `TestJSONSnapshotDelete` against `delete-*.golden`, `TestDeleteJSONRequiresYes`, `TestDeletePinnedRefused` (`cmd/tainer/delete_test.go`) |
| `settings` and `folders` documents and refusals | `TestJSONSnapshotSettings` against `settings.golden`, `TestJSONSnapshotFolders` against `folders.golden`, `TestSettingsSetRefusals`, `TestFoldersErrors` (`cmd/tainer/settings_test.go`, `cmd/tainer/folders_test.go`) |
| `destroy --clean` refusal | `TestAPIDocMatchesGolden` (`cmd/tainer/api_test.go`), `TestDestroyMovedFlagsPointAtDelete` (`cmd/tainer/destroy_test.go`) |
| `update --check` document | `TestJSONSnapshotUpdateCheck` against `update-check.golden` (`cmd/tainer/jsonsnap_test.go`), and `TestUpdateCheckRejectsCombinedModes` (`cmd/tainer/updatecheck_test.go`) |
| `update-failed` envelope | `TestFailedUpdateAndNetworkEmitEnvelope` (`cmd/tainer/jsonenv_test.go`) |
| Single-shot documents (status, doctor, start, stop, destroy, init, db, update, network) | `TestJSONSnapshot*` against `cmd/tainer/testdata/json/*.golden` (`cmd/tainer/jsonsnap_test.go`). The goldens omit `"v"`; the test requires the live output to equal the golden plus `"v":1` |
| `list` document | `TestJSONSnapshotList` against `list-v1.golden`, and `TestJSONListEnvelope` |
| `watch` relay, `watch-ended` | `TestWatchStreamEOF`, `TestWatchRequiresJSON` (`cmd/tainer/watch_test.go`) |
| Event lines (`hello`, `engine`, `pod`, `progress`) | `TestEnvelopeShape` and `TestTimestampsAreMilliseconds` in the CyberStack repo (`internal/events`) |
| `logs` lines | `TestLogsJSONLineShape` (`cmd/tainer/json_gaps_test.go`) |
| `doctor` document, skip hints | `TestDoctorJSONShape`, `TestDoctorJSONSkipCarriesReason` |
| `config` document | `TestConfigJSONShape` |
| `config options` document | `TestJSONSnapshotConfigOptions` against `config-options.golden`, `TestOptionsPerType` (`pkg/tainer/manifest/options_test.go`) |
| `config set` document and refusals | `TestJSONSnapshotConfigSet` against `config-set.golden` and `config-set-nochange.golden`, `TestConfigSetRefusesInvalidValuesWithoutWriting`, `TestConfigSetUnknownKeyAndBadUsage` (`cmd/tainer/config_set_test.go`) |
| `exec` lines | `TestExecJSONStreamShape`, `TestExecJSONRefusesTTY` |
| `login`, `whoami`, `logout` documents | `TestLoginJSONReadsStdinAndStoresSession`, `TestWhoamiLoggedOutDocument`, `TestLogoutClearsStore` (`cmd/tainer/login_test.go`) |
| `signup`, `password-reset` documents and failure slugs | `TestSignupJSONReadsStdin`, `TestSignupJSONWeakPassword`, `TestSignupWithEmailArgPromptsOnlyForPassword`, `TestPasswordResetJSON`, `TestPasswordResetInvalidEmail` (`cmd/tainer/signup_test.go`) |
| Gateway behaviour | `internal/controlapi/server_test.go` in the CyberStack repo |

## 1. The envelope

Every single-shot document is one JSON object whose first key is `"v":1`, written to stdout (pretty-printed). Every NDJSON line is one compact object that also starts with `"v":1`, newline-terminated.

Timestamps in every payload are RFC 3339 in UTC with exactly three fractional digits, for example `2026-10-31T12:00:00.123Z`. Millisecond precision is contractual: nanosecond strings break strict parsers such as Swift's `ISO8601DateFormatter`.

Add `--json` to a command to get this output. The gateway (section 8) always adds it for you.

### Discovery

`tainer api --json` lists every command that accepts `--json`. `stream` is true for commands that emit NDJSON instead of one document.

```json
{"v":1,"commands":[{"name":"status","json":true,"stream":false},{"name":"list","json":true,"stream":false},{"name":"init","json":true,"stream":false},{"name":"start","json":true,"stream":false},{"name":"stop","json":true,"stream":false},{"name":"restart","json":true,"stream":false},{"name":"destroy","json":true,"stream":false},{"name":"delete","json":true,"stream":false},{"name":"db","json":true,"stream":false},{"name":"update","json":true,"stream":false},{"name":"network","json":true,"stream":false},{"name":"doctor","json":true,"stream":false},{"name":"logs","json":true,"stream":true},{"name":"exec","json":true,"stream":true},{"name":"config","json":true,"stream":false},{"name":"api","json":true,"stream":false},{"name":"watch","json":true,"stream":true},{"name":"login","json":true,"stream":false},{"name":"signup","json":true,"stream":false},{"name":"password-reset","json":true,"stream":false},{"name":"logout","json":true,"stream":false},{"name":"whoami","json":true,"stream":false},{"name":"backup","json":true,"stream":false},{"name":"folders","json":true,"stream":false},{"name":"settings","json":true,"stream":false}]}
```

Without `--json`, `tainer api` and `tainer watch` print a plain-text usage error on stderr and exit 1. They have no human mode.

## 2. Errors

A command that could not run prints exactly this on stdout and exits 1:

```json
{"v":1,"error":{"code":"watch-ended","message":"the event stream ended"}}
```

`code` is a stable kebab-case slug for programs to branch on. `message` is human text; show it but do not parse it.

### The discriminator rule

An output is an error if and only if it has a top-level `"error"` object. Nothing else tells you.

Report commands, which are `status`, `doctor` and `update --all`, are different on one point. When they ran but found bad content (an unhealthy doctor run, an `update --all` where some pods failed), they print their normal document and exit 1. That is not a transport failure and not an error envelope. Read the document; do not treat the exit status alone as "the command failed to run". The error envelope is reserved for runs that could not execute at all.

`status` exits 1 only when `daemon.reachable` is false, and it still prints the full document. Read `daemon.reachable`, not the exit status; stopped pods and per-project `queryError` do not affect the exit code.

`update <project>` is the single-target form: a failure there is an error envelope (`update-failed`). `update --all` is the report form: per-pod results, including failures, are inside the document (`pods[].updated` and `pods[].error`).

Example of an error with a document-shaped command:

```json
{"v":1,"error":{"code":"update-failed","message":"pull failed"}}
```

`destroy` never prompts and only clears the pod's containers. The old `--clean`, `--nuke` and `--keep-images` flags are refused with `use-delete`, pointing at `tainer delete`:

```json
{"v":1,"error":{"code":"use-delete","message":"destroy keeps your files now. To remove them too, run `tainer delete blog --clean`."}}
```

### Slugs

| Slug | Meaning |
| --- | --- |
| `stack-unreachable` | The tainer stack could not be reached or started. |
| `stack-unavailable` | The stack is not running and tainer cannot start it (package not installed, or the user lacks the required group on Linux). |
| `unsupported-os` | This operating system is not supported. |
| `invalid-arguments` | Unknown flag or bad usage. |
| `no-project-here` | No project given and none found from the working directory. |
| `project-not-found` | The named project is not registered, or its manifest file cannot be read. |
| `manifest-invalid` | The manifest exists but does not parse or validate. |
| `unknown-project-type` | The project type is not supported. |
| `init-failed` | Project creation failed. |
| `start-failed` | Start failed. |
| `stop-failed` | Stop failed. |
| `destroy-failed` | Destroy failed. |
| `delete-failed` | Delete failed part-way for a reason with no more specific slug. |
| `export-failed` | `delete --clean`: the database couldn't be exported — tainer starts a stopped pod itself first, so this is a real failure. Nothing was changed; retry, or use plain `delete` or `--nuke`. |
| `unsafe-folder` | `init` (the `--dir` folder, or the working directory) and `delete --clean` or `--nuke` refuse your home folder, or any folder that is, sits inside, or holds tainer's own files (its settings folder and `~/.cyberstack`). `settings set default-dir` refuses the same folders, except your home folder itself, which is fine as the default. Plain `delete` still works. |
| `flag-conflict` | `delete` was given both `--clean` and `--nuke`. |
| `use-delete` | `destroy` was given `--clean`, `--nuke` or `--keep-images`; removing files is `tainer delete`. |
| `unknown-setting` | `settings set` was given a key that isn't a setting. Today only `default-dir` exists. |
| `not-a-folder` | The path is a file, or (for `folders`) doesn't exist or isn't a folder. For `init --dir` a file at the path means nothing is created. |
| `invalid-folder` | `settings set default-dir` got a path that isn't absolute or isn't an existing folder. `init --dir` fails with it when the path isn't a full path (or `~/...`) or the folder can't be created. |
| `folder-required` | `folders` needs a path. |
| `folder-unreadable` | `folders`: the folder exists but you can't read it. |
| `update-failed` | Update failed (single-target update). |
| `pod-busy` | A pod part couldn't be replaced or removed because its files were still in use (start, restart, update, destroy). Retrying later or restarting the pod usually clears it. |
| `network-switch-failed` | Switching the network mode failed. |
| `router-unavailable` | The tainer router is missing, stopped, or has no address on the pod network. |
| `db-export-failed` | Database export failed. |
| `db-import-failed` | Database import failed. |
| `missing-input-file` | An input file argument is required but absent. |
| `input-unreadable` | The input file could not be read. |
| `confirmation-required` | A destructive action needs `--yes` under `--json` (or when not at a terminal). `delete` is the one that asks. |
| `exec-tty-unsupported` | `exec --json` was asked for a TTY or interactive stdin. |
| `exec-failed` | The command could not be started in the container. |
| `role-not-found` | The project has no container with that role. |
| `logs-unavailable` | Logs could not be read, or a line exceeded 4 MiB. |
| `backup-off` | `backup now`: settings backup is not turned on on this machine (not logged in, or no backup key yet). |
| `backup-failed` | `backup now`: the backup could not be made. The message says why; `log in again to resume backups` means the account's backup key changed. |
| `restore-failed` | `backup restore`: nothing was restored. The message says why, e.g. the machine already has projects (use `--overwrite`), or the backup was made with a different backup key. |
| `login-failed` | `login`: the email or password is wrong. |
| `email-unverified` | `login`: the account's email address is not verified yet. |
| `too-many-attempts` | `login`, `signup`, `password-reset`: too many attempts; try again later. |
| `weak-password` | `signup`: the password is shorter than 10 characters. |
| `password-too-long` | `signup`: the password is longer than 128 characters. |
| `invalid-email` | `signup`, `password-reset`: the accounts service rejected the address as malformed. |
| `id-unreachable` | The tainer accounts service could not be reached, or answered with a server error. |
| `pod-pinned` | The pod is pinned and cannot be stopped, destroyed or deleted. |
| `watch-ended` | The event stream ended (see section 4). |
| `internal-error` | A bug or an unrepresentable result. |
| `command-failed` | Catch-all for failures that carry no more specific slug. Treat unknown slugs the same way. |

Consumers must tolerate slugs they do not know. New slugs are additive.

### Breaking changes versus tainer before 1.4

- `list --json` was a bare array. It is now `{"v":1,"projects":[...]}`.
- A failed `update` or `network set` used to print a result document with failure fields. It now prints the error envelope and exits 1.
- Every pre-existing document gains `"v":1` as its first key; no other key changed.

## 3. Event families

`tainer watch --json` (section 4) and the gateway's `GET /v1/watch` stream one envelope per line: `{"v":1,"ts":...,"type":...,"data":...}`. There are four families. A consumer must ignore unknown `type` values and unknown fields.

`hello` is always the first line. It carries the full current state so a consumer never needs a separate query:

```json
{"v":1,"ts":"2026-10-31T12:00:00.000Z","type":"hello","data":{"engine":{"state":"healthy","since":"2026-10-31T12:00:00.000Z","detail":"ok"},"pods":[{"name":"blog","domain":"blog.tainer.me","state":"partial","running":1,"total":2}]}}
```

`pods` is `[]` when there are none, never `null`.

`engine` is sent when the engine state changes. `state` is `healthy`, `recovering` or `failed`. The daemon owns the timing: `recovering` becomes `failed` after 60 seconds unhealthy.

```json
{"v":1,"ts":"2026-10-31T12:00:00.000Z","type":"engine","data":{"state":"healthy","since":"2026-10-31T12:00:00.000Z","detail":"ok"}}
```

`pod` is sent when one pod's state changes. `state` is `running`, `stopped` or `partial`. While the engine is not healthy the pod table is frozen at its last known values, so a UI should show pod states subordinate to the engine state.

```json
{"v":1,"ts":"2026-10-31T12:00:00.000Z","type":"pod","data":{"name":"blog","domain":"blog.tainer.me","state":"partial","running":1,"total":2}}
```

`progress` reports a long operation (section 7). `percent` is `-1` when unknown.

```json
{"v":1,"ts":"2026-10-31T12:00:00.000Z","type":"progress","data":{"op":"start","pod":"blog","step":"pull","percent":-1,"message":"pulling","done":false}}
```

Progress `step` and `message` values are free text, not an enum: display them, never switch on them.

`domain` is captured when the pod's containers were created, so a manifest domain change shows up only after the pod is recreated.

## 4. `tainer watch --json`

A verbatim relay of the stack's event stream, one line per event.

- `hello` is the first line.
- When the stream ends (the daemon stopped or restarted), watch prints the `watch-ended` error envelope and exits 1. This is the only error it emits after streaming has begun.
- There is no automatic reconnect. Respawn the process, with backoff, to resubscribe. Each new process starts with a fresh `hello`.
- On SIGINT or SIGTERM watch exits 0 and prints no envelope: a user-initiated stop is not an error.
- If the daemon dies in the middle of writing a line, one truncated, invalid JSON line can be relayed just before `watch-ended`. Consumers must tolerate one possibly-invalid final line and skip it.
- If the stack cannot be reached when watch starts, the first and only line is an error envelope with a `stack-*` slug (`stack-unreachable`, `stack-unavailable`, or `unsupported-os` depending on platform and state), exit 1.

## 5. Per-command shapes

All documents below start with `"v":1` on the wire; the examples omit it only where they are copied from goldens that predate the envelope.

### `list`

```json
{
  "v": 1,
  "projects": [
    {"name": "blog", "type": "wordpress", "domain": "blog.tainer.me", "path": "/p/blog", "status": "running"},
    {"name": "shop", "type": "nodejs", "domain": "shop.tainer.me", "path": "/p/shop", "status": "stopped"}
  ]
}
```

Each row may also carry `"controlDev": true`: the project is a dashboard checkout (`project.control-dev: true` in its `tainer.yaml`) whose developer access the user approved with `tainer control dev allow`. The key is absent on every other row (additive, v1 unchanged).

### `status`

`status` (all projects) and `status <project>` are report commands. `status` exits 1 only when `daemon.reachable` is false, and it still prints the full document. Read `daemon.reachable`, not the exit status; stopped pods and per-project `queryError` do not affect the exit code. `status <name>` for a name the registry doesn't know — a just-deleted pod, say — is `project-not-found`; `invalid-arguments` is reserved for bad usage. Project form:

```json
{
  "v": 1,
  "daemon": {"socket": "/run/cyberstack.sock", "running": true, "pid": 42, "reachable": true},
  "project": "blog",
  "path": "/p/blog",
  "podId": 7,
  "state": "running",
  "domain": "blog.tainer.me",
  "ports": [{"Role": "web", "Container": 80, "Protocol": "", "HostPort": 0}],
  "containers": [{"role": "app", "name": "blog-app", "state": "running", "ip": "10.0.0.2"}]
}
```

All-projects form: `daemon` plus `pods` (each with `name`, `podId`, `state`, and when running `domain` and `ports`). It lists every registered project, as `list` does: a project with no engine presence has `state` `stopped` and no `podId` (the key is absent). A project whose state could not be queried carries `queryError`. Note the `ports` entries use capitalised keys (`Role`, `Container`, `Protocol`, `HostPort`); this is frozen for v1.

The reserved pinned project `control` (the control dashboard) never appears in `list` or in the all-projects `status` document. `status control`, `logs`, `exec` and `config` still accept it by name, while `stop control`, `destroy control` and `delete control` fail with the `pod-pinned` error.

### `start`

```json
{
  "v": 1,
  "Pod": "blog",
  "PodID": 7,
  "Domain": "blog.tainer.me",
  "HTTPServices": [{"Role": "web", "URL": "https://blog.tainer.me"}],
  "TCPServices": [{"Role": "db", "Host": "127.0.0.1:70"}],
  "AlreadyRunning": false
}
```

`restart` returns the same document as `start`.

### `stop`, `destroy`, `init`

```json
{"v": 1, "pod": "blog", "stopped": true, "elapsedMs": 2310}
```

```json
{"v": 1, "pod": "blog", "destroyed": true, "elapsedMs": 1500}
```

`destroy` removes the pod's containers only. The pod stays registered and lists as stopped; `start` brings it back.

```json
{"v": 1, "projectName": "blog", "manifestPath": "/p/blog/tainer.yaml", "steps": [{"action": "created", "kind": "file", "path": "tainer.yaml"}]}
```

`init` accepts `--size <size>` (also `--size=<size>`), one of `nano`, `small`, `medium`, `large`, `xlarge`, `xxl`, written to `pod.size` in the scaffolded `tainer.yaml`; the default is `small`. An unknown size fails with `invalid-arguments`, and the message lists the valid sizes.

`init` also accepts `--dir <path>` (or `--dir=<path>`) to scaffold the pod in that folder instead of the working directory. The path must be a full path: a leading `~` or `~/` means your home folder, and any other relative path (or `~user/...`) fails with `invalid-folder`, so the registry always holds an absolute path. The folder and any missing parents are created, and the project name defaults to the folder's name. A path that is a file fails with `not-a-folder`; a folder that can't be created fails with `invalid-folder`; an empty `--dir` is `invalid-arguments`. Whether or not `--dir` is given, a target that is your home folder, or any folder that is, sits inside, or holds tainer's own files, fails with `unsafe-folder`, so a bare `init` run in your home folder refuses. Other folders under home are fine.

### `delete`

```json
{"v": 1, "pod": "blog", "tier": "clean", "deleted": true, "export": "/p/blog/data/blog.sql", "removed": [{"path": "/p/blog/app"}], "kept": [{"path": "/p/blog/data", "note": "kept, with your database export inside"}], "elapsedMs": 2000}
```

`delete [pod] [--clean|--nuke] --yes` removes a pod for good. The depth is `tier`: `forget` (bare: containers, address and registration go, every file stays), `clean` (`--clean`: also the app and tainer's scaffolding; `data/` stays with a SQL export of the database, reported in `export`) or `nuke` (`--nuke`: everything tainer put in the folder, `data/` included). `--clean` and `--nuke` together fail with `flag-conflict`.

`removed` and `kept` list absolute paths, each with an optional human `note`; `leftovers` (`clean` and `nuke` only, omitted when empty) names what is still in the folder after the file phase and isn't in `kept`, the user's own files, directories ending in `/`; it is a display listing and nothing in it is ever removed; `warnings` (omitted when empty) holds problems that didn't stop the delete, such as one file that wouldn't go. The pod must be registered: an unknown name is `project-not-found`. With no name, the working directory must be exactly a pod's folder; a subdirectory of a pod does not resolve.

Delete asks first. Under `--json`, or whenever input isn't a terminal, it refuses with `confirmation-required` unless `--yes` (or `-y`) is given. The dashboard confirms with the user itself and always sends `--yes`; the gateway only adds `--json`, so a call without `--yes` refuses with `confirmation-required`, which is the safety net. `control` is refused with `pod-pinned`. A `--clean` that can't export the database changes nothing and fails with `export-failed`; a `--clean` or `--nuke` on your home folder, or on any folder that is, sits inside, or holds tainer's own files, fails with `unsafe-folder`; anything else is `delete-failed`.

### `settings`

```json
{"v": 1, "settings": {"defaultDir": "/Users/you"}}
```

`settings --json` reports host-wide preferences. `defaultDir` is the effective folder for new pods: the one chosen, or the home folder when none was chosen or the chosen one has gone, so callers never compute the fallback. `settings set default-dir <path> --json` changes it and prints the same document. The path must be absolute and an existing folder. Your home folder itself is fine; any other folder that is, sits inside, or holds tainer's own files fails with `unsafe-folder`. Other problems with the path are `invalid-folder`. An unknown key is `unknown-setting`. Without `--json` it reads like "New pods live in /Users/you".

### `folders`

```json
{"v": 1, "path": "/Users/you/sites", "folders": [{"name": "blog", "path": "/Users/you/sites/blog"}, {"name": "shop", "path": "/Users/you/sites/shop"}]}
```

`folders <path> --json` lists the immediate subfolders of `path`, for folder pickers. Folders starting with a dot are skipped, links to folders are included, and the list is sorted by name (`[]` when empty). `path` is the absolute form of the argument. A missing argument is `folder-required`, a path that isn't a folder is `not-a-folder`, and one you can't read is `folder-unreadable`. Plain mode prints the names one per line.

### `db export` and `db import`

```json
{"v": 1, "pod": "blog", "file": "/tmp/blog.sql", "bytes": 2048, "elapsedMs": 900}
```

### `update`

Single project (error envelope on failure):

```json
{"v": 1, "mode": "project", "pod": "blog", "updated": true, "started": true, "elapsedMs": 1000}
```

`started` is true when the pod was brought back up after the update. A pod that was stopped before the update, or never started, gets the new images but is left stopped, and reports `"updated": true, "started": false`. A pod that was running (or partly running) before the update reports `started: true`. The same `started` field appears on each `update --all` row, where it is false for a failed pod.

Base image (`update --base <type>`; error envelope on failure):

```json
{"v": 1, "mode": "base", "baseType": "wordpress", "updated": true, "elapsedMs": 1000}
```

`update --check` is a metadata-only report: it checks tainer and the menu app against the published release (always a fresh fetch), then compares each registered pod's local parts with the registry, and changes nothing. It exits 0 even when updates exist. Every visible registered project is listed. A project with no containers (never started, or updated while stopped) appears with `state` `stopped`, `updateAvailable` false, empty `roles`, and counts as up to date: its next start pulls fresh parts. If a check fails (registry unreachable, local record unreadable), the pod carries `error`. It counts as `unknown` only when no other role shows an update; one failed role plus one role with an update is `available`, with `error` riding along. A pod whose manifest cannot be read counts as `unknown`. With tainer not running the document is still printed (exit 0): `tainer` and `menu` are filled, `pods` is `[]` and `podsCheck` is `"unavailable"`. Combining `--check` with `--all`, `--base` or a project name is `invalid-arguments`.

```json
{
  "v": 1,
  "checkedAt": "2026-11-02T12:00:00.000Z",
  "pods": [
    {
      "name": "blog",
      "type": "wordpress",
      "domain": "blog.tainer.me",
      "state": "running",
      "updateAvailable": true,
      "parts": "WordPress · PHP 8.3 · MariaDB 11 · Caddy",
      "roles": [
        {"role": "web", "image": "ghcr.io/cyber5-io/tainer-caddy-web:2-alpine", "updateAvailable": false},
        {"role": "app", "image": "ghcr.io/cyber5-io/tainer-wordpress-app:php-8.3", "updateAvailable": true}
      ]
    },
    {
      "name": "shop",
      "type": "react",
      "domain": "shop.tainer.me",
      "state": "stopped",
      "updateAvailable": false,
      "parts": "React · Node 22 · Caddy",
      "roles": [],
      "error": "registry unreachable"
    }
  ],
  "upToDate": 0,
  "available": 1,
  "unknown": 1,
  "tainer": {"installed": "1.4.0", "available": "1.5.0", "updateAvailable": true, "notes": "Faster starts"},
  "menu": {"installed": "1.4.0", "available": "1.5.0", "updateAvailable": true, "notes": "New badge", "minTainer": "1.5.0", "needsTainerFirst": true},
  "releaseCheck": "ok",
  "podsCheck": "ok"
}
```

`state` is `running` or `stopped`. `parts` is a display line, not a stable identifier. `error` is present only when something failed.

`tainer` and `menu` compare the installed versions with the published release. `installed` is `""` when it can't be read (a missing menu app); `available` is `""` when the release couldn't be fetched and nothing is cached, in which case `releaseCheck` is `"unavailable"` and both `updateAvailable` are false — the pods are still checked. A missing menu app is not an update (`menu.updateAvailable` false, `installed` `""`); `update menu` still installs it. `menu.needsTainerFirst` is true when the menu update needs a newer tainer (`minTainer`) than the one installed; the combined `tainer update` then updates tainer first, and drops the menu update if the new tainer package already brought a new enough menu app. `notes` are the release notes, a display line. `podsCheck` is `"ok"` or `"unavailable"`; `releaseCheck` is `"ok"` or `"unavailable"`.

`update core` and `update menu` update tainer itself or the menu app from a verified package (macOS only). `update tainer` is an alias of `update core`, kept for older callers; both produce `"mode": "tainer"`. Prompts and progress go to stderr; stdout carries one document. Pass `--yes` (or `-y`) to skip the restart question, which otherwise reads stdin. Failure is an error envelope (`update-failed`).

```json
{"v": 1, "mode": "tainer", "from": "1.4.0", "to": "1.5.0", "updated": true, "resumed": ["blog"], "failed": []}
```

`mode` is `tainer` or `menu`. `updated` is false when there was nothing newer, when the update was postponed at the restart question, or when the installed version didn't change (the install was cancelled). `resumed` lists the pods brought back after a tainer update; `failed` lists `{"name", "reason"}` for those that didn't come back; `reason` is a plain-words display line (it says what to run, usually `tainer start <name>`), not a stable identifier. A menu update touches no pods, so both are `[]`. Elsewhere than macOS nothing is installed: the document has `updated: false` and a line pointing to https://tainer.dev goes to stderr.

`core`, `tainer`, `menu` and `resume` are reserved targets: they always mean these updates, never a project, even when a registered project has one of those names (in a terminal the update then also prints a one-line hint; with `--json` the hint goes to stderr). Update a project with one of those names by its folder, `update ./menu` (any argument starting with `.` or containing `/` is a project folder), or `update .` inside it.

`update` with no target asks before doing anything, so it has no JSON form outside a project folder (`invalid-arguments`; use `update --check --json`, then update each target). Inside a project folder `update --json` keeps the single-project document above and doesn't ask. In a terminal, inside a project folder it offers only that pod (plus a one-line note when tainer has an update); elsewhere it lists tainer, the menu app, every pod with an update and any pod that needs a newer tainer (information only), says which running pods a tainer update restarts, and asks once; `--yes`/`-y` skips the question. Once tainer itself is updated, the rest (menu app, pods) is done by the newly installed tainer (`update --yes`), and the command exits with its exit code.

`update --all` is a report: it exits 1 if any pod failed, but still prints this document.

```json
{
  "v": 1,
  "mode": "all",
  "pods": [
    {"name": "blog", "updated": true, "started": true, "elapsedMs": 100},
    {"name": "docs", "updated": true, "started": false, "elapsedMs": 50},
    {"name": "shop", "updated": false, "started": false, "error": "manifest missing: x", "elapsedMs": 0}
  ],
  "totalElapsedMs": 3000
}
```

### `network`

`network show`:

```json
{"v": 1, "mode": "perf", "display": "Performance"}
```

`network set <mode>`; failure is an error envelope (`network-switch-failed`):

```json
{"v": 1, "switched": true, "noChange": false, "previous": "compat", "new": "perf", "restarted": ["blog"], "failed": ["shop"], "elapsedMs": 4000}
```

When the mode is already set: `"switched": false, "noChange": true` and no `restarted` or `failed` keys.

`network router` reports the router's address on the pod network. The control pod's preview service uses it to reach `*.tainer.me` sites from inside a pod, where those names resolve to the pod itself. The address can change when the router is recreated, so look it up each time instead of caching it. When the router is missing, stopped, or has no address, the command fails with the error envelope (`router-unavailable`):

```json
{"v": 1, "address": "172.17.0.2"}
```

### `doctor`

A report command. It exits 1 when any check is not ok-or-warn, and still prints this document. `status` is `ok`, `warn` or `fail`; a check that was skipped because an earlier layer failed is reported as `fail`, and a skipped check with no hint of its own gets `skipped: <detail>` as its hint (an existing hint wins), so a failing check is never unexplained. `detail` and `fixed` appear only when set. The top-level `fixed` array is present only when `--fix` was given (it may be empty). `stoppedPods` appears only when non-zero.

```json
{
  "v": 1,
  "checks": [
    {"name": "daemon", "status": "ok", "detail": "reachable", "hint": ""},
    {"name": "pods", "status": "fail", "detail": "blog down", "hint": "tainer restart blog", "fixed": true},
    {"name": "agent", "status": "fail", "detail": "daemon is down", "hint": "skipped: daemon is down"}
  ],
  "fixed": ["pods"],
  "stoppedPods": 2,
  "healthy": false
}
```

The `fixed` array above appears because the example was run with `--fix`.

On macOS a `login item` check reports whether Tainer Menu opens at login: `ok` when it does or when the menu app isn't installed, `warn` (with a hint naming the exact System Settings path, which macOS 15 renamed to Login Items & Extensions) when it waits for approval, isn't registered, can't be found, or the installed menu is older than 1.6.0. It never fails the report.

On every platform a `backup` check reports the settings backup. It is always `ok` or `warn`: `ok` when settings were backed up (`settings backed up 3 hours ago`), when no backup has run yet, or when backups are off because the machine is logged out or was logged in before settings backup existed and holds no backup key (`settings backup is off on this machine`, hint `run \`tainer login\` to turn it on`); `warn` when the last attempt failed, when the backup is paused after the account's backup key changed (hint `log in again to resume backups`), or when a backup of this computer hasn't been restored (`a backup of this computer from 1 Dec 2026 hasn't been restored`, hint `run \`tainer backup restore\` to bring it back, or \`tainer backup now\` to replace it`).

### `config`

The parsed manifest, with the same key names as `tainer.yaml`, under `project` (so the manifest's own `project` section is `project.project`). `path` is the project folder on this machine, a sibling of `project` rather than a key inside it.

```json
{"v":1,"path":"/Users/you/dev/blog","project":{"version":2,"project":{"name":"blog","type":"wordpress","domain":"blog.tainer.me"},"runtime":{"php":"8.3","database":"mariadb"},"pod":{"size":"small"}}}
```

The optional `live` section (`{"domain":"shop.example.com"}`) appears only when `tainer.yaml` has one.

Without `--json`, `config` prints `tainer.yaml` as written.

### `config set`

`tainer config set [project] <key> <value>` changes one setting in the project's `tainer.yaml`. The number of arguments picks the form: `set <key> <value>` finds the project from the working directory, and `set <project> <key> <value>` names a registered project, the same way `config <project>` does. Callers that don't run inside a project folder (the control gateway) use the second form, e.g. args `["set","shop","pod.size","large"]`. The keys are `pod.size`, `database`, `runtime.node`, `runtime.php`, `runtime.build-dir` and `live.domain`. `runtime.database` is accepted as another spelling of `database`; `key` in the result is always the canonical name. The new value goes through the same checks as a hand-edited `tainer.yaml`; on top of those, `runtime.php` and `runtime.node` must be one of the versions `config options` lists (and apply only to php and node projects respectively), `database` must be one the project type offers, and `runtime.build-dir` applies only to react and svelte. An empty `live.domain` removes the `live` section. Pods use the six named sizes only: `pod.memory` and `pod.cpu` are refused (`invalid-arguments`, naming the sizes), and so is `pod.size custom`. Setting `pod.size` on a `tainer.yaml` that still carries a retired custom budget writes the named size and removes the budget lines, even when the size chosen is the one the budget already maps to (so `changed` is `true`).

```json
{"v":1,"key":"pod.size","value":"large","changed":true,"note":"takes effect on the next start"}
```

`value` is the value as stored (a build dir is cleaned, so `./build/` is stored as `build`). Setting a key to the value it already has changes nothing: `changed` is `false`, `note` is `"already set"`, and the file is left byte for byte as it was. Otherwise only the target key changes: comments, keys tainer does not know, key order and the file's indentation are kept (the space before an inline comment is normalised to one). A version 1 file stays version 1. The write never touches `.tainer.local.yaml`; when that file sets the same key, `note` says so (`"saved, but .tainer.local.yaml sets pod.size to xxl, which wins"`). If the project no longer loads after the write (for example `.tainer.local.yaml` now conflicts with it), the change is still saved and `note` starts with `"saved, but the project no longer loads: "` followed by the reason.

Errors: `invalid-arguments` for an unknown key (the message lists the keys), a refused value (the message is the manifest's own, e.g. `invalid pod size: "huge"`) or bad usage (`set <project> <key>` with the value missing says so and shows the full form); `manifest-invalid` when the existing `tainer.yaml` does not parse; `no-project-here` (two-argument form, no project at or above the working directory) and `project-not-found` (the named project is not registered, or its `tainer.yaml` cannot be read) as for `config`; `command-failed` when the file cannot be written. Without `--json` it prints one line, e.g. `pod.size set to large — takes effect on the next start`.

### `config options`

`tainer config options [project]` lists, for one project, what each pod setting can be set to with `config set` and what it is now. The project is found like `config`: no argument means the working directory, one argument names a registered project. It reads `tainer.yaml` with `.tainer.local.yaml` applied, so `current` is what the pod runs with.

```json
{"v":1,"project":"shop","type":"react",
 "size":{"key":"pod.size","current":"small","default":"small","values":[{"name":"nano","memory":"512M","cpu":1},{"name":"small","memory":"1G","cpu":1},{"name":"medium","memory":"2G","cpu":2},{"name":"large","memory":"4G","cpu":4},{"name":"xlarge","memory":"8G","cpu":6},{"name":"xxl","memory":"16G","cpu":8}]},
 "database":{"key":"database","current":"none","default":"none","values":["none","postgres","mariadb"]},
 "runtime":{"key":"runtime.node","name":"node","current":"22","default":"22","values":["20","22","24"]},
 "buildDir":{"key":"runtime.build-dir","applies":true,"current":"dist","default":"dist"}}
```

Each section's `key` is the key to pass to `config set`. `size.values` are the named sizes, smallest first; `memory` and `cpu` are the whole pod's budget. `database.values` are the engines the project type offers, its default first: wordpress offers `mariadb`; php `mariadb`, `postgres`, `none`; kompozi `postgres`, `mariadb`; every other type `none`, `postgres`, `mariadb`. `runtime` is `runtime.php` (`name` `"php"`) for wordpress and php, `runtime.node` (`name` `"node"`) for every other type; `values` are the versions tainer's images are built for. `buildDir.applies` is true only for react and svelte, which serve a built bundle; otherwise `current` and `default` are `""`. A value can be `current` without being in `values` when `tainer.yaml` was written by hand.

Custom pod sizes are retired. A `tainer.yaml` that still carries a custom budget (`size: custom` with `pod.memory` / `pod.cpu`, a budget with no `size`, or the older per-container `pod.containers`) loads as the nearest named size: memory decides, by ratio, and CPU only when there is no memory; a tie goes to the larger size (3G, 2 CPU loads as `large`). `size.current` is then that named size and `size.mappedFrom` describes the budget it came from (`"3G, 2 CPU"`); `mappedFrom` is absent otherwise. `config --json` shows the named size and no budget, and `tainer start` prints a one-line notice (to stderr) naming the size it runs as. A bare `size: custom` with no budget, or a named size beside `pod.memory` / `pod.cpu` (never valid), is `manifest-invalid`.

Errors: `no-project-here`, `project-not-found`, `manifest-invalid` as for `config`; `invalid-arguments` for more than one argument or an unknown flag.

### `logs` (NDJSON)

One line per log line. A pod without a role argument streams every container, interleaved; each line is a whole record.

```json
{"v":1,"pod":"blog","part":"app","ts":"2026-10-31T10:11:12.345Z","line":"2026-10-31T10:11:12.345678Z GET /"}
{"v":1,"pod":"blog","part":"app","ts":"","line":"plain line without stamp"}
```

`ts` is non-empty only when the line itself starts with an RFC 3339 timestamp, which it usually does not, so it is usually `""`. `line` is the raw text. Blank lines are preserved. A line over 4 MiB ends the stream with a `logs-unavailable` envelope; records already written stay valid. `--follow` keeps the stream open.

### `exec` (NDJSON)

Non-interactive only. `--tty` and `--interactive` under `--json` are refused with `exec-tty-unsupported`. Output is chunked as it arrives, then one final exit record.

```json
{"v":1,"stream":"stdout","data":"hello\n"}
{"v":1,"stream":"stderr","data":"oops"}
{"v":1,"exit":3}
```

`data` is UTF-8; bytes that are not valid UTF-8 are replaced with U+FFFD, so binary output is not representable. Chunk boundaries are arbitrary and need not align with lines. The remote command's own exit status is in the final record; the `tainer exec` process itself exits with that status too.

## 6. Streams in general

`watch`, `logs` and `exec` are streams: read line by line, parse each line separately, and stop at end of input. An error envelope can appear as the last line of any stream.

## 7. Progress

Long operations report to the daemon, which republishes them as `progress` events (section 3). Six `op` values exist in the schema: `init`, `start`, `stop`, `db-export`, `db-import`, `update`. Today `init`, `start`, `update`, `db-export` and `db-import` emit them; `stop` is reserved. Treat `op` as an open set.

- Events for one operation share `op` and `pod`. The last one has `"done":true`.
- `update` emits its `done` event only after the pod restart has completed.
- There are no error events. A failed operation ends with the command's own result (error envelope, or the document for report commands). Do not wait for a `done` event that will not come.
- Progress is best effort and may be missing entirely (older daemon, daemon down). Never depend on it for correctness; use it to animate.
- Daemons accept progress documents with unknown fields, so a newer CLI can talk to an older daemon.

## 8. The control gateway

For tools running in a pod (the control webapp), CyberStack exposes the CLI over HTTP. Every response body is the CLI's own output, unmodified.

### Routes

| Route | Behaviour |
| --- | --- |
| `POST /v1/cli/{cmd}` | Body `{"args":["..."]}`. Runs `tainer {cmd} --json <args>` (argv exec, no shell) and relays stdout. `logs`, `exec` and `watch` stream as `application/x-ndjson`; the rest return `application/json`. |
| `GET /v1/watch` | The event stream (section 3), same lines as `tainer watch --json`. |

`{cmd}` must be one of: `status`, `list`, `init`, `start`, `stop`, `restart`, `destroy`, `delete`, `db`, `update`, `network`, `doctor`, `logs`, `exec`, `config`, `api`, `watch`, `login`, `signup`, `password-reset`, `logout`, `whoami`, `folders`, `settings`. The request body may also carry an optional `"stdin"` string, which the gateway writes to the CLI's standard input; it is permitted only for `login` and `signup` (which read their credentials there) and refused for every other command. Anything else (`ssh`, `menu`, ...) is refused. The gateway adds `--json` itself and drops any `--json` or `--json=...` in your args that comes before a bare `--`.

### Authentication

Every request needs `Authorization: Bearer <token>`. The token is minted fresh each time the daemon boots and written (mode 0600) to `control.token` in the daemon's state directory. A bad or missing token gets `401` with `{"v":1,"error":{"code":"unauthorized",...}}` before any routing, so paths cannot be probed.

Inside the control pod, tainer mounts the `control/` subdirectory of the daemon state directory (which holds only the gateway files; the state directory root is never mounted) read-only at `/run/tainer/control` and sets `TAINER_CONTROL_TOKEN_FILE` and `TAINER_GATEWAY_ADDR_FILE` to the token and address files within it (`control.addr` holds the base URL). It also sets `TAINER_PROJECT_PATH` to the control project's absolute host directory (the folder holding its `tainer.yaml`), for building file paths to hand to the CLI. Read the paths from those variables rather than assuming them.

The token file exists only after the listener is up, and is removed when the daemon stops. A client must wait for the file (and re-read it after a daemon restart); it must not assume it exists when a pod is created.

The gateway can be permanently absent: with backend none, an unknown network mode, no state directory, or no host address found, it is skipped and no token file ever appears. Clients must therefore bound their wait with a timeout. In vmnet-helper mode the daemon polls up to 60 seconds for the VM's address before binding, so allow a minute or more before giving up.

### Address and port

Port 7754. The address the pod uses depends on the network mode:

| Mode | Address from inside a pod | Notes |
| --- | --- | --- |
| vmnet-helper (macOS) | The host's address on the VM network, discovered at runtime; normally `192.168.105.1` | Do not hard-code it. |
| external-gvproxy and hybrid (macOS) | `192.168.127.254:7754` | The listener is bound on the host's loopback; gvproxy maps its host alias to it. `host.containers.internal` is unverified, so use the IP. |
| Linux native | `10.113.0.1:7754` | The bridge gateway. Host firewall reachability is on the bring-up checklist. |

### Outcomes

- `exit != 0` from the CLI is still HTTP `200`, and the body is the CLI's own output: an error envelope, or a report document. Use section 2's discriminator, not the HTTP status.
- `400` `unsupported-command` (not allowlisted) or `bad-request` (body not `{"args":[...]}`, trailing data, more than 256 args, NUL byte); `413` `bad-request` (body over 1 MiB).
- `429` `too-busy` when 8 CLI processes are already running. There is no `Retry-After`; back off and retry.
- `502` `cli-unavailable` when the CLI could not be started.
- `cli-failed` (HTTP 200) when the CLI died without printing anything: `{"v":1,"error":{"code":"cli-failed","message":"tainer exited without output"}}`.
- Closing the connection terminates the CLI process (SIGTERM, then SIGKILL after 5 seconds).
- Streaming responses are written with a 15 second per-write deadline; a client that stops reading is dropped.

## 9. Versioning

- Additive changes keep `"v":1`: new keys in documents, new event types, new `progress` ops, new slugs. Consumers must ignore what they do not recognise.
- A breaking change (removing or renaming a key, changing a type or meaning) bumps `v`. The release that introduces `v:2` keeps `v:1` available for one more minor release so consumers can move.
- Daemons tolerate unknown fields in progress documents posted by the CLI, so CLI and daemon can be one minor version apart.

## 10. Accounts

`login`, `signup`, `password-reset`, `logout` and `whoami` manage the tainer account the CLI and the apps share. The signed-in session lives in `account.json` (mode 0600) in the CLI's accounts directory: `~/.cyberstack`, overridable via `TAINER_ACCOUNTS_DIR`. The gateway spawns the CLI with a scrubbed environment: `PATH`, `NO_COLOR`, the user's `HOME` (so dashboard logins and terminal logins share one session) and `DOCKER_HOST`, plus `TAINER_ID_URL` and `TAINER_ACCOUNTS_DIR` only when the daemon itself was started with them set and non-empty (a development aid for pointing at a local accounts service; unset in production, where the CLI uses its built-in accounts endpoint). Nothing else is inherited. The CLI refreshes and rotates the session as needed. None of these commands runs against pods, and none needs the stack to be up.

### `login`

`tainer login --json` reads exactly one JSON object from stdin; `deviceName` is optional and defaults to `<hostname> · tainer`.

```json
{"email":"leni@example.com","password":"...","deviceName":"My Mac"}
```

Success never echoes tokens:

```json
{
  "v": 1,
  "loggedIn": true,
  "userId": "u-1",
  "email": "leni@example.com"
}
```

When the accounts service holds a backup of this computer that this install has neither restored nor replaced, the document also carries `restoreAvailable`, so an app can offer the restore later (`createdAt` is absent when unknown). Nothing is uploaded over that backup until it is restored (`tainer backup restore`) or deliberately replaced (`tainer backup now`):

```json
{"v": 1, "loggedIn": true, "userId": "u-1", "email": "leni@example.com", "restoreAvailable": {"createdAt": "2026-12-01T10:00:00.000Z", "generation": 3}}
```

Errors: `login-failed`, `email-unverified`, `too-many-attempts`, `id-unreachable`, and `invalid-arguments` (stdin is not one object, or the email or password is missing). Without `--json`, `login` prompts for the email and the password (typed without echo).

### `signup`

`tainer signup --json` reads exactly one JSON object from stdin. An optional `[email]` argument supplies the address when stdin carries none. Without `--json`, `tainer signup [email]` prompts for the email (skipped when given as an argument), the password and its confirmation. Signup never signs in and never touches the stored session: the account exists only once the emailed link is followed.

```json
{"email":"leni@example.com","password":"..."}
```

```json
{
  "v": 1,
  "signedUp": true
}
```

Errors: `weak-password`, `password-too-long`, `invalid-email`, `too-many-attempts`, `id-unreachable`, `invalid-arguments` (stdin is not one object, the email or password is missing, or more than one argument), and `command-failed` for any other refusal by the accounts service.

### `password-reset`

`tainer password-reset <email> --json` takes the address as its one argument and reads nothing from stdin. The service answers the same whether or not the address has an account, and so does the CLI.

```json
{
  "v": 1,
  "requested": true
}
```

Errors: `invalid-email`, `too-many-attempts`, `id-unreachable`, `invalid-arguments` (not exactly one address), and `command-failed`.

### `whoami`

`tainer whoami --json` always exits 0 for a document, signed in or not.

```json
{
  "v": 1,
  "loggedIn": false
}
```

```json
{
  "v": 1,
  "loggedIn": true,
  "userId": "u-1",
  "email": "leni@example.com",
  "accessToken": "...",
  "accessTokenExpiresAt": "2026-11-01T09:00:00.000Z"
}
```

The access token is refreshed first when it has less than 60 seconds left. If the accounts service says the session has expired or been revoked, the stored session is removed and the answer is `loggedIn:false`. If the service cannot be reached but the stored access token has not expired, the document is returned with `"offline":true` added; if it has expired the result is the `id-unreachable` error and the stored session is kept.

### `logout`

`tainer logout --json` revokes the session at the accounts service on a best-effort basis, then always removes the local session, even when the service is unreachable or nobody was signed in.

```json
{
  "v": 1,
  "loggedOut": true
}
```

### `backup`

`tainer backup now | status | restore [--overwrite]` manages the encrypted settings backup that `tainer login` turns on. Any other subcommand or argument is `invalid-arguments`.

`backup now --json` backs up immediately, even when nothing changed, and, unlike the quiet background backup, fails loudly (`backup-off`, `backup-failed`). It also replaces a stored backup of this computer that was never restored: running it is the explicit consent the background backup waits for.

```json
{"v": 1, "backedUp": true, "generation": 4, "lastSuccess": "2026-12-05T10:00:00Z"}
```

`backup status --json` always exits 0. `enabled` is false (and nothing else is present) when this machine is logged out or has no backup key. Otherwise `lastAttempt`, `lastSuccess`, `generation`, `error`, `keyMismatch` and `restoreAvailable` (as in `login`) appear when set, and `machines` lists the account's backups, this computer first, when the service could be reached. `createdAt` is absent when unknown.

```json
{"v": 1, "enabled": true, "lastAttempt": "2026-12-05T10:00:00Z", "lastSuccess": "2026-12-05T10:00:00Z", "generation": 3, "machines": [{"label": "My Mac", "generation": 3, "stale": false, "createdAt": "2026-12-01T10:00:00.000Z", "thisMachine": true}]}
```

`backup restore --json` restores this computer's backup and recreates the folders of registered projects that no longer exist. A machine that already has projects is refused unless `--overwrite` is given (`restore-failed`).

```json
{"v": 1, "restored": true, "projects": 2, "rematerialized": 2, "gitRemotes": 1, "skipped": []}
```

`backup` is CLI-only for now: the gateway does not run it, so it is not in the `{cmd}` list in section 8 even though `tainer api --json` lists it as accepting `--json`.

Interactive `login` offers this restore (default no) when it finds a fresh install with a backup for the computer; a closed stdin counts as No. If the computer's only backup predates a password reset, login says it can't be opened instead. The offer is skipped with `--json`, which never prompts and reports `restoreAvailable` instead.

The protection does not depend on the offer. Until this install has made or restored a backup under the account's current backup key, every background backup (after `login`, `init`, `destroy`, `config set`, `network mode set`) first asks the service whether it already holds a backup of this computer. If it does, the backup is skipped and recorded as pending, which `login`, `backup status` and `doctor` report, until `backup restore` brings it back or `backup now` replaces it. If the service can't be asked, nothing is uploaded and the failure is recorded.
