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

// TryPush packs, encrypts and uploads the settings backup. It is best effort:
// not logged in, no cached key or an unsupported platform means backups are
// simply not enabled (nil, no state written). Real attempts are recorded in
// the state file; upload failures are recorded there, not returned.
func TryPush(baseDir, accountsDir string, c *accounts.Client) error {
	machine, err := MachineHash()
	if err != nil {
		return nil
	}
	kc, err := LoadKeyCache(accountsDir)
	if err != nil || kc == nil {
		return nil
	}
	sess, err := accounts.Load(accountsDir)
	if err != nil || sess == nil {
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

	packed, _, err := Pack(baseDir)
	if err != nil {
		return record(fmt.Errorf("pack: %w", err))
	}
	hash, err := contentHash(packed)
	if err != nil {
		return record(fmt.Errorf("hash: %w", err))
	}
	if prev != nil && prev.LastHash == hash && prev.Error == "" && prev.LastSuccess != "" {
		return nil
	}

	blob, err := Encrypt(packed, kc.DataKey)
	if err != nil {
		return record(fmt.Errorf("encrypt: %w", err))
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

	label, _ := os.Hostname()
	gen, err := uc.UploadBackup(sess.AccessToken, machine, kc.KeyID, label, blob)
	if err != nil {
		return record(err)
	}
	st.LastHash = hash
	st.Generation = gen
	st.LastSuccess = time.Now().UTC().Format(time.RFC3339)
	return record(nil)
}
