package remote

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/lelianto/dbraft/internal/config"
)

const maxKeyringBytes = 65536

var manifestKeyIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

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

// VerifyManifestSignature authenticates a manifest against the configured
// DBRAFT_MANIFEST_KEY_FILE or DBRAFT_MANIFEST_KEYRING_FILE.
func VerifyManifestSignature(m Manifest) error {
	keys, err := loadManifestKeys()
	if err != nil {
		return err
	}
	return keys.authenticate(m)
}

func manifestKey() ([]byte, error) {
	path := config.Env("MANIFEST_KEY_FILE")
	if path == "" {
		return nil, errors.New("DBRAFT_MANIFEST_KEY_FILE required")
	}
	return readManifestKeyFile(path, "DBRAFT_MANIFEST_KEY_FILE")
}

func readManifestKeyFile(path, label string) ([]byte, error) {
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
		return nil, errors.New(label + " must reference a private regular file (use mode 0400 or 0600)")
	}
	b, err := io.ReadAll(io.LimitReader(file, maxKeyringBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxKeyringBytes {
		return nil, errors.New(label + " is too large")
	}
	if len(b) < 32 {
		return nil, errors.New("manifest key too short")
	}
	return b, nil
}

type manifestKeyring struct {
	active string
	keys   map[string][]byte
}

func loadManifestKeyring(path string) (*manifestKeyring, error) {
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
		return nil, errors.New("DBRAFT_MANIFEST_KEYRING_FILE must reference a private regular file (use mode 0400 or 0600)")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxKeyringBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxKeyringBytes {
		return nil, errors.New("manifest keyring file is too large")
	}
	var input struct {
		Active string            `json:"active"`
		Keys   map[string]string `json:"keys"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil {
		return nil, errors.New("invalid manifest keyring file")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("invalid trailing manifest keyring data")
	}
	if !manifestKeyIDPattern.MatchString(input.Active) || len(input.Keys) == 0 {
		return nil, errors.New("manifest keyring requires an active key id and at least one key")
	}
	base := filepath.Dir(path)
	ring := &manifestKeyring{active: input.Active, keys: make(map[string][]byte, len(input.Keys))}
	for id, keyPath := range input.Keys {
		if !manifestKeyIDPattern.MatchString(id) {
			return nil, errors.New("invalid manifest key id in keyring")
		}
		if keyPath == "" {
			return nil, errors.New("manifest key path required in keyring")
		}
		if !filepath.IsAbs(keyPath) {
			keyPath = filepath.Join(base, keyPath)
		}
		key, err := readManifestKeyFile(keyPath, "manifest key "+id)
		if err != nil {
			return nil, fmt.Errorf("manifest key %q: %w", id, err)
		}
		ring.keys[id] = key
	}
	if _, ok := ring.keys[input.Active]; !ok {
		return nil, errors.New("manifest keyring active key id is missing from keys")
	}
	return ring, nil
}

// manifestKeys is the active signing and verification configuration. A single
// DBRAFT_MANIFEST_KEY_FILE keeps the version 1 manifest format. A
// DBRAFT_MANIFEST_KEYRING_FILE signs version 2 manifests with a key id and can
// verify older manifests signed by any key in the ring.
type manifestKeys struct {
	ring   *manifestKeyring
	legacy []byte
}

func loadManifestKeys() (manifestKeys, error) {
	ringPath := config.Env("MANIFEST_KEYRING_FILE")
	keyPath := config.Env("MANIFEST_KEY_FILE")
	if ringPath != "" {
		if keyPath != "" {
			return manifestKeys{}, errors.New("set either DBRAFT_MANIFEST_KEYRING_FILE or DBRAFT_MANIFEST_KEY_FILE, not both")
		}
		ring, err := loadManifestKeyring(ringPath)
		if err != nil {
			return manifestKeys{}, err
		}
		return manifestKeys{ring: ring}, nil
	}
	key, err := manifestKey()
	if err != nil {
		return manifestKeys{}, err
	}
	return manifestKeys{legacy: key}, nil
}

func (k manifestKeys) prepare(m *Manifest) {
	if k.ring != nil {
		m.Version = 2
		m.KeyID = k.ring.active
		return
	}
	m.Version = 1
	m.KeyID = ""
}

func (k manifestKeys) sign(m *Manifest) error {
	k.prepare(m)
	if k.ring != nil {
		return SignManifest(m, k.ring.keys[k.ring.active])
	}
	return SignManifest(m, k.legacy)
}

func (k manifestKeys) authenticate(m Manifest) error {
	switch m.Version {
	case 1:
		if m.KeyID != "" {
			return errors.New("version 1 manifest must not carry a key id")
		}
		if k.ring != nil {
			// Version 1 manifests carry no key id. Accept them only when a key in
			// the ring authenticates them, so rotation keeps old backups readable.
			for _, key := range k.ring.keys {
				if AuthenticateManifest(m, key) == nil {
					return nil
				}
			}
			return errors.New("manifest authentication failed")
		}
		return AuthenticateManifest(m, k.legacy)
	case 2:
		if !manifestKeyIDPattern.MatchString(m.KeyID) {
			return errors.New("version 2 manifest requires a valid key id")
		}
		if k.ring == nil {
			return errors.New("manifest key id requires DBRAFT_MANIFEST_KEYRING_FILE")
		}
		key, ok := k.ring.keys[m.KeyID]
		if !ok {
			return errors.New("manifest key id is not in the keyring")
		}
		return AuthenticateManifest(m, key)
	default:
		return errors.New("unsupported manifest version")
	}
}
