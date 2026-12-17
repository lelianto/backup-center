// Package sdkv1 defines the versioned public SDK contracts for DBRaft
// database and storage adapters so external contributors can build, test,
// and distribute integrations without modifying DBRaft core.
package sdkv1

import (
	"context"
	"errors"
	"io"
)

const APIVersion = "dbraft.sdk/v1"

var (
	ErrNonEmptyTarget      = errors.New("restore target must be verified empty")
	ErrEmptyArtifact       = errors.New("backup artifact is empty")
	ErrChecksumMismatch    = errors.New("artifact checksum mismatch")
	ErrUnsupportedResource = errors.New("requested resource is unsupported by this adapter")
)

type Category string

const (
	CategoryRelational  Category = "relational"
	CategoryNoSQL       Category = "nosql"
	CategoryEmbedded    Category = "embedded"
	CategoryKeyValue    Category = "key-value"
	CategoryVector      Category = "vector"
	CategorySearch      Category = "search"
	CategoryObjectStore Category = "object-storage"
	CategoryAnalytics   Category = "analytics"
	CategoryApplication Category = "application-data"
	CategoryInfraMeta   Category = "infrastructure-metadata"
)

// AdapterDescriptor declares documented capabilities, permissions, consistency,
// exclusions, and restore semantics for a database or data-service adapter.
type AdapterDescriptor struct {
	APIVersion          string   `json:"apiVersion"`
	Name                string   `json:"name"`
	Category            Category `json:"category"`
	SupportedObjects    []string `json:"supportedObjects"`
	RequiredPermissions []string `json:"requiredPermissions"`
	Consistency         string   `json:"consistency"`
	Exclusions          []string `json:"exclusions"`
	RestoreSemantics    string   `json:"restoreSemantics"`
}

func (d AdapterDescriptor) Validate() error {
	if d.APIVersion != APIVersion {
		return errors.New("adapter APIVersion must be " + APIVersion)
	}
	if d.Name == "" || d.Category == "" || len(d.SupportedObjects) == 0 ||
		len(d.RequiredPermissions) == 0 || d.Consistency == "" || d.RestoreSemantics == "" {
		return errors.New("adapter descriptor missing required capability metadata")
	}
	return nil
}

type BackupOptions struct {
	Mode              string
	IncludeResources  []string
	ExcludeResources  []string
	ProviderMetadata  bool
}

type RestoreOptions struct {
	TargetEmpty bool
	DryRun      bool
}

type BackupMetadata struct {
	Adapter              string   `json:"adapter"`
	Bytes                int64    `json:"bytes"`
	SHA256               string   `json:"sha256"`
	Format               string   `json:"format"`
	Included             []string `json:"included"`
	UnsupportedRequested []string `json:"unsupportedRequested,omitempty"`
}

// DatabaseAdapter is the versioned contract every database/data adapter implements.
type DatabaseAdapter interface {
	Descriptor() AdapterDescriptor
	Backup(ctx context.Context, opts BackupOptions, w io.Writer) (BackupMetadata, error)
	Restore(ctx context.Context, opts RestoreOptions, r io.Reader) error
	Verify(ctx context.Context, meta BackupMetadata, r io.Reader) error
}

// StorageAdapter is the versioned contract for pluggable storage backends.
type StorageAdapter interface {
	Name() string
	EncryptedOnly() bool
	SupportsObjectLock() bool
	PutEncrypted(ctx context.Context, key, sha256Hex string, r io.Reader) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}
