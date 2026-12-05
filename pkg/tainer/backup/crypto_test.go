package backup

import (
	"bytes"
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
	sealed, err := Encrypt(plain, dk)
	if err != nil {
		t.Fatal(err)
	}
	if sealed[0] != 0x01 {
		t.Fatalf("version byte = %#x", sealed[0])
	}
	got, err := Decrypt(sealed, dk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("round trip mismatch")
	}
}

func TestDecryptRejectsTampered(t *testing.T) {
	dk, _ := NewDataKey()
	sealed, _ := Encrypt([]byte("payload"), dk)
	sealed[len(sealed)-1] ^= 0xff
	if _, err := Decrypt(sealed, dk); err == nil {
		t.Fatal("expected error for tampered ciphertext")
	}
}

func TestDecryptRejectsUnknownVersion(t *testing.T) {
	dk, _ := NewDataKey()
	sealed, _ := Encrypt([]byte("payload"), dk)
	sealed[0] = 0x02
	_, err := Decrypt(sealed, dk)
	if err == nil || !strings.Contains(err.Error(), "2") {
		t.Fatalf("expected version error naming 2, got %v", err)
	}
}
