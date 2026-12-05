package backup

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
)

const testKeyID = "k1"

type restoreEnv struct {
	base, acct string
	c          *accounts.Client
	projDir    string // parent for restored project folders
	machine    string
	stale      bool
}

// newRestoreEnv builds a source tree with project foo (folder removed again),
// packs and encrypts it, and serves it from a fake accounts server. base is
// a fresh tree holding only the control pod.
func newRestoreEnv(t *testing.T, withGit bool) *restoreEnv {
	t.Helper()
	machine, err := MachineHash()
	if err != nil {
		t.Skip("machine identity unavailable on this platform")
	}
	e := &restoreEnv{machine: machine, projDir: t.TempDir(), base: t.TempDir(), acct: t.TempDir()}
	src := t.TempDir()
	fooDir := filepath.Join(e.projDir, "foo")
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(src, "projects.json"), `{"projects":{"control":{"path":"`+filepath.Join(e.base, "control")+`"},"foo":{"path":"`+fooDir+`"}}}`)
	write(filepath.Join(src, "backups/foo/tainer.yaml"), "name: foo\n")
	write(filepath.Join(src, "backups/foo/.env"), "A=1\n")
	if withGit {
		write(filepath.Join(src, "backups/foo/.git/config"), "[remote \"origin\"]\n\turl = git@example.com:x/foo.git\n")
	}
	packed, _, err := Pack(src)
	if err != nil {
		t.Fatal(err)
	}
	kc := &KeyCache{KeyID: testKeyID}
	kc.DataKey[0] = 7
	blob, err := Encrypt(packed, kc.DataKey)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/backups":
			_, _ = w.Write([]byte(`{"backups":[{"machine":"` + machine + `","label":"Mac","generation":2,"stale":` + map[bool]string{true: "true", false: "false"}[e.stale] + `}]}`))
		case r.URL.Path == "/v1/backups/"+machine:
			w.Header().Set("x-key-id", testKeyID)
			w.Header().Set("x-stale", map[bool]string{true: "true", false: "false"}[e.stale])
			_, _ = w.Write(blob)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e.c = &accounts.Client{BaseURL: srv.URL, HTTP: srv.Client()}

	write(filepath.Join(e.base, "projects.json"), `{"projects":{"control":{"path":"`+filepath.Join(e.base, "control")+`"}}}`)
	if err := accounts.Save(e.acct, &accounts.Session{Email: "a@b.c", UserID: "u", RefreshToken: "r", AccessToken: "t", AccessTokenExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := SaveKeyCache(e.acct, kc); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestOfferOnlyOnFreshTree(t *testing.T) {
	e := newRestoreEnv(t, false)
	info, err := Offer(e.base, e.acct, e.c)
	if err != nil || info == nil || info.Generation != 2 {
		t.Fatalf("fresh tree: %#v %v", info, err)
	}
	if err := os.Remove(filepath.Join(e.base, "projects.json")); err != nil {
		t.Fatal(err)
	}
	if info, err := Offer(e.base, e.acct, e.c); err != nil || info == nil {
		t.Fatalf("absent projects.json: %#v %v", info, err)
	}
	if err := os.WriteFile(filepath.Join(e.base, "projects.json"), []byte(`{"projects":{"control":{"path":"`+filepath.Join(e.base, "control")+`"},"real":{"path":"/x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if info, err := Offer(e.base, e.acct, e.c); err != nil || info != nil {
		t.Fatalf("one real project: %#v %v", info, err)
	}
}

func TestOfferSkipsStaleBackup(t *testing.T) {
	e := newRestoreEnv(t, false)
	e.stale = true
	if info, err := Offer(e.base, e.acct, e.c); err != nil || info != nil {
		t.Fatalf("stale: %#v %v", info, err)
	}
}

func TestRestoreRefusesNonFreshTree(t *testing.T) {
	e := newRestoreEnv(t, false)
	if _, err := Offer(e.base, e.acct, e.c); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.base, "projects.json"), []byte(`{"projects":{"late":{"path":"/x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(e.base, e.acct, e.c, false); err == nil {
		t.Fatal("expected refusal")
	}
	if _, err := Restore(e.base, e.acct, e.c, true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
}

func TestRestoreRematerializesProject(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	e := newRestoreEnv(t, true)
	sum, err := Restore(e.base, e.acct, e.c, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Projects != 1 || sum.Rematerialized != 1 || sum.GitRemotes != 1 || len(sum.Skipped) != 0 {
		t.Fatalf("summary %#v", sum)
	}
	foo := filepath.Join(e.projDir, "foo")
	for _, f := range []string{"tainer.yaml", ".env"} {
		if _, err := os.Stat(filepath.Join(foo, f)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	out, err := exec.Command("git", "-C", foo, "config", "remote.origin.url").Output()
	if err != nil || strings.TrimSpace(string(out)) != "git@example.com:x/foo.git" {
		t.Fatalf("remote: %q %v", out, err)
	}
	if err := exec.Command("git", "-C", foo, "rev-parse", "--git-dir").Run(); err != nil {
		t.Fatalf("not a real repository: %v", err)
	}
}

func TestRestoreNeverTouchesExistingFolder(t *testing.T) {
	e := newRestoreEnv(t, true)
	foo := filepath.Join(e.projDir, "foo")
	if err := os.MkdirAll(filepath.Join(foo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(foo, "sentinel")
	gitCfg := filepath.Join(foo, ".git", "config")
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gitCfg, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := Restore(e.base, e.acct, e.c, false)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Rematerialized != 0 || len(sum.Skipped) != 1 || !strings.HasPrefix(sum.Skipped[0], "foo:") {
		t.Fatalf("summary %#v", sum)
	}
	if b, _ := os.ReadFile(sentinel); string(b) != "keep" {
		t.Fatal("sentinel changed")
	}
	if b, _ := os.ReadFile(gitCfg); string(b) != "mine" {
		t.Fatal(".git/config changed")
	}
	if _, err := os.Stat(filepath.Join(foo, "tainer.yaml")); err == nil {
		t.Fatal("tainer.yaml written into existing folder")
	}
}
