package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
)

func TestBackupResultForEachState(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	ok := func(ago time.Duration) *backup.State {
		return &backup.State{LastSuccess: now.Add(-ago).Format(time.RFC3339)}
	}
	cases := []struct {
		name     string
		st       *backup.State
		err      error
		loggedIn bool
		status   Status
		detail   string
		hint     string
	}{
		{"logged out", nil, os.ErrNotExist, false, StatusOK, "settings backup is off", "tainer login"},
		{"not yet run", nil, os.ErrNotExist, true, StatusOK, "no settings backup yet", ""},
		{"recent", ok(2 * time.Minute), nil, true, StatusOK, "settings backed up 2 minutes ago", ""},
		{"hours", ok(3 * time.Hour), nil, true, StatusOK, "settings backed up 3 hours ago", ""},
		{"days", ok(48 * time.Hour), nil, true, StatusOK, "settings backed up 2 days ago", ""},
		{"just now", ok(10 * time.Second), nil, true, StatusOK, "settings backed up just now", ""},
		{"key mismatch", &backup.State{KeyMismatch: true, Error: "x"}, nil, true, StatusWarn, "settings backup is paused", "log in again to resume backups"},
		{"recorded error", &backup.State{Error: "upload failed", LastSuccess: now.Add(-time.Hour).Format(time.RFC3339)}, nil, true, StatusWarn, "last settings backup failed: upload failed", "tainer backup now"},
		{"restore pending", &backup.State{RestorePending: true, PendingGeneration: 3, PendingCreatedAt: "2026-12-01T10:00:00Z"}, nil, true, StatusWarn, "a backup of this computer from 1 Dec 2026 hasn't been restored", "`tainer backup restore` to bring it back, or `tainer backup now` to replace it"},
		{"unreadable state", nil, errors.New("parse backup-state.json: bad"), true, StatusWarn, "couldn't read the settings backup state", ""},
	}
	for _, c := range cases {
		r := backupResult(c.st, c.err, c.loggedIn, now)
		if r.Name != "backup" || r.Status != c.status || !strings.Contains(r.Detail, c.detail) || !strings.Contains(r.Hint, c.hint) {
			t.Errorf("%s: got %+v", c.name, r)
		}
		for _, banned := range []string{"podman", "docker", "engine"} {
			if strings.Contains(strings.ToLower(r.Detail+r.Hint), banned) {
				t.Errorf("%s: copy names %q", c.name, banned)
			}
		}
	}
}

func TestCheckBackupReadsStateAndSession(t *testing.T) {
	base, acct := t.TempDir(), t.TempDir()
	d := &run{opts: Options{BaseDir: base, AccountsDir: acct}}
	d.checkBackup(context.Background())
	if len(d.report.Results) != 1 || d.report.Results[0].Status != StatusOK || !strings.Contains(d.report.Results[0].Detail, "off") {
		t.Fatalf("logged out: %+v", d.report.Results)
	}
	if err := accounts.Save(acct, &accounts.Session{Email: "a@b.c", UserID: "u", RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	// A session without a cached backup key (everyone logged in before
	// backups existed) still has backups off.
	d = &run{opts: Options{BaseDir: base, AccountsDir: acct}}
	d.checkBackup(context.Background())
	if r := d.report.Results[0]; r.Status != StatusOK || r.Detail != "settings backup is off on this machine" || r.Hint != "run `tainer login` to turn it on" {
		t.Fatalf("session without key: %+v", r)
	}
	if err := backup.SaveKeyCache(acct, &backup.KeyCache{KeyID: "k1"}); err != nil {
		t.Fatal(err)
	}
	state := `{"last_success":"` + time.Now().Add(-5*time.Minute).UTC().Format(time.RFC3339) + `"}`
	if err := os.WriteFile(filepath.Join(base, "backup-state.json"), []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	d = &run{opts: Options{BaseDir: base, AccountsDir: acct}}
	d.checkBackup(context.Background())
	if r := d.report.Results[0]; r.Status != StatusOK || !strings.Contains(r.Detail, "backed up 5 minutes ago") {
		t.Fatalf("logged in: %+v", r)
	}
}

func TestCheckBackupSkippedWithoutAccountsDir(t *testing.T) {
	d := &run{}
	d.checkBackup(context.Background())
	if len(d.report.Results) != 0 {
		t.Fatalf("expected no result: %+v", d.report.Results)
	}
}
