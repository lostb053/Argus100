package services

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
)

// keysInfo ties the derived key and the ciphertext to this one purpose.
const keysInfo = "argus-agent keys v1"

// ErrNotShared means key sharing is switched off.
var ErrNotShared = errors.New("key sharing is off")

// SealedKeys is the body of GET /v1/keys: a JSON object of service ID to API
// key, and "ssh:" with a terminal's ID to SSH private key, encrypted with AES-256-GCM. The key comes from the pairing secret and
// Salt by HKDF-SHA256. The secret itself is only ever in the pairing code, so
// neither the bearer token nor a recording of the traffic opens this.
type SealedKeys struct {
	Version int    `json:"v"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

// SharedKeys returns the shared API keys and the private keys of logins,
// encrypted for paired apps.
func (s *Store) SharedKeys(logins []Login) (*SealedKeys, error) {
	d := s.snapshot()
	if !d.ShareKeys {
		return nil, ErrNotShared
	}
	keys := loginKeys(logins)
	for _, v := range d.Services {
		if UsableKey(v.APIKey) && !v.KeepKey {
			keys[v.ID] = v.APIKey
		}
	}
	plain, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	return sealKeys(d.Secret, plain)
}

func sealKeys(secret, plain []byte) (*SealedKeys, error) {
	out := &SealedKeys{Version: 1, Salt: make([]byte, 16), Nonce: make([]byte, 12)}
	_, _ = rand.Read(out.Salt)
	_, _ = rand.Read(out.Nonce)
	gcm, err := keysCipher(secret, out.Salt)
	if err != nil {
		return nil, err
	}
	out.Data = gcm.Seal(nil, out.Nonce, plain, []byte(keysInfo))
	return out, nil
}

func keysCipher(secret, salt []byte) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, secret, salt, keysInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
