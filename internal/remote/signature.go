package remote

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"

	"github.com/lelianto/dbraft/internal/config"
)

func manifestMAC(m Manifest, key []byte) (string, error) {
	if len(key) < 32 {
		return "", errors.New("manifest key must contain at least 32 bytes")
	}
	m.Signature = ""
	b, e := json.Marshal(m)
	if e != nil {
		return "", e
	}
	h := hmac.New(sha256.New, key)
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil)), nil
}
func SignManifest(m *Manifest, key []byte) error {
	sig, e := manifestMAC(*m, key)
	if e == nil {
		m.Signature = sig
	}
	return e
}
func AuthenticateManifest(m Manifest, key []byte) error {
	expected, e := manifestMAC(m, key)
	if e != nil {
		return e
	}
	if !hmac.Equal([]byte(expected), []byte(m.Signature)) {
		return errors.New("manifest authentication failed")
	}
	return nil
}
func manifestKey() ([]byte, error) {
	path := config.Env("MANIFEST_KEY_FILE")
	if path == "" {
		return nil, errors.New("DBRAFT_MANIFEST_KEY_FILE required")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	if len(b) < 32 {
		return nil, errors.New("manifest key too short")
	}
	return b, nil
}
