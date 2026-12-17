// Package plan1 implements Plan Utama 1: Database Backup & Recovery Expansion,
// covering object scope priorities, selective dependency resolution, provider-specific
// metadata exports, incremental chains, and basic compatible-engine migration checks.
package plan1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Priority string

const (
	PriorityP0 Priority = "P0"
	PriorityP1 Priority = "P1"
	PriorityP2 Priority = "P2"
)

type ObjectKind string

const (
	ObjectTable            ObjectKind = "table"
	ObjectSchema           ObjectKind = "schema"
	ObjectIndex            ObjectKind = "index"
	ObjectConstraint       ObjectKind = "constraint"
	ObjectSequence         ObjectKind = "sequence"
	ObjectView             ObjectKind = "view"
	ObjectMaterializedView ObjectKind = "materialized_view"
	ObjectFunction         ObjectKind = "function"
	ObjectTrigger          ObjectKind = "trigger"
	ObjectProcedure        ObjectKind = "procedure"
	ObjectType             ObjectKind = "custom_type"
	ObjectRLSPolicy        ObjectKind = "rls_policy"
	ObjectRole             ObjectKind = "role"
	ObjectPermission       ObjectKind = "permission"
	ObjectExtension        ObjectKind = "extension"
	ObjectConfig           ObjectKind = "db_config"
	ObjectPublication      ObjectKind = "publication"
	ObjectWALPITR          ObjectKind = "wal_pitr"
)

type ScopeItem struct {
	Kind        ObjectKind `json:"kind"`
	Priority    Priority   `json:"priority"`
	Description string     `json:"description"`
}

type ScopeMatrix struct {
	Items []ScopeItem `json:"items"`
}

// DefaultScopeMatrix returns the roadmap P0/P1/P2 database object coverage matrix.
func DefaultScopeMatrix() ScopeMatrix {
	return ScopeMatrix{
		Items: []ScopeItem{
			{ObjectTable, PriorityP0, "Table data and definitions"},
			{ObjectSchema, PriorityP0, "Database schemas"},
			{ObjectIndex, PriorityP0, "Indexes"},
			{ObjectConstraint, PriorityP0, "Primary, foreign, unique, and check constraints"},
			{ObjectSequence, PriorityP0, "Sequences and current values"},
			{ObjectView, PriorityP0, "Views"},
			{ObjectFunction, PriorityP0, "Functions"},
			{ObjectTrigger, PriorityP0, "Triggers"},
			{ObjectProcedure, PriorityP0, "Stored procedures"},
			{ObjectType, PriorityP0, "Custom types and enums"},
			{ObjectRLSPolicy, PriorityP0, "Row-Level Security policies"},
			{ObjectRole, PriorityP1, "Database roles"},
			{ObjectPermission, PriorityP1, "Grants and permissions"},
			{ObjectExtension, PriorityP1, "Extensions"},
			{ObjectMaterializedView, PriorityP1, "Materialized views"},
			{ObjectConfig, PriorityP2, "Database configuration parameters"},
			{ObjectPublication, PriorityP2, "Logical replication publications"},
			{ObjectWALPITR, PriorityP2, "WAL and point-in-time recovery metadata where supported"},
		},
	}
}

func (m ScopeMatrix) ByPriority(p Priority) []ScopeItem {
	var out []ScopeItem
	for _, item := range m.Items {
		if item.Priority == p {
			out = append(out, item)
		}
	}
	return out
}

var (
	ErrMissingDependency = errors.New("selective backup/restore missing required dependency")
	ErrDependencyCycle   = errors.New("dependency cycle detected")
	ErrUnknownObject     = errors.New("unknown database object in selection")
)

type ObjectNode struct {
	ID        string
	Kind      ObjectKind
	DependsOn []string
}

type SelectivePlan struct {
	Selected     []string `json:"selected"`
	AddedDeps    []string `json:"addedDependencies"`
	RestoreOrder []string `json:"restoreOrder"`
}

type DependencyGraph struct {
	nodes map[string]ObjectNode
}

func NewDependencyGraph() *DependencyGraph {
	return &DependencyGraph{nodes: make(map[string]ObjectNode)}
}

func (g *DependencyGraph) Add(node ObjectNode) {
	g.nodes[node.ID] = node
}

// ValidateSelection checks dependencies for a selective backup/restore and produces a topological restore order.
func (g *DependencyGraph) ValidateSelection(selected []string, autoResolve bool) (SelectivePlan, error) {
	if len(selected) == 0 {
		return SelectivePlan{}, errors.New("selection cannot be empty")
	}
	selectedSet := make(map[string]bool, len(selected))
	for _, id := range selected {
		if _, ok := g.nodes[id]; !ok {
			return SelectivePlan{}, fmt.Errorf("%w: %s", ErrUnknownObject, id)
		}
		selectedSet[id] = true
	}

	included := make(map[string]bool, len(selected))
	var added []string
	var visit func(id string, stack map[string]bool) error
	visit = func(id string, stack map[string]bool) error {
		if stack[id] {
			return fmt.Errorf("%w: %s", ErrDependencyCycle, id)
		}
		if included[id] {
			return nil
		}
		node, ok := g.nodes[id]
		if !ok {
			return fmt.Errorf("%w: %s", ErrMissingDependency, id)
		}
		stack[id] = true
		deps := slices.Clone(node.DependsOn)
		slices.Sort(deps)
		for _, dep := range deps {
			if !selectedSet[dep] && !autoResolve {
				return fmt.Errorf("%w: %s requires %s", ErrMissingDependency, id, dep)
			}
			if err := visit(dep, stack); err != nil {
				return err
			}
			if !selectedSet[dep] && !slices.Contains(added, dep) {
				added = append(added, dep)
			}
		}
		delete(stack, id)
		included[id] = true
		return nil
	}

	sortedSelected := slices.Clone(selected)
	slices.Sort(sortedSelected)
	for _, id := range sortedSelected {
		if err := visit(id, make(map[string]bool)); err != nil {
			return SelectivePlan{}, err
		}
	}

	// Compute deterministic topological order (Kahn's algorithm).
	inDegree := make(map[string]int, len(included))
	dependents := make(map[string][]string, len(included))
	for id := range included {
		inDegree[id] = 0
	}
	for id := range included {
		for _, dep := range g.nodes[id].DependsOn {
			if included[dep] {
				inDegree[id]++
				dependents[dep] = append(dependents[dep], id)
			}
		}
	}
	var ready []string
	for id, deg := range inDegree {
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	slices.Sort(ready)
	order := make([]string, 0, len(included))
	for len(ready) > 0 {
		curr := ready[0]
		ready = ready[1:]
		order = append(order, curr)
		nexts := dependents[curr]
		slices.Sort(nexts)
		for _, nxt := range nexts {
			inDegree[nxt]--
			if inDegree[nxt] == 0 {
				ready = append(ready, nxt)
				slices.Sort(ready)
			}
		}
	}
	if len(order) != len(included) {
		return SelectivePlan{}, ErrDependencyCycle
	}
	slices.Sort(added)
	return SelectivePlan{
		Selected:     sortedSelected,
		AddedDeps:    added,
		RestoreOrder: order,
	}, nil
}

// ProviderBundle is a verified metadata export bundle for managed/provider resources.
type ProviderBundle struct {
	Provider    string         `json:"provider"`
	ExportedAt  time.Time      `json:"exportedAt"`
	Resources   map[string]any `json:"resources"`
	Limitations []string       `json:"limitations"`
	Checksum    string         `json:"checksum"`
}

func finalizeBundle(provider string, resources map[string]any, limitations []string) (ProviderBundle, error) {
	b := ProviderBundle{
		Provider:    provider,
		ExportedAt:  time.Now().UTC(),
		Resources:   resources,
		Limitations: limitations,
	}
	raw, err := json.Marshal(b.Resources)
	if err != nil {
		return ProviderBundle{}, err
	}
	sum := sha256.Sum256(raw)
	b.Checksum = hex.EncodeToString(sum[:])
	return b, nil
}

type SupabaseClient interface {
	FetchAuthUsers(ctx context.Context) ([]map[string]any, error)
	FetchStorageObjects(ctx context.Context) ([]map[string]any, error)
	FetchEdgeFunctions(ctx context.Context) ([]map[string]any, error)
	FetchWebhooksAndCron(ctx context.Context) ([]map[string]any, error)
}

func ExportSupabaseResources(ctx context.Context, client SupabaseClient) (ProviderBundle, error) {
	if err := ctx.Err(); err != nil {
		return ProviderBundle{}, err
	}
	if client == nil {
		return ProviderBundle{}, errors.New("supabase client required")
	}
	users, err := client.FetchAuthUsers(ctx)
	if err != nil {
		return ProviderBundle{}, err
	}
	objects, err := client.FetchStorageObjects(ctx)
	if err != nil {
		return ProviderBundle{}, err
	}
	funcs, err := client.FetchEdgeFunctions(ctx)
	if err != nil {
		return ProviderBundle{}, err
	}
	hooks, err := client.FetchWebhooksAndCron(ctx)
	if err != nil {
		return ProviderBundle{}, err
	}
	return finalizeBundle("supabase", map[string]any{
		"auth_users":        users,
		"storage_objects":   objects,
		"edge_functions":    funcs,
		"webhooks_and_cron": hooks,
	}, []string{
		"Edge Functions secrets are intentionally excluded and must be referenced from an external vault.",
		"Hosted Supabase system roles cannot be restored directly via SQL.",
	})
}

type NeonSnapshot struct {
	ProjectID string   `json:"projectId"`
	Branches  []string `json:"branches"`
	Roles     []string `json:"roles"`
	Endpoints []string `json:"endpoints"`
}

type NeonClient interface {
	FetchProjectMetadata(ctx context.Context) (NeonSnapshot, error)
}

func ExportNeonMetadata(ctx context.Context, client NeonClient) (ProviderBundle, error) {
	if err := ctx.Err(); err != nil {
		return ProviderBundle{}, err
	}
	if client == nil {
		return ProviderBundle{}, errors.New("neon client required")
	}
	snap, err := client.FetchProjectMetadata(ctx)
	if err != nil {
		return ProviderBundle{}, err
	}
	if snap.ProjectID == "" {
		return ProviderBundle{}, errors.New("neon project ID missing")
	}
	return finalizeBundle("neon", map[string]any{
		"project_id": snap.ProjectID,
		"branches":   snap.Branches,
		"roles":      snap.Roles,
		"endpoints":  snap.Endpoints,
	}, []string{
		"Role passwords and connection strings are excluded from this inventory.",
		"Physical branch storage snapshots remain managed by Neon.",
		"Control-plane inventory is collected separately from the database snapshot.",
	})
}

type MongoSnapshot struct {
	Database              string              `json:"database"`
	Collections           []string            `json:"collections"`
	Indexes               map[string][]string `json:"indexes"`
	Validators            map[string]string   `json:"validators"`
	Views                 []string            `json:"views"`
	Roles                 []string            `json:"roles"`
	TimeSeriesCollections []string            `json:"timeSeriesCollections"`
}

type MongoInspector interface {
	Inspect(ctx context.Context) (MongoSnapshot, error)
}

func ExportMongoMetadata(ctx context.Context, inspector MongoInspector) (ProviderBundle, error) {
	if err := ctx.Err(); err != nil {
		return ProviderBundle{}, err
	}
	if inspector == nil {
		return ProviderBundle{}, errors.New("mongo inspector required")
	}
	snap, err := inspector.Inspect(ctx)
	if err != nil {
		return ProviderBundle{}, err
	}
	if snap.Database == "" {
		return ProviderBundle{}, errors.New("mongodb database name required")
	}
	return finalizeBundle("mongodb", map[string]any{
		"database":                snap.Database,
		"collections":             snap.Collections,
		"indexes":                 snap.Indexes,
		"validators":              snap.Validators,
		"views":                   snap.Views,
		"roles":                   snap.Roles,
		"time_series_collections": snap.TimeSeriesCollections,
	}, []string{
		"Inventory is captured separately from the database dump. The CLI inspector does not collect database roles or users.",
		"Atlas cluster-level users/IP lists require Atlas Admin API credentials.",
	})
}

// BackupKind identifies full vs incremental backup chain members.
type BackupKind string

const (
	BackupFull        BackupKind = "full"
	BackupIncremental BackupKind = "incremental"
)

type ChainEntry struct {
	ID        string     `json:"id"`
	Kind      BackupKind `json:"kind"`
	ParentID  string     `json:"parentId,omitempty"`
	LSN       string     `json:"lsn,omitempty"`
	SHA256    string     `json:"sha256"`
	CreatedAt time.Time  `json:"createdAt"`
	Verified  bool       `json:"verified"`
}

type BackupChain struct {
	entries map[string]ChainEntry
}

func NewBackupChain() *BackupChain {
	return &BackupChain{entries: make(map[string]ChainEntry)}
}

func (c *BackupChain) Append(e ChainEntry) error {
	if e.ID == "" || len(e.SHA256) != 64 || e.CreatedAt.IsZero() {
		return errors.New("invalid backup chain entry")
	}
	if _, exists := c.entries[e.ID]; exists {
		return errors.New("duplicate backup chain entry ID")
	}
	switch e.Kind {
	case BackupFull:
		if e.ParentID != "" {
			return errors.New("full backup must not declare a parent")
		}
	case BackupIncremental:
		parent, ok := c.entries[e.ParentID]
		if !ok {
			return errors.New("incremental backup references missing parent")
		}
		if !parent.Verified {
			return errors.New("incremental backup parent is unverified")
		}
		if e.CreatedAt.Before(parent.CreatedAt) {
			return errors.New("incremental backup timestamp precedes parent")
		}
	default:
		return fmt.Errorf("unsupported backup kind %q", e.Kind)
	}
	c.entries[e.ID] = e
	return nil
}

// ResolveRestoreChain returns the ordered [full, inc1, ..., target] sequence required for restore.
func (c *BackupChain) ResolveRestoreChain(targetID string) ([]ChainEntry, error) {
	var rev []ChainEntry
	seen := make(map[string]bool)
	curr := targetID
	for curr != "" {
		if seen[curr] {
			return nil, errors.New("backup chain cycle detected")
		}
		seen[curr] = true
		entry, ok := c.entries[curr]
		if !ok {
			return nil, fmt.Errorf("missing backup chain member %q", curr)
		}
		if !entry.Verified {
			return nil, fmt.Errorf("unverified backup chain member %q", curr)
		}
		rev = append(rev, entry)
		curr = entry.ParentID
	}
	if len(rev) == 0 || rev[len(rev)-1].Kind != BackupFull {
		return nil, errors.New("restore chain does not terminate at a verified full backup")
	}
	slices.Reverse(rev)
	return rev, nil
}

func engineFamily(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "postgres", "postgresql", "supabase", "neon", "rds-postgres", "aurora-postgres", "cloudsql-postgres", "azure-postgres":
		return "postgresql"
	case "mysql", "mariadb", "rds-mysql":
		return "mysql"
	case "mongo", "mongodb", "atlas":
		return "mongodb"
	case "sqlite", "turso":
		return "sqlite"
	default:
		return ""
	}
}

// ValidateCompatibleMigration enforces compatible-engine migration boundaries.
func ValidateCompatibleMigration(sourceProvider, targetProvider string) error {
	src := engineFamily(sourceProvider)
	dst := engineFamily(targetProvider)
	if src == "" || dst == "" {
		return fmt.Errorf("unsupported migration provider pair: %s -> %s", sourceProvider, targetProvider)
	}
	if src != dst {
		return fmt.Errorf("cross-engine migration %s (%s) -> %s (%s) is not supported without explicit conversion", sourceProvider, src, targetProvider, dst)
	}
	return nil
}
