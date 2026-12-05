# Settings Backup Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Encrypted per-machine cloud backup of tainer's settings on id.tainer.dev, pushed quietly while logged in, restored (with project re-materialization) on login after a wipe.

**Architecture:** A new `pkg/tainer/backup` Go package does allowlist tar/untar, envelope crypto (argon2id-wrapped data key, XChaCha20-Poly1305), machine identity, and push/restore orchestration; the accounts client gains the HTTP calls; `cmd/tainer` gains a `backup` command and login/doctor hooks. tainer-id gains two tables (`backup_keys`, `backups`, blobs as bytea) and `/v1/backup-key` + `/v1/backups` routes behind the existing `requireAuth` guard.

**Tech Stack:** Go (x/crypto argon2 + chacha20poly1305, stdlib tar/gzip), SvelteKit + drizzle/Postgres (tainer-id), vitest.

**Spec:** `docs/superpowers/specs/2026-12-05-settings-backup-design.md`

## Global Constraints

- E2EE: the server never sees plaintext settings, raw hardware UUIDs, or unwrapped keys. Hostname is the only plaintext label.
- A failed backup must never fail or slow the command that triggered it beyond its own short timeout; errors go to the state file and surface only in `doctor` / `backup status`.
- Allowlist, never denylist: only named files/dirs are packed.
- Caps: 8 MiB per blob, 3 retained generations per machine, 10 machines per user.
- User-facing output never says "podman", "docker", or "engine" (CLAUDE.md).
- No Co-Authored-By or AI mentions in commits (CLAUDE.md).
- tainer repo: gofmt/go vet clean. tainer-id: existing vitest patterns, colocated `server.test.ts`.
- v1 client is macOS-only for machine identity; everything else stays portable Go.

## Review Focus

Tests for these are pinned to their owning tasks below:

1. A tar entry with `..` or an absolute path in a downloaded blob must be refused, never written (Task 2: `TestUnpackRefusesTraversal`).
2. A blob whose ciphertext was tampered with must fail decryption cleanly, not panic or half-restore (Task 3: `TestDecryptRejectsTampered`).
3. An upload over 8 MiB must get a plain `413 too_large`, not a 500 or a hung connection (Task 7: size-cap test).
4. Losing the network mid-push must leave the previous state file intact and the command's own exit code unchanged (Task 10: `TestPushFailureIsQuiet`).
5. Restore onto a tree that gained a project between offer and confirm must refuse rather than overwrite (Task 11: `TestRestoreRefusesNonFreshTree`).

---

Tasks live in two repos; each task's file paths say which. tainer-id tasks: 1, 5, 6, 7. tainer tasks: 2, 3, 4, 8–13.

### Task 1 (tainer-id): Schema and migration for backup_keys and backups

**Files:**
- Modify: `app/src/lib/server/db/schema.ts` (tainer-id repo)
- Test: `app/src/lib/server/db/schema.test.ts` (extend)

**Interfaces:**
- Produces: `backupKeys` table: `userId` (uuid, unique, FK users cascade), `keyId` (uuid, defaultRandom), `wrappedKey` (text, base64), `kdfSalt` (text, base64), `createdAt`. `backups` table: `id` (uuid PK), `userId` (FK cascade), `machineHash` (text, 64 hex chars), `label` (text), `generation` (integer), `keyId` (uuid), `blob` (custom bytea type), `stale` (boolean default false), `createdAt`; unique on (`userId`, `machineHash`, `generation`).
- Produces: `export const bytea = customType<{ data: Buffer }>(...)` in schema.ts (drizzle has no built-in bytea).

- [ ] **Step 1: Write failing schema tests** in `schema.test.ts`, following its existing style: `backup_keys enforces one key per user` (insert two rows same userId → rejects), `backups enforce unique generation per machine` (duplicate (userId, machineHash, generation) → rejects), `backups blob round-trips bytes` (insert Buffer, select, deep-equal).
- [ ] **Step 2: Run to verify failure** — `cd app && npx vitest run src/lib/server/db/schema.test.ts` — Expected: FAIL (tables undefined).
- [ ] **Step 3: Implement** the two tables and the `bytea` customType in `schema.ts`; generate the migration with `npx drizzle-kit generate` (commit the generated SQL).
- [ ] **Step 4: Run to verify pass** — same command — Expected: PASS.
- [ ] **Step 5: Commit** — `feat(db): backup_keys and backups tables`

### Task 2 (Go, tainer repo): Allowlist pack and safe unpack

**Files:**
- Create: `pkg/tainer/backup/archive.go`
- Test: `pkg/tainer/backup/archive_test.go`

**Interfaces:**
- Produces: `func Pack(baseDir string) (blob []byte, m Manifest, err error)` — tar.gz of the allowlist relative to baseDir; `type Manifest struct { Projects int; Files int; Hostname string; CreatedAt time.Time }` (Manifest is JSON-encoded into the tar as `manifest.json`).
- Produces: `func Unpack(blob []byte, baseDir string) (Manifest, error)` — writes via temp+rename, dirs 0700, files 0600.
- Produces: `var allowlist = []string{"networks.json", "projects.json", "backups", "keys", "templates"}` — exported for tests as `Allowlist()`.

- [ ] **Step 1: Write failing tests**: `TestPackPacksOnlyAllowlist` (baseDir fixture with allowlisted files plus `certs/x`, `account.json`, `foo.lock`, `foo.log` → tar holds only allowlisted + manifest.json), `TestPackUnpackRoundTrip` (bytes and modes survive), `TestUnpackRefusesTraversal` (hand-built tar with `../evil` and `/abs` entries → error, nothing written outside baseDir), `TestManifestCountsProjects` (projects.json with 2 entries → Projects == 2).
- [ ] **Step 2: Run to verify failure** — `go test ./pkg/tainer/backup/ -run 'TestPack|TestUnpack|TestManifest' -v` — Expected: FAIL (package missing).
- [ ] **Step 3: Implement** `archive.go` (stdlib archive/tar + compress/gzip; skip `*.lock`, `*.log`, `*.bak*` inside allowlisted dirs too).
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(backup): allowlist archive pack/unpack`

### Task 3: Envelope crypto

**Files:**
- Create: `pkg/tainer/backup/crypto.go`
- Test: `pkg/tainer/backup/crypto_test.go`

**Interfaces:**
- Produces: `func DeriveKEK(password string, salt []byte) [32]byte` (argon2.IDKey, time=3, memory=64*1024 KiB, threads=4, keyLen=32 — record these as consts).
- Produces: `func NewDataKey() ([32]byte, error)`; `func WrapKey(dataKey [32]byte, kek [32]byte) ([]byte, error)` / `func UnwrapKey(wrapped []byte, kek [32]byte) ([32]byte, error)` (XChaCha20-Poly1305, random nonce prefixed).
- Produces: `func Encrypt(plain []byte, dataKey [32]byte) ([]byte, error)` / `func Decrypt(sealed []byte, dataKey [32]byte) ([]byte, error)` — output prefixed with envelope version byte `0x01`; Decrypt refuses unknown versions.

- [ ] **Step 1: Write failing tests**: `TestWrapUnwrapRoundTrip`, `TestUnwrapWrongPasswordFails` (different KEK → error), `TestEncryptDecryptRoundTrip`, `TestDecryptRejectsTampered` (flip a ciphertext byte → error), `TestDecryptRejectsUnknownVersion` (leading `0x02` → error naming the version).
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement** with `golang.org/x/crypto/argon2` and `golang.org/x/crypto/chacha20poly1305` (already in go.mod at v0.50.0).
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(backup): envelope crypto (argon2id + xchacha20)`

### Task 4: Machine identity

**Files:**
- Create: `pkg/tainer/backup/machine_darwin.go`, `pkg/tainer/backup/machine_other.go`
- Test: `pkg/tainer/backup/machine_test.go`

**Interfaces:**
- Produces: `func MachineHash() (string, error)` — sha256 hex of the IOPlatformUUID (darwin: parse `ioreg -rd1 -c IOPlatformExpertDevice` output for `"IOPlatformUUID" = "…"`); other GOOS: error "settings backup is not supported on this platform yet". `func parsePlatformUUID(ioregOut string) (string, error)` split out for testing.

- [ ] **Step 1: Write failing tests**: `TestParsePlatformUUID` (fixture ioreg output → UUID), `TestParsePlatformUUIDMissing` (no key → error), `TestMachineHashIsHex64` (darwin-only, `runtime.GOOS` guard).
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(backup): machine identity from hardware uuid`

### Task 5 (tainer-id): /v1/backup-key endpoints

**Files:**
- Create: `app/src/routes/v1/backup-key/+server.ts`
- Test: `app/src/routes/v1/backup-key/server.test.ts`

**Interfaces:**
- Consumes: `requireAuth(event)` from `lib/server/auth/guard` (returns `{userId}` or a Response), `authError(status, code)` from `lib/server/auth/response`, tables from Task 1.
- Produces: `GET` → 200 `{ key_id, wrapped_key, kdf_salt }` or 404 `{error:{code:"no_key"}}`. `PUT` body `{ wrapped_key, kdf_salt }` → 201 `{ key_id }` when absent; 409 `{error:{code:"key_exists"}, key_id, wrapped_key, kdf_salt}` when present (conditional first-create: the loser adopts the winner's key). Both base64 text, each ≤ 4 KiB.

- [ ] **Step 1: Write failing tests** following `v1/me/server.test.ts` patterns: unauthenticated → 401; PUT creates then GET returns it; second PUT → 409 carrying the first key; oversize field → 422.
- [ ] **Step 2: Run to verify failure** — `npx vitest run src/routes/v1/backup-key/server.test.ts`.
- [ ] **Step 3: Implement** (insert with `onConflictDoNothing` + re-select to make the race safe).
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(api): backup-key endpoints`

### Task 6 (tainer-id): password reset invalidates the key and marks backups stale

**Files:**
- Modify: `app/src/routes/v1/password-reset/confirm/+server.ts` (the point where `passwordHash` is replaced)
- Test: extend `app/src/routes/v1/password-reset/server.test.ts`

**Interfaces:**
- Consumes: Task 1 tables.
- Produces: on successful reset confirm, the user's `backup_keys` row is deleted and all their `backups` rows get `stale = true`, in the same transaction as the password update.

- [ ] **Step 1: Write failing test**: seed a user with a backup key and two backups; run the existing reset-confirm flow; assert key row gone and both backups `stale`.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to verify pass** (whole file: existing reset tests must still pass).
- [ ] **Step 5: Commit** — `feat(api): password reset retires the backup key`

### Task 7 (tainer-id): /v1/backups endpoints

**Files:**
- Create: `app/src/routes/v1/backups/+server.ts` (GET list), `app/src/routes/v1/backups/[machine]/+server.ts` (PUT/GET/DELETE)
- Test: colocated `server.test.ts` for each

**Interfaces:**
- Consumes: Tasks 1, 5.
- Produces: `PUT /v1/backups/{machine}` — raw binary body, headers `x-key-id`, `x-label`; refusals: 409 `key_mismatch` (key id ≠ current backup_keys.keyId), 413 `too_large` (> 8 MiB), 409 `too_many_machines` (> 10 distinct machineHash), 422 `bad_machine` (not 64 hex chars). On accept: insert generation = max+1, delete generations older than the newest 3, clear `stale` on nothing (new rows are stale=false), → 202 `{ generation }`. `GET /v1/backups` → `{ backups: [{ machine, label, size, generation, stale, created_at }] }` (newest generation per machine). `GET /v1/backups/{machine}` → latest non-deleted blob as `application/octet-stream` with `x-key-id`, `x-label`, `x-stale` headers; `?gen=` selects older. `DELETE /v1/backups/{machine}` → 204.

- [ ] **Step 1: Write failing tests**: auth required on all; upload→list→download round-trips bytes; 4th upload prunes generation 1; mismatched key id → 409 `key_mismatch`; 8 MiB + 1 byte → 413 `too_large`; 11th machine → 409 `too_many_machines`; stale blobs still downloadable with `x-stale: true`.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement** (read body with an explicit length check before buffering). Add a generous per-user upload rate limit using the existing `lib/server/ratelimit.ts` (pick ~60/hour; the client already hash-gates).
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(api): per-machine backup storage`

### Task 8: Accounts-client calls and the key cache

**Files:**
- Create: `pkg/tainer/accounts/backup.go`, `pkg/tainer/backup/keycache.go`
- Test: `pkg/tainer/accounts/backup_test.go`, `pkg/tainer/backup/keycache_test.go`

**Interfaces:**
- Consumes: `accounts.Client` (BaseURL/HTTP fields), `accounts.Session.AccessToken`; crypto from Task 3.
- Produces (on `*accounts.Client`, all take `accessToken string`): `GetBackupKey() (*BackupKey, error)` (nil, nil on 404), `PutBackupKey(wrapped, salt []byte) (*BackupKey, error)` (adopts the 409 winner), `UploadBackup(machine string, keyID string, label string, blob []byte) (int, error)` (returns generation; typed `*APIError` with Code `key_mismatch` etc. passes through), `ListBackups() ([]BackupInfo, error)`, `DownloadBackup(machine, gen string) (blob []byte, keyID, label string, stale bool, err error)`. `type BackupKey struct { KeyID string; Wrapped []byte; Salt []byte }`; `type BackupInfo struct { Machine, Label string; Size, Generation int; Stale bool; CreatedAt time.Time }`.
- Produces: key cache in the *accounts dir* (`~/.cyberstack`, same dir as account.json — my call: it must never be inside the backed-up tree): `backup.LoadKeyCache(dir string) (*KeyCache, error)` ((nil,nil) when absent), `backup.SaveKeyCache(dir string, kc *KeyCache) error` (0600, temp+rename — mirror accounts.Save), `type KeyCache struct { KeyID string; DataKey [32]byte }` (JSON, base64 field).

- [ ] **Step 1: Write failing tests**: httptest server asserting paths/headers/bodies for each call (follow `accounts/client_test.go` style); keycache round-trip + absent → (nil, nil) + file mode is 0600.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(backup): accounts API calls and local key cache`

### Task 9: Login establishes the data key

**Files:**
- Modify: `cmd/tainer/login.go` (`runLogin`, after a successful token exchange, while the password is still in scope)
- Test: extend `cmd/tainer/login_test.go`

**Interfaces:**
- Consumes: Tasks 3, 8. The accounts dir already flows through `runLogin(args, stdin, stdout, dir, client)`.
- Produces: `func establishBackupKey(dir, password string, s *accounts.Session, c *accounts.Client) error` in a new `cmd/tainer/backupkey.go`: GET key → unwrap with derived KEK → cache; 404 → NewDataKey, Wrap, PUT (adopt 409 winner by unwrapping it instead), cache. Wrong-password-shaped unwrap failure (can't happen on fresh login, can after reset) → clear cache, log line "settings backup: a new key will be created on your next login" — never fails the login. Non-darwin or any error: login output unchanged.

- [ ] **Step 1: Write failing test**: with a fake accounts server (login + backup-key routes), `runLogin` leaves a valid `KeyCache` in dir whose DataKey unwraps against the server-side wrapped key; and a second machine logging in (key already present server-side) ends with the *same* DataKey.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement** `establishBackupKey` and call it from `runLogin`; errors reported at most as one quiet stderr line.
- [ ] **Step 4: Run to verify pass** (all of login_test.go).
- [ ] **Step 5: Commit** — `feat(backup): login establishes the data key`

### Task 10: Push orchestration and hooks

**Files:**
- Create: `pkg/tainer/backup/push.go`
- Modify: `pkg/tainer/config/backup.go` (add `.git/config` to `configFiles`), the command paths for `init`, `destroy`, `config set`, `network set` (each gains one deferred `backup.TryPush(...)` call), `cmd/tainer/login.go` (push after key establishment)
- Test: `pkg/tainer/backup/push_test.go`, extend `pkg/tainer/config/backup_test.go`

**Interfaces:**
- Consumes: Tasks 2, 3, 4, 8.
- Produces: `func TryPush(baseDir, accountsDir string, c *accounts.Client) error` — no session, no key cache, or non-darwin → nil (silently not enabled); Pack → skip when sha256(tar) equals `lastHash` in the state file; Encrypt → UploadBackup with 30 s timeout; writes `<baseDir>/backup-state.json` `{ last_attempt, last_success, last_hash, generation, error, key_mismatch bool }` on every attempt. A `key_mismatch` APIError sets the flag (doctor copy: "log in again to resume backups"). **Never returns the command's exit path into failure: callers invoke it as `_ = backup.TryPush(...)` after their own success output.**
- Produces: `func Status(baseDir string) (*State, error)` reading that file; `type State` with the fields above.

- [ ] **Step 1: Write failing tests**: `TestPushSkipsWhenUnchanged` (two pushes, one upload on the fake server), `TestPushFailureIsQuiet` (server down → error recorded in state file, previous last_success preserved, function returns without panicking), `TestPushKeyMismatchSetsFlag` (server 409 key_mismatch → state.KeyMismatch true), `TestPushDisabledWithoutKey` (no cache → nil, no state file), and in config: `TestBackupIncludesGitConfig` (project with `.git/config` → copied).
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement**, then wire the four command call sites + login (each one line).
- [ ] **Step 4: Run to verify pass** — `go test ./pkg/tainer/backup/ ./pkg/tainer/config/ ./cmd/tainer/ -count=1`.
- [ ] **Step 5: Commit** — `feat(backup): quiet push after settings changes`

### Task 11: Restore with re-materialization

**Files:**
- Create: `pkg/tainer/backup/restore.go`
- Test: `pkg/tainer/backup/restore_test.go`

**Interfaces:**
- Consumes: Tasks 2, 3, 8.
- Produces: `func Offer(baseDir, accountsDir string, c *accounts.Client) (*BackupInfo, error)` — returns the latest non-stale backup for this MachineHash **only when the tree looks fresh**: `projects.json` absent, or its registry holds no project besides the control pod's self-registration. Else (nil, nil).
- Produces: `func Restore(baseDir, accountsDir string, c *accounts.Client, overwrite bool) (*RestoreSummary, error)` — download, Decrypt, Unpack; refuses a non-fresh tree unless overwrite; then re-materializes: for each registered project whose path is missing, create the dir, copy that project's files from `<baseDir>/backups/<name>/` into it, and when `.git/config` is among them run `git init` there and install it at `.git/config`. Existing folders are never touched. `type RestoreSummary struct { Projects, Rematerialized int; GitRemotes int; Skipped []string }`.

- [ ] **Step 1: Write failing tests**: `TestOfferOnlyOnFreshTree` (fresh → offer; one real project registered → nil), `TestRestoreRefusesNonFreshTree` (project added after offer → error without overwrite), `TestRestoreRematerializesProject` (missing `~/dev/foo` → recreated with tainer.yaml + .env; with a backed-up `.git/config`, `git -C foo config remote.origin.url` answers), `TestRestoreNeverTouchesExistingFolder` (existing dir with a sentinel file → untouched, listed in Skipped).
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement** (git steps via exec.Command("git", ...); a missing git binary records the project in Skipped with a note, not an error).
- [ ] **Step 4: Run to verify pass.**
- [ ] **Step 5: Commit** — `feat(backup): restore with project re-materialization`

### Task 12: The `tainer backup` command, login offer, doctor, API surface

**Files:**
- Create: `cmd/tainer/backup.go`, `cmd/tainer/backup_test.go`
- Modify: `cmd/tainer/main.go` (dispatch + usage text), `cmd/tainer/api.go` (add `{"backup", true, false}`), `cmd/tainer/login.go` (after Task 9's key step: run Offer, prompt y/N naming the manifest — "settings for this computer backed up <date>: N projects…"), the doctor checks (one new check reading `backup.Status`), `docs/api/cli-json-v1.md`
- Test: extend `cmd/tainer/login_test.go`, doctor tests alongside the existing doctor check tests

**Interfaces:**
- Consumes: Tasks 10, 11.
- Produces: `tainer backup now` (TryPush, but errors are *printed* here — this is the one surface where failure is loud), `tainer backup status` (last push, generation, machines list via ListBackups when logged in, or "settings backup is off on this machine — run `tainer login` to turn it on"), `tainer backup restore [--overwrite]`. All three honor `--json` in the house style (`jsonLine`, fail codes). Doctor: Pass "settings backed up <relative time>" / Warn on recorded error or `key_mismatch` ("log in again to resume backups") / Info when logged out.

- [ ] **Step 1: Write failing tests**: `runBackup` subcommand routing + `--json` output shapes (golden style used by other cmd tests); login-with-fresh-tree prints the offer and `y` triggers restore (fake server); doctor check copy for the three states.
- [ ] **Step 2: Run to verify failure.**
- [ ] **Step 3: Implement**; update usage text and `docs/api/cli-json-v1.md`.
- [ ] **Step 4: Run to verify pass** — `go test ./cmd/... ./pkg/... -count=1` and `gofmt -l . && go vet ./...` clean.
- [ ] **Step 5: Commit** — `feat(cli): tainer backup command, restore offer on login, doctor check`

### Task 13: End-to-end check against a dev tainer-id

**Files:**
- Test only; no new sources.

- [ ] **Step 1:** Run the tainer-id vitest suite whole (`cd tainer-id/app && npx vitest run`) — Expected: PASS.
- [ ] **Step 2:** With tainer-id running locally (`TAINER_ID_URL` pointed at it) and `TAINER_ACCOUNTS_DIR`/`XDG_CONFIG_HOME` pointed at a scratch dir: `tainer login` (test account) → `tainer backup now` → `tainer backup status` shows generation 1 → wipe the scratch config dir → `tainer login` again → accept the offer → assert `networks.json` and a re-materialized project folder exist. Record the transcript in the PR/commit message body.
- [ ] **Step 3: Commit** any fixes found — `fix(backup): findings from end-to-end run`
