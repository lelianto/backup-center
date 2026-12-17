package sdkv1_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"

	sdkv1 "github.com/lelianto/dbraft/pkg/sdk/v1"
	"github.com/lelianto/dbraft/pkg/sdk/v1/contract"
)

type demoAdapter struct {
	state []byte
}

func (a *demoAdapter) Descriptor() sdkv1.AdapterDescriptor {
	return sdkv1.AdapterDescriptor{
		APIVersion:          sdkv1.APIVersion,
		Name:                "demo-kv",
		Category:            sdkv1.CategoryKeyValue,
		SupportedObjects:    []string{"keys", "ttl"},
		RequiredPermissions: []string{"READ", "WRITE"},
		Consistency:         "point-in-time snapshot",
		Exclusions:          []string{"ephemeral pubsub channels"},
		RestoreSemantics:    "empty target database only",
	}
}

func (a *demoAdapter) Backup(ctx context.Context, opts sdkv1.BackupOptions, w io.Writer) (sdkv1.BackupMetadata, error) {
	if err := ctx.Err(); err != nil {
		return sdkv1.BackupMetadata{}, err
	}
	data := []byte("demo-backup-payload")
	if _, err := w.Write(data); err != nil {
		return sdkv1.BackupMetadata{}, err
	}
	sum := sha256.Sum256(data)
	return sdkv1.BackupMetadata{
		Adapter:  "demo-kv",
		Bytes:    int64(len(data)),
		SHA256:   hex.EncodeToString(sum[:]),
		Format:   "demo-v1",
		Included: []string{"keys"},
	}, nil
}

func (a *demoAdapter) Restore(ctx context.Context, opts sdkv1.RestoreOptions, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !opts.TargetEmpty {
		return sdkv1.ErrNonEmptyTarget
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if len(b) == 0 {
		return sdkv1.ErrEmptyArtifact
	}
	a.state = bytes.Clone(b)
	return nil
}

func (a *demoAdapter) Verify(ctx context.Context, meta sdkv1.BackupMetadata, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != meta.SHA256 {
		return sdkv1.ErrChecksumMismatch
	}
	return nil
}

func TestDatabaseAdapterContractSuite(t *testing.T) {
	contract.RunDatabaseAdapterSuite(t, func() sdkv1.DatabaseAdapter {
		return &demoAdapter{}
	})
}
