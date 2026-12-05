package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
)

const backupKeyCacheFile = "backup-key.json"

// establishBackupKey makes sure this machine holds the account's settings
// backup data key, cached in dir. The key is created on the first login of the
// account and adopted from the server on every other machine. It never touches
// the login result: callers report a returned error as one quiet line.
func establishBackupKey(dir, password string, s *accounts.Session, c *accounts.Client) error {
	rec, err := c.GetBackupKey(s.AccessToken)
	if err != nil {
		return fmt.Errorf("settings backup: %w", err)
	}
	if rec == nil {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return fmt.Errorf("settings backup: %w", err)
		}
		dk, err := backup.NewDataKey()
		if err != nil {
			return fmt.Errorf("settings backup: %w", err)
		}
		wrapped, err := backup.WrapKey(dk, backup.DeriveKEK(password, salt))
		if err != nil {
			return fmt.Errorf("settings backup: %w", err)
		}
		// On the 409 race the winner's record comes back and is adopted below.
		if rec, err = c.PutBackupKey(s.AccessToken, wrapped, salt); err != nil {
			return fmt.Errorf("settings backup: %w", err)
		}
	}
	dk, err := backup.UnwrapKey(rec.Wrapped, backup.DeriveKEK(password, rec.Salt))
	if err != nil {
		// The server key was wrapped under a different password (after a
		// reset). Leave the record alone; the server drops it on reset.
		if rerr := os.Remove(filepath.Join(dir, backupKeyCacheFile)); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			return fmt.Errorf("settings backup: %w", rerr)
		}
		fmt.Fprintln(os.Stderr, "settings backup: a new key will be created on your next login")
		return nil
	}
	if err := backup.SaveKeyCache(dir, &backup.KeyCache{KeyID: rec.KeyID, DataKey: dk}); err != nil {
		return fmt.Errorf("settings backup: %w", err)
	}
	return nil
}

// pushBackup is the best-effort settings backup run after a command's own
// success output. It never affects the command's exit path.
func pushBackup() {
	dir, err := accountsDir()
	if err != nil {
		return
	}
	_ = backup.TryPush(config.BaseDir(), dir, accounts.NewClient())
}
