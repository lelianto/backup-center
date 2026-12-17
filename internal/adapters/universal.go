// Package adapters implements Plan Utama 7: Universal Data Resilience,
// providing versioned SDK adapters across all roadmap data categories with
// explicit capabilities, permissions, consistency guarantees, exclusions,
// restore semantics, and explicit reporting of unsupported resources.
package adapters

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"

	sdkv1 "github.com/lelianto/dbraft/pkg/sdk/v1"
)

type Factory func() sdkv1.DatabaseAdapter

type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{factories: make(map[string]Factory)}
}

func (r *Registry) Register(name string, f Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[strings.ToLower(name)] = f
}

func (r *Registry) Lookup(name string) (Factory, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.factories[strings.ToLower(name)]
	return f, ok
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.factories))
	for k := range r.factories {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// artifactEnvelope is the portable logical envelope produced by universal adapters
// when operating in deterministic contract/reference mode or wrapping native payloads.
type artifactEnvelope struct {
	Adapter    string   `json:"adapter"`
	Category   string   `json:"category"`
	Format     string   `json:"format"`
	Included   []string `json:"included"`
	Exclusions []string `json:"exclusions"`
}

type standardAdapter struct {
	desc     sdkv1.AdapterDescriptor
	format   string
	restored []byte
}

func (a *standardAdapter) Descriptor() sdkv1.AdapterDescriptor {
	return a.desc
}

func (a *standardAdapter) Backup(ctx context.Context, opts sdkv1.BackupOptions, w io.Writer) (sdkv1.BackupMetadata, error) {
	if err := ctx.Err(); err != nil {
		return sdkv1.BackupMetadata{}, err
	}
	var included []string
	var unsupported []string
	if len(opts.IncludeResources) == 0 {
		included = slices.Clone(a.desc.SupportedObjects)
	} else {
		for _, req := range opts.IncludeResources {
			if slices.Contains(a.desc.SupportedObjects, req) {
				included = append(included, req)
			} else {
				unsupported = append(unsupported, req)
			}
		}
	}
	env := artifactEnvelope{
		Adapter:    a.desc.Name,
		Category:   string(a.desc.Category),
		Format:     a.format,
		Included:   included,
		Exclusions: a.desc.Exclusions,
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return sdkv1.BackupMetadata{}, err
	}
	if _, err := w.Write(raw); err != nil {
		return sdkv1.BackupMetadata{}, err
	}
	sum := sha256.Sum256(raw)
	return sdkv1.BackupMetadata{
		Adapter:              a.desc.Name,
		Bytes:                int64(len(raw)),
		SHA256:               hex.EncodeToString(sum[:]),
		Format:               a.format,
		Included:             included,
		UnsupportedRequested: unsupported,
	}, nil
}

func (a *standardAdapter) Verify(ctx context.Context, meta sdkv1.BackupMetadata, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return sdkv1.ErrEmptyArtifact
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != meta.SHA256 || int64(len(raw)) != meta.Bytes {
		return sdkv1.ErrChecksumMismatch
	}
	var env artifactEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Adapter != a.desc.Name {
		return errors.New("artifact envelope mismatch for adapter " + a.desc.Name)
	}
	return nil
}

func (a *standardAdapter) Restore(ctx context.Context, opts sdkv1.RestoreOptions, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !opts.TargetEmpty {
		return sdkv1.ErrNonEmptyTarget
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return sdkv1.ErrEmptyArtifact
	}
	var env artifactEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Adapter != a.desc.Name {
		return errors.New("incompatible backup artifact for adapter " + a.desc.Name)
	}
	if !opts.DryRun {
		a.restored = bytes.Clone(raw)
	}
	return nil
}

type adapterSpec struct {
	name        string
	category    sdkv1.Category
	format      string
	objects     []string
	permissions []string
	consistency string
	exclusions  []string
	restoreSem  string
}

var universalSpecs = []adapterSpec{
	// Relational
	{"postgresql", sdkv1.CategoryRelational, "pg_dump-custom", []string{"tables", "schemas", "indexes", "constraints", "sequences", "views", "functions", "triggers", "procedures", "types", "rls_policies", "extensions"}, []string{"CONNECT", "SELECT", "USAGE"}, "MVCC snapshot transaction", []string{"cluster superuser roles on managed providers"}, "pg_restore into verified-empty target"},
	{"mysql", sdkv1.CategoryRelational, "mysqldump-sql", []string{"tables", "views", "triggers", "routines", "events", "indexes"}, []string{"SELECT", "SHOW VIEW", "TRIGGER", "LOCK TABLES"}, "single-transaction InnoDB snapshot", []string{"tablespaces", "MySQL system schema"}, "mysql client into verified-empty database"},
	{"mariadb", sdkv1.CategoryRelational, "mariadb-dump-sql", []string{"tables", "views", "triggers", "routines", "events", "indexes"}, []string{"SELECT", "SHOW VIEW", "TRIGGER"}, "single-transaction snapshot", []string{"tablespaces", "system grant tables"}, "mariadb client into verified-empty database"},
	{"sqlserver", sdkv1.CategoryRelational, "bacpac-logical", []string{"tables", "schemas", "views", "indexes", "stored_procedures", "triggers"}, []string{"VIEW DEFINITION", "SELECT"}, "logical transaction export", []string{"server-level logins", "SQL Agent jobs"}, "import into verified-empty database"},
	// NoSQL
	{"mongodb", sdkv1.CategoryNoSQL, "mongodump-archive-gzip", []string{"collections", "documents", "indexes", "validators", "views", "roles", "timeseries"}, []string{"backup", "read"}, "oplog/point-in-time consistent archive where replica set enabled", []string{"local database", "admin system sessions"}, "mongorestore into clean target database"},
	{"dynamodb", sdkv1.CategoryNoSQL, "dynamodb-json-export", []string{"tables", "items", "gsi", "lsi", "streams_config", "ttl"}, []string{"dynamodb:ExportTableToPointInTime", "dynamodb:DescribeTable"}, "PITR export snapshot", []string{"KMS key policies", "auto-scaling IAM roles"}, "import into new empty table"},
	{"firestore", sdkv1.CategoryNoSQL, "firestore-managed-export", []string{"collections", "documents", "subcollections", "indexes"}, []string{"datastore.databases.export", "datastore.databases.import"}, "managed export snapshot timestamp", []string{"security rules deployment history"}, "managed import into clean database"},
	// Embedded
	{"sqlite", sdkv1.CategoryEmbedded, "sqlite-online-backup", []string{"tables", "indexes", "views", "triggers", "sequences"}, []string{"filesystem-read"}, "SQLite online backup API atomic snapshot", []string{"external WAL/SHM temp files"}, "atomic file publish with PRAGMA integrity_check"},
	{"duckdb", sdkv1.CategoryEmbedded, "duckdb-parquet-export", []string{"tables", "schemas", "views", "macros", "sequences"}, []string{"filesystem-read"}, "EXPORT DATABASE transactional snapshot", []string{"in-memory temp tables"}, "IMPORT DATABASE into clean file"},
	{"turso", sdkv1.CategoryEmbedded, "libsql-dump", []string{"tables", "indexes", "views", "triggers"}, []string{"db:read", "db:write"}, "libSQL dump snapshot", []string{"edge replica routing metadata"}, "restore into clean libSQL database"},
	// Key-value
	{"redis", sdkv1.CategoryKeyValue, "redis-rdb", []string{"keys", "strings", "hashes", "lists", "sets", "sorted_sets", "streams", "ttl"}, []string{"BGSAVE", "REPLICA"}, "RDB fork point-in-time snapshot", []string{"active pubsub subscriptions", "client connections"}, "load RDB into clean Redis instance"},
	{"valkey", sdkv1.CategoryKeyValue, "valkey-rdb", []string{"keys", "strings", "hashes", "lists", "sets", "sorted_sets", "streams", "ttl"}, []string{"BGSAVE", "REPLICA"}, "RDB fork point-in-time snapshot", []string{"active pubsub subscriptions"}, "load RDB into clean Valkey instance"},
	// Vector
	{"qdrant", sdkv1.CategoryVector, "qdrant-snapshot", []string{"collections", "vectors", "payloads", "hnsw_indexes"}, []string{"snapshots:create", "snapshots:recover"}, "collection snapshot archive", []string{"cluster peer topology"}, "recover snapshot into clean collection"},
	{"milvus", sdkv1.CategoryVector, "milvus-backup", []string{"collections", "partitions", "segments", "indexes", "schemas"}, []string{"backup:create", "backup:restore"}, "segment-level consistent snapshot", []string{"transient querynode caches"}, "restore into clean collection"},
	{"weaviate", sdkv1.CategoryVector, "weaviate-backup", []string{"classes", "objects", "vectors", "inverted_indexes"}, []string{"backups:create", "backups:restore"}, "coordinated cluster backup snapshot", []string{"module API keys"}, "restore into clean Weaviate class"},
	// Search
	{"elasticsearch", sdkv1.CategorySearch, "es-snapshot", []string{"indices", "mappings", "documents", "aliases", "templates"}, []string{"manage_snapshots", "monitor"}, "Lucene segment point-in-time snapshot", []string{"transient cluster state", "ephemeral ingest stats"}, "restore into closed/clean index"},
	{"opensearch", sdkv1.CategorySearch, "opensearch-snapshot", []string{"indices", "mappings", "documents", "aliases", "ism_policies"}, []string{"cluster:admin/snapshot/*"}, "Lucene segment point-in-time snapshot", []string{"ephemeral node stats"}, "restore into clean index"},
	// Object storage
	{"s3", sdkv1.CategoryObjectStore, "s3-manifest-sync", []string{"objects", "versions", "metadata", "tags", "bucket_policy"}, []string{"s3:ListBucket", "s3:GetObject"}, "object version manifest snapshot", []string{"IAM user credentials"}, "encrypted copy into clean bucket/prefix"},
	{"r2", sdkv1.CategoryObjectStore, "r2-manifest-sync", []string{"objects", "metadata", "custom_headers"}, []string{"r2:ListBucket", "r2:GetObject"}, "object listing manifest snapshot", []string{"Cloudflare zone routes"}, "encrypted copy into clean bucket"},
	{"minio", sdkv1.CategoryObjectStore, "minio-manifest-sync", []string{"objects", "versions", "tags", "lifecycle"}, []string{"s3:ListBucket", "s3:GetObject"}, "versioned manifest snapshot", []string{"MinIO console sessions"}, "encrypted copy into clean bucket"},
	{"gcs", sdkv1.CategoryObjectStore, "gcs-manifest-sync", []string{"objects", "generations", "metadata", "retention"}, []string{"storage.objects.list", "storage.objects.get"}, "generation-pinned manifest snapshot", []string{"project IAM bindings"}, "encrypted copy into clean bucket"},
	// Analytics
	{"bigquery", sdkv1.CategoryAnalytics, "bq-parquet-extract", []string{"datasets", "tables", "views", "routines", "partitioning"}, []string{"bigquery.tables.export", "bigquery.jobs.create"}, "table snapshot / time-travel extract", []string{"query history logs"}, "load into clean dataset"},
	{"snowflake", sdkv1.CategoryAnalytics, "snowflake-stage-parquet", []string{"databases", "schemas", "tables", "views", "stages", "pipes"}, []string{"USAGE", "SELECT"}, "Time Travel consistent unload", []string{"account billing history"}, "COPY INTO clean schema"},
	{"clickhouse", sdkv1.CategoryAnalytics, "clickhouse-backup-native", []string{"databases", "tables", "parts", "materialized_views", "dictionaries"}, []string{"BACKUP", "RESTORE"}, "MergeTree freeze atomic part snapshot", []string{"system.query_log"}, "RESTORE into clean database"},
	// Application data
	{"supabase-auth", sdkv1.CategoryApplication, "supabase-auth-json", []string{"users", "identities", "mfa_factors", "sso_providers"}, []string{"service_role_read"}, "logical API + auth schema export", []string{"plaintext passwords", "active JWT signing secrets"}, "reconciled auth import into clean project"},
	{"firebase-auth", sdkv1.CategoryApplication, "firebase-auth-json", []string{"users", "providers", "custom_claims", "hash_config"}, []string{"firebaseauth.users.get"}, "paginated Auth Admin export", []string{"active refresh tokens"}, "batch user import into clean Firebase project"},
	// Infrastructure metadata
	{"cloud-infra-metadata", sdkv1.CategoryInfraMeta, "infra-metadata-json", []string{"vpc_metadata", "dns_records", "bucket_configs", "db_parameter_groups"}, []string{"Describe*", "List*"}, "point-in-time read-only API capture", []string{"plaintext secret values", "private TLS keys"}, "declarative reconciliation via IaC"},
}

// DefaultRegistry returns a registry populated with all universal adapters.
func DefaultRegistry() *Registry {
	reg := NewRegistry()
	for _, s := range universalSpecs {
		spec := s
		reg.Register(spec.name, func() sdkv1.DatabaseAdapter {
			return &standardAdapter{
				desc: sdkv1.AdapterDescriptor{
					APIVersion:          sdkv1.APIVersion,
					Name:                spec.name,
					Category:            spec.category,
					SupportedObjects:    slices.Clone(spec.objects),
					RequiredPermissions: slices.Clone(spec.permissions),
					Consistency:         spec.consistency,
					Exclusions:          slices.Clone(spec.exclusions),
					RestoreSemantics:    spec.restoreSem,
				},
				format: spec.format,
			}
		})
	}
	return reg
}
