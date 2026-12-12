package doctor

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/certsync"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
)

func TestReportHealthy(t *testing.T) {
	cases := []struct {
		name    string
		results []Result
		want    bool
	}{
		{"empty", nil, true},
		{"all ok", []Result{{Status: StatusOK}, {Status: StatusOK}}, true},
		{"warns are healthy", []Result{{Status: StatusOK}, {Status: StatusWarn}}, true},
		{"fail is unhealthy", []Result{{Status: StatusOK}, {Status: StatusFail}}, false},
		{"skip is unhealthy", []Result{{Status: StatusOK}, {Status: StatusSkip}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Report{Results: c.results}
			if got := r.Healthy(); got != c.want {
				t.Errorf("Healthy() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestReportCounts(t *testing.T) {
	r := Report{Results: []Result{
		{Status: StatusOK}, {Status: StatusOK},
		{Status: StatusWarn},
		{Status: StatusFail},
		{Status: StatusSkip}, {Status: StatusSkip}, {Status: StatusSkip},
	}}
	ok, warn, fail, skip := r.Counts()
	if ok != 2 || warn != 1 || fail != 1 || skip != 3 {
		t.Errorf("Counts() = %d/%d/%d/%d, want 2/1/1/3", ok, warn, fail, skip)
	}
}

func writeExpiredCert(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(config.CertsDir(), 0755); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "*.tainer.me"},
		DNSNames:     []string{"*.tainer.me", "tainer.me"},
		NotBefore:    time.Now().Add(-100 * 24 * time.Hour),
		NotAfter:     time.Now().Add(-24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(config.CertFile(), certPEM, 0644); err != nil {
		t.Fatal(err)
	}
}

func tlsResult(t *testing.T, d *run) Result {
	t.Helper()
	for _, r := range d.report.Results {
		if r.Name == "tls" {
			return r
		}
	}
	t.Fatal("no tls result")
	return Result{}
}

// Expired cert + a recorded failed refresh attempt: the fail line must
// name the endpoint and the last error so the user can see WHY the
// auto-refresh isn't saving them.
func TestCheckTLSExpiredWithFailedRefresh(t *testing.T) {
	writeExpiredCert(t)
	out, _ := json.Marshal(certsync.Outcome{CheckedAt: time.Now(), Err: "connection refused"})
	if err := os.WriteFile(filepath.Join(config.CertsDir(), ".last-check"), out, 0644); err != nil {
		t.Fatal(err)
	}

	d := &run{}
	d.checkTLS()
	r := tlsResult(t, d)
	if r.Status != StatusFail {
		t.Errorf("status = %v, want fail", r.Status)
	}
	combined := r.Detail + " " + r.Hint
	if !strings.Contains(combined, certsync.BaseURL()) {
		t.Errorf("tls result does not name the refresh endpoint: %q", combined)
	}
	if !strings.Contains(combined, "connection refused") {
		t.Errorf("tls result does not surface the last refresh error: %q", combined)
	}
}

// Expired cert, no refresh attempt recorded yet: the hint must say the
// cert refreshes automatically on the next command, not "reinstall".
func TestCheckTLSExpiredNoAttemptYet(t *testing.T) {
	writeExpiredCert(t)

	d := &run{}
	d.checkTLS()
	r := tlsResult(t, d)
	if r.Status != StatusFail {
		t.Errorf("status = %v, want fail", r.Status)
	}
	if !strings.Contains(strings.ToLower(r.Detail+" "+r.Hint), "automatic") {
		t.Errorf("hint should mention the automatic refresh: %q", r.Hint)
	}
	if strings.Contains(strings.ToLower(r.Hint), "reinstall") || strings.Contains(strings.ToLower(r.Hint), "update tainer") {
		t.Errorf("stale manual hint survived: %q", r.Hint)
	}
}

// The stopped count covers every registered project that has no
// running pod — not just engine-known pods (TAIN-119 convergence).
func TestCountStoppedCoversRegistryOnlyProjects(t *testing.T) {
	registered := []string{"blog", "shop", "api", "docs"}
	running := map[string]bool{"blog": true}
	if got := countStopped(registered, running); got != 3 {
		t.Fatalf("countStopped = %d, want 3", got)
	}
	if got := countStopped(nil, running); got != 0 {
		t.Fatalf("countStopped(nil) = %d, want 0", got)
	}
}

func TestCheckSSHConfig(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file modes")
	}
	hint := "sudo chown $USER ~/.ssh/config (or chmod u+w"

	t.Run("absent is ok", func(t *testing.T) {
		r := sshConfigResult(t.TempDir())
		if r.Status != StatusOK {
			t.Fatalf("status = %v", r.Status)
		}
	})
	t.Run("writable is ok", func(t *testing.T) {
		home := t.TempDir()
		os.MkdirAll(filepath.Join(home, ".ssh"), 0700)
		os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("x\n"), 0600)
		if r := sshConfigResult(home); r.Status != StatusOK {
			t.Fatalf("status = %v", r.Status)
		}
	})
	t.Run("read-only but already included is ok", func(t *testing.T) {
		home := t.TempDir()
		os.MkdirAll(filepath.Join(home, ".ssh"), 0700)
		os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("\nInclude ~/.cyberstack/0-tainer.conf\nHost x\n"), 0400)
		if r := sshConfigResult(home); r.Status != StatusOK {
			t.Fatalf("status = %v", r.Status)
		}
	})
	t.Run("read-only warns with hint", func(t *testing.T) {
		home := t.TempDir()
		os.MkdirAll(filepath.Join(home, ".ssh"), 0700)
		os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte("x\n"), 0400)
		r := sshConfigResult(home)
		if r.Status != StatusWarn {
			t.Fatalf("status = %v", r.Status)
		}
		if !strings.Contains(r.Hint, hint) || !strings.Contains(r.Detail, "not writable") {
			t.Errorf("result = %+v", r)
		}
	})
}

func TestDNSRepairHint(t *testing.T) {
	for _, want := range []string{"/etc/resolver/tainer.me", "nameserver 127.0.0.1", "port 7753", "sudo"} {
		if !strings.Contains(dnsRepairHint, want) {
			t.Errorf("hint missing %q: %s", want, dnsRepairHint)
		}
	}
	if strings.Contains(dnsRepairHint, "tainer start") {
		t.Errorf("start no longer installs the resolver: %s", dnsRepairHint)
	}
}

func TestDNSResultLinux(t *testing.T) {
	// Linux has no /etc/resolver: the truth is whether the system resolver
	// answers *.tainer.me with 127.0.0.1 (public wildcard or local override).
	r := dnsResult("linux", false, "", nil, "127.0.0.1", nil)
	if r.Status != StatusOK {
		t.Fatalf("linux + system resolution works must be ok, got %+v", r)
	}
	r = dnsResult("linux", false, "", nil, "", errors.New("NXDOMAIN"))
	if r.Status != StatusFail || !strings.Contains(r.Detail, "resolve") {
		t.Fatalf("linux + no resolution must fail mentioning resolution, got %+v", r)
	}
	if strings.Contains(r.Hint, "/etc/resolver") {
		t.Fatalf("linux hint must not mention the macOS /etc/resolver path, got %q", r.Hint)
	}
	r = dnsResult("linux", false, "", nil, "10.0.0.7", nil)
	if r.Status != StatusFail || !strings.Contains(r.Detail, "10.0.0.7") {
		t.Fatalf("linux + wrong address must fail naming it, got %+v", r)
	}
}

func TestDNSResultDarwin(t *testing.T) {
	if r := dnsResult("darwin", true, "127.0.0.1", nil, "", nil); r.Status != StatusOK {
		t.Fatalf("darwin healthy must be ok, got %+v", r)
	}
	if r := dnsResult("darwin", false, "", nil, "", nil); r.Status != StatusFail || !strings.Contains(r.Hint, "/etc/resolver") {
		t.Fatalf("darwin missing hook must fail with the resolver hint, got %+v", r)
	}
	if r := dnsResult("darwin", true, "", errors.New("timeout"), "", nil); r.Status != StatusFail {
		t.Fatalf("darwin responder down must fail, got %+v", r)
	}
	if r := dnsResult("darwin", true, "10.1.1.1", nil, "", nil); r.Status != StatusFail {
		t.Fatalf("darwin wrong answer must fail, got %+v", r)
	}
}

func TestDNSResultLinuxHintNamesRebindProtection(t *testing.T) {
	r := dnsResult("linux", false, "", nil, "", errors.New("no such host"))
	if !strings.Contains(r.Hint, "rebind") {
		t.Fatalf("the failure hint should explain rebind protection, got %q", r.Hint)
	}
}
