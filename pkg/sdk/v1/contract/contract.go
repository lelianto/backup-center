// Package contract provides the independent backup/restore contract test suite
// that every built-in and community DBRaft adapter must pass.
package contract

import (
	"bytes"
	"context"
	"errors"
	"testing"

	sdkv1 "github.com/lelianto/dbraft/pkg/sdk/v1"
)

// RunDatabaseAdapterSuite verifies descriptor completeness, deterministic backup,
// integrity verification, clean-target restore, corruption rejection, and context cancellation.
func RunDatabaseAdapterSuite(t *testing.T, factory func() sdkv1.DatabaseAdapter) {
	t.Helper()

	t.Run("descriptor_complete", func(t *testing.T) {
		ad := factory()
		if err := ad.Descriptor().Validate(); err != nil {
			t.Fatalf("invalid descriptor: %v", err)
		}
	})

	t.Run("backup_verify_restore_roundtrip", func(t *testing.T) {
		ctx := context.Background()
		ad := factory()
		var buf bytes.Buffer
		meta, err := ad.Backup(ctx, sdkv1.BackupOptions{Mode: "full"}, &buf)
		if err != nil {
			t.Fatalf("Backup failed: %v", err)
		}
		if meta.Bytes <= 0 || len(meta.SHA256) != 64 || buf.Len() == 0 {
			t.Fatalf("invalid backup metadata: %+v", meta)
		}
		if err := ad.Verify(ctx, meta, bytes.NewReader(buf.Bytes())); err != nil {
			t.Fatalf("Verify failed: %v", err)
		}
		// Corrupted artifact must fail verification closed.
		corrupted := append([]byte(nil), buf.Bytes()...)
		corrupted[0] ^= 0xff
		if err := ad.Verify(ctx, meta, bytes.NewReader(corrupted)); err == nil {
			t.Fatal("expected Verify to fail on corrupted payload")
		}
		// Non-empty restore target must fail closed.
		if err := ad.Restore(ctx, sdkv1.RestoreOptions{TargetEmpty: false}, bytes.NewReader(buf.Bytes())); !errors.Is(err, sdkv1.ErrNonEmptyTarget) {
			t.Fatalf("expected ErrNonEmptyTarget, got %v", err)
		}
		// Empty restore target succeeds.
		if err := ad.Restore(ctx, sdkv1.RestoreOptions{TargetEmpty: true}, bytes.NewReader(buf.Bytes())); err != nil {
			t.Fatalf("Restore into empty target failed: %v", err)
		}
	})

	t.Run("context_cancellation_fails_closed", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		ad := factory()
		var buf bytes.Buffer
		if _, err := ad.Backup(ctx, sdkv1.BackupOptions{Mode: "full"}, &buf); err == nil {
			t.Fatal("expected cancelled context error on Backup")
		}
		if err := ad.Restore(ctx, sdkv1.RestoreOptions{TargetEmpty: true}, bytes.NewReader([]byte("x"))); err == nil {
			t.Fatal("expected cancelled context error on Restore")
		}
	})
}
