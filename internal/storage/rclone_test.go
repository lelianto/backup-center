package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRcloneBackend(t *testing.T) {
	for _, bin := range []string{"rclone", "age", "age-keygen"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip("missing " + bin)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dir := t.TempDir()
	t.Setenv("RCLONE_CONFIG", filepath.Join(dir, "rclone.conf"))
	t.Setenv("RCLONE_CONFIG_FIXTURE_TYPE", "local")
	backend, err := NewRcloneBackend("fixture:" + filepath.ToSlash(filepath.Join(dir, "remote")))
	if err != nil {
		t.Fatal(err)
	}
	identity := filepath.Join(dir, "identity")
	if err := exec.CommandContext(ctx, "age-keygen", "-o", identity).Run(); err != nil {
		t.Fatal(err)
	}
	recipient, err := exec.CommandContext(ctx, "age-keygen", "-y", identity).Output()
	if err != nil {
		t.Fatal(err)
	}
	encrypt := exec.CommandContext(ctx, "age", "-r", strings.TrimSpace(string(recipient)))
	encrypt.Stdin = strings.NewReader("synthetic storage fixture")
	ciphertext, err := encrypt.Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(ciphertext)
	spec := ObjectSpec{Key: "postgres/fixture.age", Bytes: int64(len(ciphertext)),
		SHA256: hex.EncodeToString(hash[:]), Encrypted: true, Encryption: "age"}
	if err := backend.PutEncrypted(ctx, spec, strings.NewReader("declared encrypted but plaintext")); !errors.Is(err, ErrUnencryptedUpload) {
		t.Fatalf("plaintext was not rejected: %v", err)
	}
	mismatch := spec
	mismatch.SHA256 = strings.Repeat("0", 64)
	if err := backend.PutEncrypted(ctx, mismatch, bytes.NewReader(ciphertext)); !errors.Is(err, ErrIntegrityMismatch) {
		t.Fatalf("mismatch was not rejected: %v", err)
	}
	if _, err := backend.Get(ctx, spec.Key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("failed upload published an object: %v", err)
	}
	if err := backend.PutEncrypted(ctx, spec, bytes.NewReader(ciphertext)); err != nil {
		t.Fatal(err)
	}
	if err := backend.PutEncrypted(ctx, spec, bytes.NewReader(ciphertext)); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("existing object was not protected: %v", err)
	}
	if _, err := backend.Get(ctx, "postgres"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("directory was returned as a file: %v", err)
	}
	if _, err := backend.Get(ctx, "../fixture.age"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("path traversal was not rejected: %v", err)
	}
	meta, err := backend.Stat(ctx, spec.Key)
	if err != nil || meta.SHA256 != spec.SHA256 || meta.Bytes != spec.Bytes || meta.StoredAt.IsZero() {
		t.Fatalf("unexpected stat: %+v, %v", meta, err)
	}
	keys, err := backend.List(ctx, "postgres/")
	if err != nil || !slices.Equal(keys, []string{spec.Key}) {
		t.Fatalf("unexpected list: %v, %v", keys, err)
	}
	object, err := backend.Get(ctx, spec.Key)
	if err != nil {
		t.Fatal(err)
	}
	defer object.Close()
	got, err := io.ReadAll(object)
	if err != nil || !bytes.Equal(got, ciphertext) {
		t.Fatalf("ciphertext changed: %v", err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := backend.Get(cancelled, spec.Key); !errors.Is(err, context.Canceled) {
		t.Fatalf("download did not respect cancellation: %v", err)
	}
	if err := backend.Delete(ctx, spec.Key); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.Get(ctx, spec.Key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted object still present: %v", err)
	}
}
