package remote

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"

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
	// Open without blocking on a FIFO, then check the opened file before reading it.
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("DBRAFT_MANIFEST_KEY_FILE must reference a private regular file (use mode 0400 or 0600)")
	}
	b, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	if len(b) < 32 {
		return nil, errors.New("manifest key too short")
	}
	return b, nil
}
