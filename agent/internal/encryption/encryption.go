// Package encryption encrypts with a password, in the format the Argus app uses
// for its backups: AES-256-GCM, with a key from PBKDF2-SHA256.
package encryption

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

const (
	iterations    = 600_000
	maxIterations = 5_000_000
	saltBytes     = 16
	nonceBytes    = 12
)

var (
	// ErrPassword means it does not open with this password.
	ErrPassword = errors.New("wrong password, or the file is damaged")
	errDamaged  = errors.New("the backup is damaged")
)

// Box is encrypted data as it is in the file.
type Box struct {
	Iterations int    `json:"iterations"`
	Salt       []byte `json:"salt"`
	IV         []byte `json:"iv"`
	Data       []byte `json:"data"`
}

// Seal encrypts plain.
func Seal(plain []byte, password string) (Box, error) {
	b := Box{Iterations: iterations, Salt: make([]byte, saltBytes), IV: make([]byte, nonceBytes)}
	_, _ = rand.Read(b.Salt) // never fails
	_, _ = rand.Read(b.IV)
	gcm, err := b.cipher(password)
	if err != nil {
		return Box{}, err
	}
	b.Data = gcm.Seal(nil, b.IV, plain, nil)
	return b, nil
}

// Open decrypts b.
func (b Box) Open(password string) ([]byte, error) {
	if b.Iterations < 1 || b.Iterations > maxIterations || len(b.IV) != nonceBytes {
		return nil, errDamaged
	}
	gcm, err := b.cipher(password)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, b.IV, b.Data, nil)
	if err != nil {
		return nil, ErrPassword
	}
	return plain, nil
}

func (b Box) cipher(password string) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, b.Salt, b.Iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
