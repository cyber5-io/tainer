package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cyber5-io/tainer/pkg/tainer/accounts"
	"github.com/cyber5-io/tainer/pkg/tainer/backup"
)

// withBackupKeyRoutes extends the id stub with a one-record /v1/backup-key
// store. The first PUT wins; later PUTs get 409 with the stored record.
type keyStore struct {
	rec  map[string]string
	puts int
}

func newKeyedStub(t *testing.T) (*idStub, *keyStore) {
	t.Helper()
	st := newIDStub(t, 0, "", "")
	ks := &keyStore{}
	// Rebuild with an extra route: wrap the existing handler.
	inner := st.srv.Config.Handler
	st.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/backup-key" {
			inner.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case "GET":
			if ks.rec == nil {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"error":{"code":"not_found"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(ks.rec)
		case "PUT":
			ks.puts++
			if ks.rec != nil {
				w.WriteHeader(409)
				_ = json.NewEncoder(w).Encode(ks.rec)
				return
			}
			var body map[string]string
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &body)
			ks.rec = map[string]string{"key_id": "k-1", "wrapped_key": body["wrapped_key"], "kdf_salt": body["kdf_salt"]}
			_ = json.NewEncoder(w).Encode(map[string]string{"key_id": "k-1"})
		}
	})
	return st, ks
}

func loginAs(t *testing.T, st *idStub, dir string) string {
	t.Helper()
	var out bytes.Buffer
	in := strings.NewReader(`{"email":"leni@example.com","password":"s3cret","deviceName":"m"}`)
	if code := runLogin([]string{"--json"}, in, &out, dir, st.client()); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	return out.String()
}

func unwrapRecord(t *testing.T, ks *keyStore, password string) [32]byte {
	t.Helper()
	wrapped, _ := base64.StdEncoding.DecodeString(ks.rec["wrapped_key"])
	salt, _ := base64.StdEncoding.DecodeString(ks.rec["kdf_salt"])
	dk, err := backup.UnwrapKey(wrapped, backup.DeriveKEK(password, salt))
	if err != nil {
		t.Fatalf("server record does not unwrap: %v", err)
	}
	return dk
}

func TestLoginCreatesAndCachesDataKey(t *testing.T) {
	st, ks := newKeyedStub(t)
	dir := t.TempDir()
	out := loginAs(t, st, dir)
	kc, err := backup.LoadKeyCache(dir)
	if err != nil || kc == nil {
		t.Fatalf("cache %v err %v", kc, err)
	}
	if kc.KeyID != "k-1" || kc.DataKey != unwrapRecord(t, ks, "s3cret") {
		t.Errorf("cached key does not match server record: %+v", kc)
	}
	if strings.Contains(out, "settings backup") {
		t.Errorf("unexpected output: %s", out)
	}
}

func TestSecondMachineAdoptsSameDataKey(t *testing.T) {
	st, _ := newKeyedStub(t)
	d1, d2 := t.TempDir(), t.TempDir()
	loginAs(t, st, d1)
	loginAs(t, st, d2)
	k1, _ := backup.LoadKeyCache(d1)
	k2, _ := backup.LoadKeyCache(d2)
	if k1 == nil || k2 == nil || k1.DataKey != k2.DataKey || k1.KeyID != k2.KeyID {
		t.Errorf("keys differ: %+v %+v", k1, k2)
	}
}

func TestRaceLoserAdoptsWinnersKey(t *testing.T) {
	st, ks := newKeyedStub(t)
	// Winner record appears between our GET (404) and PUT: simulate by
	// pre-seeding after the first GET via a hook on the store.
	dk, _ := backup.NewDataKey()
	salt := []byte("0123456789abcdef")
	w, _ := backup.WrapKey(dk, backup.DeriveKEK("s3cret", salt))
	winner := map[string]string{"key_id": "k-w", "wrapped_key": base64.StdEncoding.EncodeToString(w), "kdf_salt": base64.StdEncoding.EncodeToString(salt)}
	inner := st.srv.Config.Handler
	st.srv.Config.Handler = http.HandlerFunc(func(wr http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/backup-key" && r.Method == "GET" && ks.rec == nil {
			wr.WriteHeader(404)
			ks.rec = winner
			return
		}
		inner.ServeHTTP(wr, r)
	})
	dir := t.TempDir()
	loginAs(t, st, dir)
	kc, _ := backup.LoadKeyCache(dir)
	if kc == nil || kc.DataKey != dk || kc.KeyID != "k-w" {
		t.Errorf("did not adopt winner: %+v", kc)
	}
}

func TestUnwrapFailureClearsCacheAndKeepsServerRecord(t *testing.T) {
	st, ks := newKeyedStub(t)
	dir := t.TempDir()
	loginAs(t, st, dir)
	before := ks.rec["wrapped_key"]
	// Password "changed": rewrap server record under another password.
	salt := []byte("0123456789abcdef")
	dk, _ := backup.NewDataKey()
	w, _ := backup.WrapKey(dk, backup.DeriveKEK("other", salt))
	ks.rec = map[string]string{"key_id": "k-2", "wrapped_key": base64.StdEncoding.EncodeToString(w), "kdf_salt": base64.StdEncoding.EncodeToString(salt)}
	_ = before
	loginAs(t, st, dir)
	if _, err := os.Stat(filepath.Join(dir, "backup-key.json")); !os.IsNotExist(err) {
		t.Errorf("cache not cleared: %v", err)
	}
	if ks.puts != 1 {
		t.Errorf("server record overwritten/PUT again: puts=%d", ks.puts)
	}
}

func TestEstablishBackupKeyQuietOnServerError(t *testing.T) {
	st := newIDStub(t, 0, "", "") // no backup-key route: 404 then PUT 404
	dir := t.TempDir()
	out := loginAs(t, st, dir)
	if strings.Contains(out, "s3cret") {
		t.Errorf("leak: %s", out)
	}
	if kc, _ := backup.LoadKeyCache(dir); kc != nil {
		t.Errorf("cache written despite failure")
	}
	_ = accounts.Load
}
