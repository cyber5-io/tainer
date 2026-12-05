package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/config"
)

const (
	stateFile     = "backup-state.json"
	uploadTimeout = 30 * time.Second
)

// State records the outcome of the most recent backup attempt.
type State struct {
	LastAttempt string `json:"last_attempt"`
	LastSuccess string `json:"last_success"`
	LastHash    string `json:"last_hash"`
	Generation  int    `json:"generation"`
	Error       string `json:"error"`
	KeyMismatch bool   `json:"key_mismatch"`
	// LastKeyID is the backup key id this install last pushed or restored
	// under. Until it matches the cached key, the install has no backup of
	// its own and must not quietly replace one the server holds.
	LastKeyID string `json:"last_key_id,omitempty"`
	// RestorePending is set when the server holds a backup of this machine
	// that this install has neither restored nor explicitly replaced. Quiet
	// pushes are skipped while it is set.
	RestorePending    bool   `json:"restore_pending,omitempty"`
	PendingGeneration int    `json:"pending_generation,omitempty"`
	PendingCreatedAt  string `json:"pending_created_at,omitempty"`
}

// ownsBackup reports whether this install has pushed or restored under keyID.
func (s *State) ownsBackup(keyID string) bool {
	return s.LastKeyID != "" && s.LastKeyID == keyID
}

func (s *State) clearPending() {
	s.RestorePending = false
	s.PendingGeneration = 0
	s.PendingCreatedAt = ""
}

// PendingTime returns when the unrestored backup was made, or the zero time.
func (s *State) PendingTime() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s.PendingCreatedAt)
	return t
}

// Status reads the backup state file under baseDir. It returns an error
// wrapping os.ErrNotExist when no backup has been attempted yet.
func Status(baseDir string) (*State, error) {
	data, err := os.ReadFile(filepath.Join(baseDir, stateFile))
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", stateFile, err)
	}
	return &s, nil
}

func saveState(baseDir string, s *State) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(baseDir, stateFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(baseDir, stateFile))
}

// contentHash hashes the archive entries other than the manifest, whose
// creation timestamp changes on every Pack.
func contentHash(packed []byte) (string, error) {
	gz, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return "", err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	h := sha256.New()
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
		if hdr.Name == manifestName {
			continue
		}
		fmt.Fprintf(h, "%s\x00%d\x00%o\x00", hdr.Name, hdr.Size, hdr.Mode)
		if _, err := io.Copy(h, tr); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// PushOptions tune Push.
type PushOptions struct {
	// Force uploads even when nothing changed and even while a restore is
	// pending: the user explicitly asked to replace the stored backup.
	Force bool
}

// TryPush is the quiet background push run after settings commands.
func TryPush(baseDir, accountsDir string, c *accounts.Client) error {
	return Push(baseDir, accountsDir, c, PushOptions{})
}

// refreshProjectCopies brings backups/<name>/ up to date with every
// registered project folder that still holds a tainer.yaml, so the archive
// always carries the live config. Failures are per project and ignored: one
// unreadable folder must not stop the rest being backed up.
func refreshProjectCopies(baseDir string) {
	projects, err := readRegistry(baseDir)
	if err != nil {
		return
	}
	for name, e := range projects {
		if isControlEntry(baseDir, name, e) || name == "" || name == "." || name == ".." || name != filepath.Base(name) || e.Path == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(e.Path, "tainer.yaml")); err != nil {
			continue
		}
		_ = config.BackupTo(baseDir, name, e.Path)
	}
}

// Push packs, encrypts and uploads the settings backup. It is best effort:
// not logged in, no cached key or an unsupported platform means backups are
// simply not enabled (nil, no state written). Real attempts are recorded in
// the state file; upload failures are recorded there, not returned.
//
// Until this install has pushed or restored under the current key, a quiet
// push first asks the server whether it already holds a fresh backup of this
// machine; if so it records RestorePending and uploads nothing, so the backup
// a wiped machine exists to recover is never replaced by accident.
func Push(baseDir, accountsDir string, c *accounts.Client, opt PushOptions) error {
	kc, err := LoadKeyCache(accountsDir)
	if err != nil || kc == nil {
		return nil
	}
	sess, err := accounts.Load(accountsDir)
	if err != nil || sess == nil {
		return nil
	}
	machine, err := MachineHash()
	if err != nil {
		return nil
	}

	prev, _ := Status(baseDir)
	st := State{}
	if prev != nil {
		st = *prev
	}
	record := func(e error) error {
		st.LastAttempt = time.Now().UTC().Format(time.RFC3339)
		st.Error = ""
		st.KeyMismatch = false
		if e != nil {
			st.Error = e.Error()
			var ae *accounts.APIError
			if errors.As(e, &ae) && ae.Code == "key_mismatch" {
				st.KeyMismatch = true
			}
		}
		return saveState(baseDir, &st)
	}

	refreshProjectCopies(baseDir)
	packed, _, err := Pack(baseDir)
	if err != nil {
		return record(fmt.Errorf("pack: %w", err))
	}
	hash, err := contentHash(packed)
	if err != nil {
		return record(fmt.Errorf("hash: %w", err))
	}
	owns := st.ownsBackup(kc.KeyID)
	if !opt.Force && owns && st.LastHash == hash && st.Error == "" && st.LastSuccess != "" {
		return nil
	}

	uc := *c
	hc := http.Client{}
	if c.HTTP != nil {
		hc = *c.HTTP
	}
	hc.Timeout = uploadTimeout
	uc.HTTP = &hc

	sess, err = accounts.Ensure(accountsDir, &uc)
	if err != nil {
		return record(err)
	}
	if sess == nil {
		return nil
	}

	if !opt.Force && !owns {
		list, err := uc.ListBackups(sess.AccessToken)
		if err != nil {
			return record(fmt.Errorf("check for an existing backup: %w", err))
		}
		st.clearPending()
		for _, b := range list {
			if b.Machine == machine && !b.Stale {
				st.RestorePending = true
				st.PendingGeneration = b.Generation
				if !b.CreatedAt.IsZero() {
					st.PendingCreatedAt = b.CreatedAt.UTC().Format(time.RFC3339Nano)
				}
				return record(nil)
			}
		}
	}

	blob, err := Encrypt(packed, kc.DataKey, machine, kc.KeyID)
	if err != nil {
		return record(fmt.Errorf("encrypt: %w", err))
	}
	label, _ := os.Hostname()
	gen, err := uc.UploadBackup(sess.AccessToken, machine, kc.KeyID, label, blob)
	if err != nil {
		return record(err)
	}
	st.LastHash = hash
	st.Generation = gen
	st.LastKeyID = kc.KeyID
	st.LastSuccess = time.Now().UTC().Format(time.RFC3339)
	st.clearPending()
	return record(nil)
}

// markRestored records that this install adopted the server's backup made
// under keyID, which clears any pending restore.
func markRestored(baseDir, keyID string) error {
	st := State{}
	if prev, err := Status(baseDir); err == nil {
		st = *prev
	}
	st.LastKeyID = keyID
	st.LastHash = ""
	st.clearPending()
	return saveState(baseDir, &st)
}
