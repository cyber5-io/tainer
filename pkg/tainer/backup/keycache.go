package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const keyCacheFile = "backup-key.json"

// KeyCache is the unwrapped backup data key cached on this machine so
// backups don't need the passphrase every time. It lives in the accounts
// dir, never inside the backed-up tree.
type KeyCache struct {
	KeyID   string   `json:"key_id"`
	DataKey [32]byte `json:"-"`
}

type keyCacheWire struct {
	KeyID   string `json:"key_id"`
	DataKey []byte `json:"data_key"` // base64
}

// LoadKeyCache reads the cache from dir, or (nil, nil) when absent.
func LoadKeyCache(dir string) (*KeyCache, error) {
	data, err := os.ReadFile(filepath.Join(dir, keyCacheFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var w keyCacheWire
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, fmt.Errorf("parse %s: %w", keyCacheFile, err)
	}
	if len(w.DataKey) != 32 {
		return nil, fmt.Errorf("parse %s: bad key length", keyCacheFile)
	}
	kc := &KeyCache{KeyID: w.KeyID}
	copy(kc.DataKey[:], w.DataKey)
	return kc, nil
}

// SaveKeyCache writes the cache atomically with mode 0600.
func SaveKeyCache(dir string, kc *KeyCache) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(keyCacheWire{KeyID: kc.KeyID, DataKey: kc.DataKey[:]})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, keyCacheFile+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, keyCacheFile))
}

// ClearKeyCache removes the cached data key from dir; absent is not an error.
func ClearKeyCache(dir string) error {
	if err := os.Remove(filepath.Join(dir, keyCacheFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
