package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
)

// backupEnv is an isolated home + config tree, an accounts dir holding a
// session and a cached key, and an id stub serving /v1/backups.
type backupEnv struct {
	home, base, acct string
	machine          string
	st               *idStub
	uploads          int
	failUpload       bool
	keyID            string // key id the stub reports for the stored backup
	stored           []byte // blob served for download; nil means no backup
	storedStale      bool   // the stored backup predates a password reset
	kc               *backup.KeyCache
}

func newBackupEnv(t *testing.T) *backupEnv {
	t.Helper()
	machine, err := backup.MachineHash()
	if err != nil {
		t.Skip("machine identity unavailable on this platform")
	}
	e := &backupEnv{machine: machine, home: t.TempDir(), acct: t.TempDir(), keyID: "k-1"}
	t.Setenv("HOME", e.home)
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	e.base = filepath.Join(xdg, "tainer")
	if err := os.MkdirAll(e.base, 0o755); err != nil {
		t.Fatal(err)
	}
	e.kc = &backup.KeyCache{KeyID: "k-1"}
	e.kc.DataKey[0] = 9
	e.st = newIDStub(t, 0, "", "")
	inner := e.st.srv.Config.Handler
	e.st.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/backups" && r.Method == "GET":
			if e.stored == nil {
				_, _ = w.Write([]byte(`{"backups":[]}`))
				return
			}
			stale := "false"
			if e.storedStale {
				stale = "true"
			}
			_, _ = w.Write([]byte(`{"backups":[{"machine":"` + e.machine + `","label":"This Mac","generation":3,"stale":` + stale + `,"created_at":"2026-12-01T10:00:00Z"},{"machine":"other","label":"Old Mac","generation":1,"stale":true,"created_at":"2026-11-01T10:00:00Z"}]}`))
		case r.URL.Path == "/v1/backups/"+e.machine && r.Method == "GET":
			w.Header().Set("x-key-id", e.keyID)
			w.Header().Set("x-stale", "false")
			_, _ = w.Write(e.stored)
		case r.URL.Path == "/v1/backups/"+e.machine && r.Method == "PUT":
			e.uploads++
			if e.failUpload {
				w.WriteHeader(500)
				_, _ = w.Write([]byte(`{"error":{"code":"boom"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"generation":4}`))
		default:
			inner.ServeHTTP(w, r)
		}
	})
	return e
}

func (e *backupEnv) signIn(t *testing.T) {
	t.Helper()
	if err := accounts.Save(e.acct, &accounts.Session{Email: "a@b.c", UserID: "u", RefreshToken: "r", AccessToken: "t", AccessTokenExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := backup.SaveKeyCache(e.acct, e.kc); err != nil {
		t.Fatal(err)
	}
}

// storeBackup packs a tree holding one project folder-less registry entry and
// serves it encrypted under the env's key.
func (e *backupEnv) storeBackup(t *testing.T) {
	t.Helper()
	src := t.TempDir()
	foo := filepath.Join(e.home, "dev", "foo")
	reg := `{"projects":{"control":{"path":"` + filepath.Join(e.base, "control") + `"},"foo":{"path":"` + foo + `"}}}`
	for p, s := range map[string]string{
		"projects.json":           reg,
		"backups/foo/tainer.yaml": "name: foo\n",
	} {
		full := filepath.Join(src, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	packed, _, err := backup.Pack(src)
	if err != nil {
		t.Fatal(err)
	}
	if e.stored, err = backup.Encrypt(packed, e.kc.DataKey, e.machine, e.kc.KeyID); err != nil {
		t.Fatal(err)
	}
}

func (e *backupEnv) run(args ...string) (int, string) {
	var out bytes.Buffer
	code := runBackup(args, &out, e.base, e.acct, e.st.client())
	return code, out.String()
}

func docOf(t *testing.T, s string) map[string]any {
	t.Helper()
	return decodeDoc(t, bytes.NewBufferString(s))
}

func TestBackupRouting(t *testing.T) {
	e := newBackupEnv(t)
	for _, args := range [][]string{{"--json"}, {"bogus", "--json"}, {"now", "extra", "--json"}, {"status", "--overwrite", "--json"}} {
		code, out := e.run(args...)
		if code != 1 || errCodeOf(t, bytes.NewBufferString(out)) != "invalid-arguments" {
			t.Errorf("%v: exit %d out %s", args, code, out)
		}
	}
}

func TestBackupStatusOffWhenLoggedOut(t *testing.T) {
	e := newBackupEnv(t)
	code, out := e.run("status", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if d := docOf(t, out); d["enabled"] != false {
		t.Errorf("doc %v", d)
	}
	_, human := e.run("status")
	if !strings.Contains(human, "settings backup is off on this machine — run `tainer login` to turn it on") {
		t.Errorf("human: %q", human)
	}
}

func TestBackupStatusListsMachines(t *testing.T) {
	e := newBackupEnv(t)
	e.signIn(t)
	e.storeBackup(t)
	if err := os.WriteFile(filepath.Join(e.base, "backup-state.json"), []byte(`{"last_attempt":"2026-12-02T10:00:00Z","last_success":"2026-12-02T10:00:00Z","generation":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := e.run("status", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	d := docOf(t, out)
	if d["enabled"] != true || d["generation"] != float64(3) || d["lastSuccess"] != "2026-12-02T10:00:00Z" {
		t.Errorf("doc %v", d)
	}
	ms, _ := d["machines"].([]any)
	if len(ms) != 2 {
		t.Fatalf("machines %v", d["machines"])
	}
	first := ms[0].(map[string]any)
	if first["label"] != "This Mac" || first["thisMachine"] != true || first["generation"] != float64(3) {
		t.Errorf("machine %v", first)
	}
	if strings.Contains(out, e.machine) {
		t.Errorf("machine hash leaked: %s", out)
	}
	_, human := e.run("status")
	for _, want := range []string{"Last backup", "This Mac", "Old Mac"} {
		if !strings.Contains(human, want) {
			t.Errorf("human missing %q: %s", want, human)
		}
	}
}

func TestBackupNowOffWhenLoggedOut(t *testing.T) {
	e := newBackupEnv(t)
	code, out := e.run("now", "--json")
	if code != 1 || errCodeOf(t, bytes.NewBufferString(out)) != "backup-off" {
		t.Errorf("exit %d out %s", code, out)
	}
}

func TestBackupNowUploadsAndReports(t *testing.T) {
	e := newBackupEnv(t)
	e.signIn(t)
	code, out := e.run("now", "--json")
	if code != 0 || e.uploads != 1 {
		t.Fatalf("exit %d uploads %d: %s", code, e.uploads, out)
	}
	d := docOf(t, out)
	if d["backedUp"] != true || d["generation"] != float64(4) {
		t.Errorf("doc %v", d)
	}
}

func TestBackupNowFailureIsLoud(t *testing.T) {
	e := newBackupEnv(t)
	e.signIn(t)
	e.failUpload = true
	code, out := e.run("now", "--json")
	if code != 1 || errCodeOf(t, bytes.NewBufferString(out)) != "backup-failed" {
		t.Errorf("exit %d out %s", code, out)
	}
}

func TestBackupRestoreJSON(t *testing.T) {
	e := newBackupEnv(t)
	e.signIn(t)
	e.storeBackup(t)
	code, out := e.run("restore", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	d := docOf(t, out)
	if d["restored"] != true || d["projects"] != float64(1) || d["rematerialized"] != float64(1) {
		t.Errorf("doc %v", d)
	}
	if _, err := os.Stat(filepath.Join(e.home, "dev", "foo", "tainer.yaml")); err != nil {
		t.Errorf("project folder not recreated: %v", err)
	}
}

func TestRestoreSummaryCopy(t *testing.T) {
	var out bytes.Buffer
	printRestoreSummary(&out, &backup.RestoreSummary{Projects: 3, Rematerialized: 2, GitRemotes: 1})
	for _, want := range []string{"Restored settings: 3 projects, 2 folders recreated, 1 with git remotes", "Config and git remotes are back; the code comes from git"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q:\n%s", want, out.String())
		}
	}
}

func TestBackupRestoreDifferentKeyIsCleanError(t *testing.T) {
	e := newBackupEnv(t)
	e.signIn(t)
	e.storeBackup(t)
	e.keyID = "k-other"
	code, out := e.run("restore", "--json")
	if code != 1 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var m struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	if m.Error.Code != "restore-failed" || m.Error.Message != "this backup was made with a different backup key" {
		t.Errorf("error %+v", m.Error)
	}
}

func TestBackupRestoreRefusesBusyTreeWithoutOverwrite(t *testing.T) {
	e := newBackupEnv(t)
	e.signIn(t)
	e.storeBackup(t)
	if err := os.WriteFile(filepath.Join(e.base, "projects.json"), []byte(`{"projects":{"mine":{"path":"/x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := e.run("restore", "--json"); code != 1 || errCodeOf(t, bytes.NewBufferString(out)) != "restore-failed" {
		t.Fatalf("exit %d: %s", code, out)
	}
	if code, out := e.run("restore", "--overwrite", "--json"); code != 0 {
		t.Fatalf("overwrite: exit %d: %s", code, out)
	}
}

// loginWith runs a human-mode login on a fresh accounts dir against the env's
// stub, feeding stdin as typed (email, password, then any prompt answer).
func (e *backupEnv) loginWith(t *testing.T, stdin string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := runLogin(nil, strings.NewReader(stdin), &out, e.acct, e.st.client())
	return code, out.String()
}

// keyed makes the stub serve a backup key record so login caches e.kc's key.
func (e *backupEnv) serveKeyFor(t *testing.T, password string) {
	t.Helper()
	salt := []byte("0123456789abcdef")
	wrapped, err := backup.WrapKey(e.kc.DataKey, backup.DeriveKEK(password, salt))
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := json.Marshal(map[string]string{"key_id": "k-1", "wrapped_key": b64(wrapped), "kdf_salt": b64(salt)})
	inner := e.st.srv.Config.Handler
	e.st.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/backup-key" && r.Method == "GET" {
			_, _ = w.Write(rec)
			return
		}
		inner.ServeHTTP(w, r)
	})
}

func TestLoginOffersRestoreOnFreshTree(t *testing.T) {
	e := newBackupEnv(t)
	e.storeBackup(t)
	e.serveKeyFor(t, "s3cret")
	code, out := e.loginWith(t, "leni@example.com\ns3cret\ny\n")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	for _, want := range []string{"Logged in as leni@example.com", "Settings for this computer were backed up on 1 Dec 2026", "Restore them now? [y/N]", "Restored settings"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(e.home, "dev", "foo", "tainer.yaml")); err != nil {
		t.Errorf("project folder not recreated: %v", err)
	}
}

func TestLoginDeclinedOfferKeepsBackupAndSkipsPush(t *testing.T) {
	e := newBackupEnv(t)
	e.storeBackup(t)
	e.serveKeyFor(t, "s3cret")
	for _, answer := range []string{"n\n", "\n", ""} {
		code, out := e.loginWith(t, "leni@example.com\ns3cret\n"+answer)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, out)
		}
		if !strings.Contains(out, "tainer backup restore") {
			t.Errorf("no restore hint after declining %q:\n%s", answer, out)
		}
		if e.uploads != 0 {
			t.Fatalf("declined offer must not overwrite the stored backup (uploads=%d)", e.uploads)
		}
		if _, err := os.Stat(filepath.Join(e.home, "dev", "foo")); err == nil {
			t.Errorf("declined offer restored anyway")
		}
	}
}

func TestLoginOfferErrorIsQuiet(t *testing.T) {
	e := newBackupEnv(t)
	e.serveKeyFor(t, "s3cret")
	inner := e.st.srv.Config.Handler
	e.st.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/backups" {
			w.WriteHeader(500)
			return
		}
		inner.ServeHTTP(w, r)
	})
	code, out := e.loginWith(t, "leni@example.com\ns3cret\n")
	if code != 0 || strings.Contains(out, "Restore") {
		t.Errorf("exit %d out %s", code, out)
	}
}

func TestLoginJSONNeverPromptsButProtectsBackup(t *testing.T) {
	e := newBackupEnv(t)
	e.storeBackup(t)
	e.serveKeyFor(t, "s3cret")
	var out bytes.Buffer
	in := strings.NewReader(`{"email":"leni@example.com","password":"s3cret"}`)
	if code := runLogin([]string{"--json"}, in, &out, e.acct, e.st.client()); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if strings.Contains(out.String(), "Restore") || e.uploads != 0 {
		t.Errorf("uploads %d out %s", e.uploads, out.String())
	}
	d := docOf(t, out.String())
	ra, _ := d["restoreAvailable"].(map[string]any)
	if ra == nil || ra["generation"] != float64(3) || ra["createdAt"] != "2026-12-01T10:00:00.000Z" {
		t.Errorf("restoreAvailable %v", d["restoreAvailable"])
	}
}

func TestLoginJSONWithoutBackupHasNoRestoreAvailable(t *testing.T) {
	e := newBackupEnv(t)
	e.serveKeyFor(t, "s3cret")
	var out bytes.Buffer
	in := strings.NewReader(`{"email":"leni@example.com","password":"s3cret"}`)
	if code := runLogin([]string{"--json"}, in, &out, e.acct, e.st.client()); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	if d := docOf(t, out.String()); d["restoreAvailable"] != nil || e.uploads != 1 {
		t.Errorf("uploads %d doc %v", e.uploads, d)
	}
}

// The tree is no longer fresh (a project was made before logging in), so no
// offer is shown, but the stored backup is still protected and announced.
func TestLoginOnBusyTreeProtectsBackupAndSaysSo(t *testing.T) {
	e := newBackupEnv(t)
	e.storeBackup(t)
	e.serveKeyFor(t, "s3cret")
	if err := os.WriteFile(filepath.Join(e.base, "projects.json"), []byte(`{"projects":{"new":{"path":"/x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := e.loginWith(t, "leni@example.com\ns3cret\n")
	if code != 0 || e.uploads != 0 {
		t.Fatalf("exit %d uploads %d: %s", code, e.uploads, out)
	}
	if strings.Contains(out, "Restore them now?") || !strings.Contains(out, "A backup of this computer from 1 Dec 2026 hasn't been restored — `tainer backup restore` to bring it back, or `tainer backup now` to replace it.") {
		t.Errorf("output:\n%s", out)
	}
}

func TestLoginSaysStaleBackupCannotBeOpened(t *testing.T) {
	e := newBackupEnv(t)
	e.storeBackup(t)
	e.storedStale = true
	e.serveKeyFor(t, "s3cret")
	code, out := e.loginWith(t, "leni@example.com\ns3cret\n")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if strings.Contains(out, "Restore them now?") || !strings.Contains(out, "backups from before the password reset can't be opened") {
		t.Errorf("output:\n%s", out)
	}
	if e.uploads != 1 {
		t.Errorf("stale backup should not block the first push (uploads %d)", e.uploads)
	}
}

// A declined offer, then a settings command, then `backup now`.
func TestDeclinedThenQuietPushThenBackupNow(t *testing.T) {
	e := newBackupEnv(t)
	e.storeBackup(t)
	e.serveKeyFor(t, "s3cret")
	if code, out := e.loginWith(t, "leni@example.com\ns3cret\nn\n"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if err := os.WriteFile(filepath.Join(e.base, "networks.json"), []byte(`{"mode":"compat"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backup.TryPush(e.base, e.acct, e.st.client()); err != nil {
		t.Fatal(err)
	}
	if e.uploads != 0 {
		t.Fatalf("quiet push replaced the unrestored backup (uploads %d)", e.uploads)
	}
	_, human := e.run("status")
	if !strings.Contains(human, "hasn't been restored") {
		t.Errorf("status does not mention the pending restore:\n%s", human)
	}
	_, js := e.run("status", "--json")
	if ra, _ := docOf(t, js)["restoreAvailable"].(map[string]any); ra == nil || ra["generation"] != float64(3) {
		t.Errorf("status json: %s", js)
	}
	if code, out := e.run("now", "--json"); code != 0 || e.uploads != 1 {
		t.Fatalf("backup now: exit %d uploads %d: %s", code, e.uploads, out)
	}
	if st, _ := backup.Status(e.base); st == nil || st.RestorePending {
		t.Errorf("pending not cleared: %#v", st)
	}
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
