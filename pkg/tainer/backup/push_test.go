package backup

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
)

// pushEnv builds a logged-in accounts dir with a key cache, a config tree
// and a fake accounts server counting uploads.
func pushEnv(t *testing.T, status int, body string) (base, acctDir string, c *accounts.Client, uploads *int32) {
	t.Helper()
	if _, err := MachineHash(); err != nil {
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
	uploads = new(int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(uploads, 1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return base, acctDir, &accounts.Client{BaseURL: srv.URL, HTTP: srv.Client()}, uploads
}

func TestPushSkipsWhenUnchanged(t *testing.T) {
	base, acct, c, uploads := pushEnv(t, 200, `{"generation":3}`)
	for i := 0; i < 2; i++ {
		if err := TryPush(base, acct, c); err != nil {
			t.Fatal(err)
		}
	}
	if n := atomic.LoadInt32(uploads); n != 1 {
		t.Fatalf("uploads = %d, want 1", n)
	}
	st, err := Status(base)
	if err != nil || st.Generation != 3 || st.LastSuccess == "" || st.Error != "" {
		t.Fatalf("state %#v %v", st, err)
	}
	// A real change uploads again.
	if err := os.WriteFile(filepath.Join(base, "networks.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if n := atomic.LoadInt32(uploads); n != 2 {
		t.Fatalf("uploads = %d, want 2", n)
	}
}

func TestPushFailureIsQuiet(t *testing.T) {
	base, acct, c, uploads := pushEnv(t, 200, `{"generation":1}`)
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
	if atomic.LoadInt32(uploads) != 1 {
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
	base, acct, c, uploads := pushEnv(t, 200, `{"generation":1}`)
	if err := os.Remove(filepath.Join(acct, keyCacheFile)); err != nil {
		t.Fatal(err)
	}
	if err := TryPush(base, acct, c); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "backup-state.json")); !os.IsNotExist(err) {
		t.Fatalf("state file written: %v", err)
	}
	if atomic.LoadInt32(uploads) != 0 {
		t.Fatal("uploaded without a key")
	}
}
