package backup

import (
	"crypto/rand"
	"errors"
	"fmt"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// argon2id parameters for deriving the key-encryption key (KEK) from the
// account password. Pinned: changing any of them makes existing wrapped
// data keys undecryptable.
//
//	time=3, memory=64*1024 KiB (64 MiB), threads=4, keyLen=32
const (
	argonTime    uint32 = 3
	argonMemory  uint32 = 64 * 1024
	argonThreads uint8  = 4
	argonKeyLen  uint32 = 32
)

// envelopeVersion prefixes Encrypt output.
const envelopeVersion byte = 0x01

// DeriveKEK derives a 32-byte KEK from the password and salt with argon2id.
func DeriveKEK(password string, salt []byte) [32]byte {
	var kek [32]byte
	copy(kek[:], argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen))
	return kek
}

// NewDataKey returns a fresh random 32-byte data key.
func NewDataKey() ([32]byte, error) {
	var k [32]byte
	if _, err := rand.Read(k[:]); err != nil {
		return k, fmt.Errorf("generating data key: %w", err)
	}
	return k, nil
}

// seal encrypts plain with XChaCha20-Poly1305, prefixing the random nonce.
// ad is authenticated but not encrypted.
func seal(plain []byte, key [32]byte, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key[:])
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plain)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generating nonce: %w", err)
	}
	return aead.Seal(nonce, nonce, plain, ad), nil
}

// open reverses seal.
func open(sealed []byte, key [32]byte, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key[:])
	if err != nil {
		return nil, err
	}
	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("ciphertext too short")
	}
	nonce, ct := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, ct, ad)
	if err != nil {
		return nil, errors.New("decryption failed (wrong key or corrupted data)")
	}
	return plain, nil
}

// WrapKey encrypts the data key under the KEK.
func WrapKey(dataKey [32]byte, kek [32]byte) ([]byte, error) {
	return seal(dataKey[:], kek, nil)
}

// UnwrapKey recovers the data key; fails if the KEK is wrong.
func UnwrapKey(wrapped []byte, kek [32]byte) ([32]byte, error) {
	var dk [32]byte
	plain, err := open(wrapped, kek, nil)
	if err != nil {
		return dk, err
	}
	if len(plain) != len(dk) {
		return dk, errors.New("unwrapped key has unexpected length")
	}
	copy(dk[:], plain)
	return dk, nil
}

// envelopeAD binds a backup blob to its envelope version, the machine it
// belongs to and the key id it was made under, so a blob swapped onto
// another machine or key slot fails to decrypt. The NUL separates the two
// variable fields; neither can contain one.
func envelopeAD(machine, keyID string) []byte {
	ad := make([]byte, 0, 2+len(machine)+len(keyID))
	ad = append(ad, envelopeVersion)
	ad = append(ad, machine...)
	ad = append(ad, 0)
	return append(ad, keyID...)
}

// Encrypt seals plain under the data key, prefixed with the envelope version
// and bound to machine and keyID.
func Encrypt(plain []byte, dataKey [32]byte, machine, keyID string) ([]byte, error) {
	body, err := seal(plain, dataKey, envelopeAD(machine, keyID))
	if err != nil {
		return nil, err
	}
	return append([]byte{envelopeVersion}, body...), nil
}

// Decrypt opens Encrypt output made for the same machine and keyID; unknown
// envelope versions are refused.
func Decrypt(sealed []byte, dataKey [32]byte, machine, keyID string) ([]byte, error) {
	if len(sealed) == 0 {
		return nil, errors.New("empty backup data")
	}
	if sealed[0] != envelopeVersion {
		return nil, fmt.Errorf("unsupported backup envelope version %d", sealed[0])
	}
	return open(sealed[1:], dataKey, envelopeAD(machine, keyID))
}
