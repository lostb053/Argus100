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

// These tie the derived key and the ciphertext to this one purpose.
const (
	keysInfo = "argus-agent keys v1"
	logInfo  = "argus-agent log v1"
)

// ErrNoPhone means that there is no secret to encrypt with.
var ErrNoPhone = errors.New("only a paired phone can read keys and logs")

// ErrNotShared means key sharing is switched off.
var ErrNotShared = errors.New("key sharing is off")

// SealedKeys is the body of GET /v1/keys: a JSON object of service ID to API
// key, encrypted with AES-256-GCM. The key comes from the phone's secret and
// Salt by HKDF-SHA256. That secret is only ever sent when it is paired, so
// neither the bearer token nor a recording of the traffic opens this.
type SealedKeys struct {
	Version int    `json:"v"`
	Salt    []byte `json:"salt"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

// SharedKeys returns the shared API keys, encrypted for the phone with that
// secret. The SSH keys that the agent logs in with stay here: a phone has its
// own, see package doors.
func (s *Store) SharedKeys(secret []byte) (*SealedKeys, error) {
	d := s.snapshot()
	if !d.ShareKeys {
		return nil, ErrNotShared
	}
	keys := map[string]string{}
	for _, v := range d.Services {
		if UsableKey(v.APIKey) && !v.KeepKey {
			keys[v.ID] = v.APIKey
		}
	}
	plain, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	return seal(secret, plain, keysInfo)
}

// SealLog encrypts a log for paired apps, the same way as keys but with a key of
// its own. It may say anything.
func SealLog(secret []byte, text string) (*SealedKeys, error) {
	return seal(secret, []byte(text), logInfo)
}

func seal(secret, plain []byte, info string) (*SealedKeys, error) {
	if len(secret) == 0 {
		return nil, ErrNoPhone
	}
	out := &SealedKeys{Version: 1, Salt: make([]byte, 16), Nonce: make([]byte, 12)}
	_, _ = rand.Read(out.Salt)
	_, _ = rand.Read(out.Nonce)
	gcm, err := sealCipher(secret, out.Salt, info)
	if err != nil {
		return nil, err
	}
	out.Data = gcm.Seal(nil, out.Nonce, plain, []byte(info))
	return out, nil
}

func sealCipher(secret, salt []byte, info string) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, secret, salt, info, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
