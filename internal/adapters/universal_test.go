package adapters

import (
	"bytes"
	"context"
	"slices"
	"testing"

	sdkv1 "github.com/lelianto/dbraft/pkg/sdk/v1"
	"github.com/lelianto/dbraft/pkg/sdk/v1/contract"
)

func TestUniversalAdapterRegistryCoverageAndContracts(t *testing.T) {
	reg := DefaultRegistry()
	expected := []string{
		// Relational
		"postgresql", "mysql", "mariadb", "sqlserver",
		// NoSQL
		"mongodb", "dynamodb", "firestore",
		// Embedded
		"sqlite", "duckdb", "turso",
		// Key-value
		"redis", "valkey",
		// Vector
		"qdrant", "milvus", "weaviate",
		// Search
		"elasticsearch", "opensearch",
		// Object storage
		"s3", "r2", "minio", "gcs",
		// Analytics
		"bigquery", "snowflake", "clickhouse",
		// Application data
		"supabase-auth", "firebase-auth",
		// Infrastructure metadata
		"cloud-infra-metadata",
	}

	for _, name := range expected {
		t.Run(name, func(t *testing.T) {
			factory, ok := reg.Lookup(name)
			if !ok {
				t.Fatalf("expected universal adapter %q to be registered", name)
			}
			contract.RunDatabaseAdapterSuite(t, factory)

			// Verify unsupported resources are explicitly reported.
			ad := factory()
			var buf bytes.Buffer
			meta, err := ad.Backup(context.Background(), sdkv1.BackupOptions{
				Mode:             "selective",
				IncludeResources: []string{"__unsupported_resource_xyz__"},
			}, &buf)
			if err != nil {
				t.Fatalf("backup with unsupported resource returned unexpected error: %v", err)
			}
			if !slices.Contains(meta.UnsupportedRequested, "__unsupported_resource_xyz__") {
				t.Fatalf("adapter %s did not explicitly report unsupported resource: %+v", name, meta)
			}
		})
	}
}
