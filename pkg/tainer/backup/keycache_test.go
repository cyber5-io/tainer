package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKeyCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	kc := &KeyCache{KeyID: "k1"}
	for i := range kc.DataKey {
		kc.DataKey[i] = byte(i)
	}
	if err := SaveKeyCache(dir, kc); err != nil {
		t.Fatal(err)
	}
	got, err := LoadKeyCache(dir)
	if err != nil || got == nil || got.KeyID != "k1" || got.DataKey != kc.DataKey {
		t.Fatalf("got %#v %v", got, err)
	}
	fi, err := os.Stat(filepath.Join(dir, "backup-key.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", fi, err)
	}
}

func TestKeyCacheAbsent(t *testing.T) {
	got, err := LoadKeyCache(t.TempDir())
	if got != nil || err != nil {
		t.Fatalf("got %#v %v", got, err)
	}
}
