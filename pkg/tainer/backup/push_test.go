package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
)

// fakeID is an accounts server that lists backups and accepts uploads.
type fakeID struct {
	mu        sync.Mutex
	status    int    // reply status for uploads
	body      string // reply body for uploads
	list      string // reply body for GET /v1/backups
	uploads   int
	lists     int
	lastBlob  []byte
	lastKeyID string
}

func (f *fakeID) count() (uploads, lists int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.uploads, f.lists
}

// pushEnv builds a logged-in accounts dir with a key cache, a config tree
// and a fake accounts server counting uploads.
func pushEnv(t *testing.T, status int, body string) (base, acctDir string, c *accounts.Client, f *fakeID) {
	t.Helper()
	machine, err := MachineHash()
	if err != nil {
		t.Skip("machine identity unavailable on this platform")
	}
	base, acctDir = t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "projects.json"), []byte(`{"projects":{"a":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := accounts.Save(acctDir, &accounts.Session{Email: "a@b.c", UserID: "u", RefreshToken: "r", AccessToken: "t", AccessTokenExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	kc := &KeyCache{KeyID: "k1"}
	if err := SaveKeyCache(acctDir, kc); err != nil {
		t.Fatal(err)
	}
	f = &fakeID{status: status, body: body, list: `{"backups":[]}`}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/backups":
			f.lists++
			_, _ = w.Write([]byte(f.list))
		case r.Method == "PUT" && r.URL.Path == "/v1/backups/"+machine:
			f.uploads++
			f.lastBlob, _ = io.ReadAll(r.Body)
			f.lastKeyID = r.Header.Get("x-key-id")
			w.WriteHeader(f.status)
			_, _ = w.Write([]byte(f.body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return base, acctDir, &accounts.Client{BaseURL: srv.URL, HTTP: srv.Client()}, f
}

// serveThisMachine makes the fake list a fresh backup of this machine.
func (f *fakeID) serveThisMachine(t *testing.T, stale bool) {
	t.Helper()
	machine, _ := MachineHash()
	s := "false"
	if stale {
		s = "true"
	}
	f.mu.Lock()
	f.list = `{"backups":[{"machine":"` + machine + `","label":"Mac","generation":7,"stale":` + s + `,"created_at":"2026-12-01T10:00:00Z"}]}`
	f.mu.Unlock()
}

func TestPushSkipsWhenUnchanged(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":3}`)
	for i := 0; i < 2; i++ {
		if err := TryPush(base, acct, c); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := f.count(); n != 1 {
		t.Fatalf("uploads = %d, want 1", n)
	}
	st, err := Status(base)
	if err != nil || st.Generation != 3 || st.LastSuccess == "" || st.Error != "" || st.LastKeyID != "k1" {
		t.Fatalf("state %#v %v", st, err)
	}
	// A real change uploads again.
	if err := os.WriteFile(filepath.Join(base, "networks.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.count(); n != 2 {
		t.Fatalf("uploads = %d, want 2", n)
	}
}

func TestPushFailureIsQuiet(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":1}`)
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	prev, _ := Status(base)
	if err := os.WriteFile(filepath.Join(base, "networks.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c.BaseURL = "http://127.0.0.1:1" // nothing listens
	_ = TryPush(base, acct, c)
	st, err := Status(base)
	if err != nil || st.Error == "" {
		t.Fatalf("state %#v %v", st, err)
	}
	if st.LastSuccess != prev.LastSuccess || st.LastHash != prev.LastHash || st.Generation != prev.Generation {
		t.Fatalf("failure clobbered success: %#v vs %#v", st, prev)
	}
	if n, _ := f.count(); n != 1 {
		t.Fatal("unexpected upload")
	}
}

func TestPushKeyMismatchSetsFlag(t *testing.T) {
	base, acct, c, _ := pushEnv(t, 409, `{"error":{"code":"key_mismatch"}}`)
	_ = TryPush(base, acct, c)
	st, err := Status(base)
	if err != nil || !st.KeyMismatch || st.Error == "" {
		t.Fatalf("state %#v %v", st, err)
	}
}

func TestPushDisabledWithoutKey(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":1}`)
	if err := ClearKeyCache(acct); err != nil {
		t.Fatal(err)
	}
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "backup-state.json")); !os.IsNotExist(err) {
		t.Fatalf("state file written: %v", err)
	}
	if n, l := f.count(); n != 0 || l != 0 {
		t.Fatal("contacted the server without a key")
	}
}

// packedEntries returns the archive entries of an encrypted upload.
func packedEntries(t *testing.T, acct string, blob []byte) map[string]string {
	t.Helper()
	kc, err := LoadKeyCache(acct)
	if err != nil || kc == nil {
		t.Fatal(err)
	}
	machine, _ := MachineHash()
	packed, err := Decrypt(blob, kc.DataKey, machine, kc.KeyID)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		out[hdr.Name] = string(data)
	}
	return out
}

func TestPushRefreshesRegisteredProjectCopies(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":1}`)
	proj := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"tainer.yaml": "name: shop\n", ".env": "SECRET=one\n"} {
		if err := os.WriteFile(filepath.Join(proj, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg := `{"projects":{"shop":{"path":"` + proj + `"},"gone":{"path":"/nonexistent/gone"}}}`
	if err := os.WriteFile(filepath.Join(base, "projects.json"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}
	// No config.Backup call anywhere: the push itself must pick up the live files.
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	entries := packedEntries(t, acct, f.lastBlob)
	f.mu.Unlock()
	if entries["backups/shop/.env"] != "SECRET=one\n" || entries["backups/shop/tainer.yaml"] != "name: shop\n" {
		t.Fatalf("live project config not packed: %v", entries)
	}
	if fi, err := os.Stat(filepath.Join(base, "backups", "shop", ".env")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("copy mode: %v %v", fi, err)
	}
	first, _ := Status(base)

	// Unchanged: no upload, and the refresh leaves the tree stable.
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.count(); n != 1 {
		t.Fatalf("unchanged project re-uploaded: %d", n)
	}

	// A changed .env changes the hash and uploads.
	if err := os.WriteFile(filepath.Join(proj, ".env"), []byte("SECRET=two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	second, _ := Status(base)
	if n, _ := f.count(); n != 2 || second.LastHash == first.LastHash {
		t.Fatalf("uploads %d, hash %s -> %s", n, first.LastHash, second.LastHash)
	}
	f.mu.Lock()
	entries = packedEntries(t, acct, f.lastBlob)
	f.mu.Unlock()
	if entries["backups/shop/.env"] != "SECRET=two\n" {
		t.Fatalf("changed .env not packed: %q", entries["backups/shop/.env"])
	}
}

func TestPushRecordsPendingRestoreInsteadOfReplacing(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":8}`)
	f.serveThisMachine(t, false)
	// A declined offer followed by any settings command: nothing uploads.
	for i := 0; i < 2; i++ {
		if err := TryPush(base, acct, c); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := f.count(); n != 0 {
		t.Fatalf("quiet push replaced an unrestored backup (%d uploads)", n)
	}
	st, err := Status(base)
	if err != nil || !st.RestorePending || st.PendingGeneration != 7 || st.PendingTime().IsZero() || st.Error != "" {
		t.Fatalf("state %#v %v", st, err)
	}
	// backup now is explicit consent: it uploads and clears the pending restore.
	if err := Push(base, acct, c, PushOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.count(); n != 1 {
		t.Fatalf("forced push uploads = %d", n)
	}
	if st, _ = Status(base); st.RestorePending || st.LastKeyID != "k1" || st.Generation != 8 {
		t.Fatalf("after force: %#v", st)
	}
	// From now on this install owns the backup: quiet pushes go through.
	if err := os.WriteFile(filepath.Join(base, "networks.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, listsBefore := f.count()
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if n, l := f.count(); n != 2 || l != listsBefore {
		t.Fatalf("uploads %d, lists %d (before %d)", n, l, listsBefore)
	}
}

func TestPushIgnoresStaleBackupOfThisMachine(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":1}`)
	f.serveThisMachine(t, true)
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.count(); n != 1 {
		t.Fatalf("uploads = %d", n)
	}
	if st, _ := Status(base); st.RestorePending {
		t.Fatalf("stale backup marked pending: %#v", st)
	}
}

func TestPushListFailureUploadsNothing(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":1}`)
	f.list = `not json`
	_ = TryPush(base, acct, c)
	if n, _ := f.count(); n != 0 {
		t.Fatal("uploaded without knowing whether a backup exists")
	}
	if st, _ := Status(base); st == nil || st.Error == "" {
		t.Fatalf("state %#v", st)
	}
}

func TestPushNewKeyUploadsUnchangedSettings(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":2}`)
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	// Password reset (or another account): same settings, new key id.
	if err := SaveKeyCache(acct, &KeyCache{KeyID: "k2"}); err != nil {
		t.Fatal(err)
	}
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	n, kid := f.uploads, f.lastKeyID
	f.mu.Unlock()
	if n != 2 || kid != "k2" {
		t.Fatalf("uploads %d, last key id %q", n, kid)
	}
	if st, _ := Status(base); st.LastKeyID != "k2" {
		t.Fatalf("state %#v", st)
	}
}

func TestForcePushUploadsUnchanged(t *testing.T) {
	base, acct, c, f := pushEnv(t, 200, `{"generation":2}`)
	for i := 0; i < 2; i++ {
		if err := Push(base, acct, c, PushOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := f.count(); n != 2 {
		t.Fatalf("uploads = %d, want 2", n)
	}
}
