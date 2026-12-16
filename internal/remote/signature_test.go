package remote

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestManifestAuthentication(t *testing.T) {
	k := bytes.Repeat([]byte{42}, 32)
	m := Manifest{Version: 1, Path: "drive:one.age", Bytes: 42}
	if e := SignManifest(&m, k); e != nil {
		t.Fatal(e)
	}
	if e := AuthenticateManifest(m, k); e != nil {
		t.Fatal(e)
	}
	m.Bytes++
	if e := AuthenticateManifest(m, k); e == nil {
		t.Fatal("tampering accepted")
	}
}

func TestManifestKeyPermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "key")
	link := filepath.Join(dir, "current-key")
	key := bytes.Repeat([]byte{42}, 32)
	if err := os.WriteFile(path, key, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{path, link} {
		t.Setenv("DBRAFT_MANIFEST_KEY_FILE", target)
		got, err := manifestKey()
		if err != nil || !bytes.Equal(got, key) {
			t.Fatalf("could not read private key through %s: %v", filepath.Base(target), err)
		}
	}
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{path, link, dir, fifo} {
		t.Setenv("DBRAFT_MANIFEST_KEY_FILE", target)
		got, err := manifestKey()
		if got != nil || err == nil || !strings.Contains(err.Error(), "private regular file") {
			t.Fatalf("expected key path %s to be rejected, got %v", filepath.Base(target), err)
		}
	}
}

func TestManifestKeyringRotation(t *testing.T) {
	dir := t.TempDir()
	writeKey := func(name string, fill byte) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, bytes.Repeat([]byte{fill}, 32), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeKey("a.key", 1)
	writeKey("b.key", 2)
	ringPath := filepath.Join(dir, "keyring.json")
	writeRing := func(active string) {
		data, err := json.Marshal(map[string]any{
			"active": active,
			"keys":   map[string]string{"k1": "a.key", "k2": "b.key"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ringPath, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DBRAFT_MANIFEST_KEY_FILE", "")
	t.Setenv("DBRAFT_MANIFEST_KEYRING_FILE", ringPath)
	writeRing("k2")
	keys, err := loadManifestKeys()
	if err != nil {
		t.Fatal(err)
	}
	m := Manifest{Path: "drive:one.age", Bytes: 42, SHA256: strings.Repeat("a", 64), VerifiedAt: time.Now().UTC()}
	if err := keys.sign(&m); err != nil {
		t.Fatal(err)
	}
	if m.Version != 2 || m.KeyID != "k2" {
		t.Fatalf("signed manifest version=%d keyID=%q", m.Version, m.KeyID)
	}
	if !validArchiveManifest(m) || keys.authenticate(m) != nil {
		t.Fatal("signed keyed manifest did not verify")
	}

	// Rotating the active key must not break verification of older backups.
	writeRing("k1")
	rotated, err := loadManifestKeys()
	if err != nil {
		t.Fatal(err)
	}
	if err := rotated.authenticate(m); err != nil {
		t.Fatalf("manifest signed with retired key id failed after rotation: %v", err)
	}
	next := m
	if err := rotated.sign(&next); err != nil {
		t.Fatal(err)
	}
	if next.KeyID != "k1" || rotated.authenticate(next) != nil {
		t.Fatalf("new manifest after rotation: keyID=%q err=%v", next.KeyID, rotated.authenticate(next))
	}

	tampered := next
	tampered.Bytes++
	if rotated.authenticate(tampered) == nil {
		t.Fatal("tampered keyed manifest accepted")
	}
	unknown := m
	unknown.KeyID = "unknown"
	if rotated.authenticate(unknown) == nil {
		t.Fatal("unknown key id accepted")
	}

	// A version 1 manifest signed by a key in the ring stays verifiable.
	legacy := Manifest{Version: 1, Path: "drive:old.age", Bytes: 7}
	if err := SignManifest(&legacy, bytes.Repeat([]byte{1}, 32)); err != nil {
		t.Fatal(err)
	}
	if err := rotated.authenticate(legacy); err != nil {
		t.Fatalf("legacy manifest failed with keyring: %v", err)
	}
	keyedLegacy := legacy
	keyedLegacy.KeyID = "k1"
	if validArchiveManifest(keyedLegacy) {
		t.Fatal("version 1 manifest with a key id was accepted")
	}
	if rotated.authenticate(keyedLegacy) == nil {
		t.Fatal("authenticate accepted version 1 manifest with a key id")
	}
	v2NoKey := Manifest{Version: 2, Path: "drive:old.age", Bytes: 7}
	if err := SignManifest(&v2NoKey, bytes.Repeat([]byte{1}, 32)); err != nil {
		t.Fatal(err)
	}
	if rotated.authenticate(v2NoKey) == nil {
		t.Fatal("authenticate accepted version 2 manifest without a key id")
	}
	badVersion := legacy
	badVersion.Version = 3
	if err := SignManifest(&badVersion, bytes.Repeat([]byte{1}, 32)); err != nil {
		t.Fatal(err)
	}
	if rotated.authenticate(badVersion) == nil {
		t.Fatal("authenticate accepted unsupported manifest version")
	}

	if err := os.Chmod(ringPath, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadManifestKeys(); err == nil || !strings.Contains(err.Error(), "private regular file") {
		t.Fatalf("public keyring was not rejected: %v", err)
	}
}

func TestManifestKeyringValidation(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "k.key")
	if err := os.WriteFile(key, bytes.Repeat([]byte{9}, 32), 0600); err != nil {
		t.Fatal(err)
	}
	ring := filepath.Join(dir, "ring.json")
	write := func(value string) {
		if err := os.WriteFile(ring, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DBRAFT_MANIFEST_KEY_FILE", key)
	t.Setenv("DBRAFT_MANIFEST_KEYRING_FILE", ring)
	write(`{"active":"k1","keys":{"k1":"k.key"}}`)
	if _, err := loadManifestKeys(); err == nil || !strings.Contains(err.Error(), "not both") {
		t.Fatalf("both manifest key settings were accepted: %v", err)
	}
	t.Setenv("DBRAFT_MANIFEST_KEY_FILE", "")
	write(`{"active":"missing","keys":{"k1":"k.key"}}`)
	if _, err := loadManifestKeys(); err == nil || !strings.Contains(err.Error(), "active key id") {
		t.Fatalf("missing active key was accepted: %v", err)
	}
	write(`{"active":"k1","keys":{"k1":"k.key"},"extra":true}`)
	if _, err := loadManifestKeys(); err == nil {
		t.Fatal("unknown keyring field was accepted")
	}
	write(`{"active":"k1","keys":{"k1":"k.key"}}`)
	keys, err := loadManifestKeys()
	if err != nil {
		t.Fatal(err)
	}
	keyed := Manifest{Version: 2, KeyID: "k1", Path: "drive:one.age", Bytes: 1}
	if keys.authenticate(keyed) == nil {
		t.Fatal("unsigned keyed manifest accepted")
	}

	// A keyed manifest cannot be verified with only the legacy key file.
	t.Setenv("DBRAFT_MANIFEST_KEYRING_FILE", "")
	t.Setenv("DBRAFT_MANIFEST_KEY_FILE", key)
	legacyKeys, err := loadManifestKeys()
	if err != nil {
		t.Fatal(err)
	}
	if legacyKeys.authenticate(keyed) == nil {
		t.Fatal("keyed manifest accepted without keyring")
	}
	m := Manifest{Path: "drive:one.age", Bytes: 2}
	if err := legacyKeys.sign(&m); err != nil {
		t.Fatal(err)
	}
	if m.Version != 1 || m.KeyID != "" || legacyKeys.authenticate(m) != nil {
		t.Fatalf("legacy key file changed the manifest format: %+v err=%v", m, legacyKeys.authenticate(m))
	}
}
