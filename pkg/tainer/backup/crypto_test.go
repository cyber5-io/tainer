package backup

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
)

func TestWrapUnwrapRoundTrip(t *testing.T) {
	salt := []byte("0123456789abcdef")
	kek := DeriveKEK("hunter2", salt)
	dk, err := NewDataKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := WrapKey(dk, kek)
	if err != nil {
		t.Fatal(err)
	}
	got, err := UnwrapKey(wrapped, kek)
	if err != nil {
		t.Fatal(err)
	}
	if got != dk {
		t.Fatal("unwrapped key differs")
	}
}

func TestUnwrapWrongPasswordFails(t *testing.T) {
	salt := []byte("0123456789abcdef")
	dk, _ := NewDataKey()
	wrapped, err := WrapKey(dk, DeriveKEK("right", salt))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnwrapKey(wrapped, DeriveKEK("wrong", salt)); err == nil {
		t.Fatal("expected error for wrong password")
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	dk, _ := NewDataKey()
	plain := []byte("settings payload")
	sealed, err := Encrypt(plain, dk, "m", "k")
	if err != nil {
		t.Fatal(err)
	}
	if sealed[0] != 0x01 {
		t.Fatalf("version byte = %#x", sealed[0])
	}
	got, err := Decrypt(sealed, dk, "m", "k")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("round trip mismatch")
	}
}

func TestDecryptRejectsTampered(t *testing.T) {
	dk, _ := NewDataKey()
	sealed, _ := Encrypt([]byte("payload"), dk, "m", "k")
	sealed[len(sealed)-1] ^= 0xff
	if _, err := Decrypt(sealed, dk, "m", "k"); err == nil {
		t.Fatal("expected error for tampered ciphertext")
	}
}

func TestDecryptRejectsUnknownVersion(t *testing.T) {
	dk, _ := NewDataKey()
	sealed, _ := Encrypt([]byte("payload"), dk, "m", "k")
	sealed[0] = 0x02
	_, err := Decrypt(sealed, dk, "m", "k")
	if err == nil || !strings.Contains(err.Error(), "2") {
		t.Fatalf("expected version error naming 2, got %v", err)
	}
}

// TestDeriveKEKKnownAnswer pins the argon2id parameters: any change to them
// makes every wrapped data key on the server undecryptable. The expected
// value was cross-checked with the reference argon2 CLI
// (argon2 0123456789abcdef -id -t 3 -k 65536 -p 4 -l 32 -r).
func TestDeriveKEKKnownAnswer(t *testing.T) {
	const want = "efb51f9a76584f6dd6a4f7942a1a2f6ae5a6e4ec5142ff674dfd5d27eb45e446"
	got := DeriveKEK("correct horse battery staple", []byte("0123456789abcdef"))
	if hex.EncodeToString(got[:]) != want {
		t.Fatalf("argon2id KEK changed: got %x, want %s", got, want)
	}
}

func TestDecryptBindsMachineAndKeyID(t *testing.T) {
	dk, _ := NewDataKey()
	sealed, err := Encrypt([]byte("payload"), dk, "machine-a", "key-1")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Decrypt(sealed, dk, "machine-a", "key-1"); err != nil || string(got) != "payload" {
		t.Fatalf("round trip: %q %v", got, err)
	}
	for _, c := range []struct{ machine, keyID string }{
		{"machine-b", "key-1"},
		{"machine-a", "key-2"},
		{"machine-ak", "ey-1"},
	} {
		if _, err := Decrypt(sealed, dk, c.machine, c.keyID); err == nil {
			t.Errorf("decrypted with machine %q key id %q", c.machine, c.keyID)
		}
	}
}
