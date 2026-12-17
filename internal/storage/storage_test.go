package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
)

func TestLocalBackendEncryptedOnlyAndNoOverwrite(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	backend, err := NewLocalBackend(dir)
	if err != nil {
		t.Fatalf("new local backend: %v", err)
	}

	payload := []byte("age-encryption.org/v1\nciphertext-bytes")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	// Fail closed: plaintext artifact must be rejected.
	err = backend.PutEncrypted(ctx, ObjectSpec{
		Key:       "backup-1.age",
		SHA256:    hexSum,
		Bytes:     int64(len(payload)),
		Encrypted: false,
	}, bytes.NewReader(payload))
	if !errors.Is(err, ErrUnencryptedUpload) {
		t.Fatalf("expected ErrUnencryptedUpload, got %v", err)
	}

	// Fail closed: path traversal key must be rejected.
	err = backend.PutEncrypted(ctx, ObjectSpec{
		Key:        "../escape.age",
		SHA256:     hexSum,
		Bytes:      int64(len(payload)),
		Encrypted:  true,
		Encryption: "age",
	}, bytes.NewReader(payload))
	if err == nil {
		t.Fatal("expected invalid key rejection")
	}

	// Fail closed: checksum mismatch must leave no published object.
	err = backend.PutEncrypted(ctx, ObjectSpec{
		Key:        "badsum.age",
		SHA256:     "0000000000000000000000000000000000000000000000000000000000000000",
		Bytes:      int64(len(payload)),
		Encrypted:  true,
		Encryption: "age",
	}, bytes.NewReader(payload))
	if !errors.Is(err, ErrIntegrityMismatch) {
		t.Fatalf("expected ErrIntegrityMismatch, got %v", err)
	}

	// Valid encrypted upload succeeds.
	spec := ObjectSpec{
		Key:        "pg-20261216.age",
		SHA256:     hexSum,
		Bytes:      int64(len(payload)),
		Encrypted:  true,
		Encryption: "age",
	}
	if err := backend.PutEncrypted(ctx, spec, bytes.NewReader(payload)); err != nil {
		t.Fatalf("PutEncrypted failed: %v", err)
	}

	// Overwrite must fail closed.
	if err := backend.PutEncrypted(ctx, spec, bytes.NewReader(payload)); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists on overwrite, got %v", err)
	}

	// Stat, List, Get verify stored data.
	meta, err := backend.Stat(ctx, spec.Key)
	if err != nil || meta.Bytes != int64(len(payload)) || meta.SHA256 != hexSum {
		t.Fatalf("unexpected stat: %+v, err=%v", meta, err)
	}
	keys, err := backend.List(ctx, "")
	if err != nil || len(keys) != 1 || keys[0] != spec.Key {
		t.Fatalf("unexpected list: %v, err=%v", keys, err)
	}
	rc, err := backend.Get(ctx, spec.Key)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(got, payload) {
		t.Fatal("payload mismatch")
	}

	// Context cancellation fails closed.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := backend.PutEncrypted(cctx, ObjectSpec{
		Key:        "cancelled.age",
		SHA256:     hexSum,
		Bytes:      int64(len(payload)),
		Encrypted:  true,
		Encryption: "age",
	}, bytes.NewReader(payload)); err == nil {
		t.Fatal("expected cancelled context error")
	}
}

func TestMemoryBackendLifecycle(t *testing.T) {
	ctx := context.Background()
	mem := NewMemoryBackend("memory-test")
	data := []byte("encrypted-data")
	sum := sha256.Sum256(data)
	spec := ObjectSpec{
		Key:        "a/b.age",
		SHA256:     hex.EncodeToString(sum[:]),
		Bytes:      int64(len(data)),
		Encrypted:  true,
		Encryption: "age",
	}
	if err := mem.PutEncrypted(ctx, spec, bytes.NewReader(data)); err != nil {
		t.Fatalf("put failed: %v", err)
	}
	if err := mem.PutEncrypted(ctx, spec, bytes.NewReader(data)); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}
	if err := mem.Delete(ctx, spec.Key); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	if _, err := mem.Stat(ctx, spec.Key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}
