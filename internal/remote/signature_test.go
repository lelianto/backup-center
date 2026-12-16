package remote

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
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
