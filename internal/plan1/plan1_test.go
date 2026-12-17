package plan1

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestScopeMatrixPriorities(t *testing.T) {
	matrix := DefaultScopeMatrix()
	if len(matrix.ByPriority(PriorityP0)) < 10 {
		t.Fatalf("expected P0 core objects, got %d", len(matrix.ByPriority(PriorityP0)))
	}
	if len(matrix.ByPriority(PriorityP1)) < 4 {
		t.Fatalf("expected P1 objects (roles, permissions, extensions, matviews), got %d", len(matrix.ByPriority(PriorityP1)))
	}
	if len(matrix.ByPriority(PriorityP2)) < 3 {
		t.Fatalf("expected P2 objects (config, publications, wal/pitr), got %d", len(matrix.ByPriority(PriorityP2)))
	}
}

func TestSelectiveDependencyValidation(t *testing.T) {
	graph := NewDependencyGraph()
	graph.Add(ObjectNode{ID: "schema:public", Kind: ObjectSchema})
	graph.Add(ObjectNode{ID: "type:public.status", Kind: ObjectType, DependsOn: []string{"schema:public"}})
	graph.Add(ObjectNode{ID: "seq:public.users_id_seq", Kind: ObjectSequence, DependsOn: []string{"schema:public"}})
	graph.Add(ObjectNode{ID: "table:public.users", Kind: ObjectTable, DependsOn: []string{"schema:public", "type:public.status", "seq:public.users_id_seq"}})
	graph.Add(ObjectNode{ID: "rls:public.users_policy", Kind: ObjectRLSPolicy, DependsOn: []string{"table:public.users"}})
	graph.Add(ObjectNode{ID: "view:public.active_users", Kind: ObjectView, DependsOn: []string{"table:public.users"}})

	t.Run("fails closed when dependencies missing and auto-resolve disabled", func(t *testing.T) {
		_, err := graph.ValidateSelection([]string{"view:public.active_users"}, false)
		if !errors.Is(err, ErrMissingDependency) {
			t.Fatalf("expected ErrMissingDependency, got %v", err)
		}
	})

	t.Run("resolves transitive dependencies in topological restore order", func(t *testing.T) {
		plan, err := graph.ValidateSelection([]string{"view:public.active_users", "rls:public.users_policy"}, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(plan.RestoreOrder) != 6 {
			t.Fatalf("expected 6 objects in restore order, got %v", plan.RestoreOrder)
		}
		if slices.Index(plan.RestoreOrder, "schema:public") >= slices.Index(plan.RestoreOrder, "table:public.users") {
			t.Fatalf("schema must precede table: %v", plan.RestoreOrder)
		}
		if slices.Index(plan.RestoreOrder, "table:public.users") >= slices.Index(plan.RestoreOrder, "view:public.active_users") {
			t.Fatalf("table must precede view: %v", plan.RestoreOrder)
		}
		if slices.Index(plan.RestoreOrder, "table:public.users") >= slices.Index(plan.RestoreOrder, "rls:public.users_policy") {
			t.Fatalf("table must precede rls policy: %v", plan.RestoreOrder)
		}
	})

	t.Run("detects dependency cycle and fails closed", func(t *testing.T) {
		cyclic := NewDependencyGraph()
		cyclic.Add(ObjectNode{ID: "table:a", Kind: ObjectTable, DependsOn: []string{"table:b"}})
		cyclic.Add(ObjectNode{ID: "table:b", Kind: ObjectTable, DependsOn: []string{"table:a"}})
		if _, err := cyclic.ValidateSelection([]string{"table:a"}, true); !errors.Is(err, ErrDependencyCycle) {
			t.Fatalf("expected ErrDependencyCycle, got %v", err)
		}
	})
}

type stubSupabaseClient struct{}

func (stubSupabaseClient) FetchAuthUsers(context.Context) ([]map[string]any, error) {
	return []map[string]any{{"id": "u1", "email": "alice@example.com"}}, nil
}
func (stubSupabaseClient) FetchStorageObjects(context.Context) ([]map[string]any, error) {
	return []map[string]any{{"bucket": "avatars", "key": "u1.png"}}, nil
}
func (stubSupabaseClient) FetchEdgeFunctions(context.Context) ([]map[string]any, error) {
	return []map[string]any{{"slug": "send-email", "verify_jwt": true}}, nil
}
func (stubSupabaseClient) FetchWebhooksAndCron(context.Context) ([]map[string]any, error) {
	return []map[string]any{{"kind": "cron", "schedule": "0 * * * *"}}, nil
}

type stubNeonClient struct{}

func (stubNeonClient) FetchProjectMetadata(context.Context) (NeonSnapshot, error) {
	return NeonSnapshot{
		ProjectID: "proj-1",
		Branches:  []string{"main", "staging"},
		Roles:     []string{"app_read", "app_write"},
		Endpoints: []string{"ep-main-1"},
	}, nil
}

type stubMongoInspector struct{}

func (stubMongoInspector) Inspect(context.Context) (MongoSnapshot, error) {
	return MongoSnapshot{
		Database:              "app",
		Collections:           []string{"orders", "events"},
		Indexes:               map[string][]string{"orders": {"_id_", "customer_idx"}},
		Validators:            map[string]string{"orders": `{"$jsonSchema":{"required":["total"]}}`},
		Views:                 []string{"recent_orders"},
		Roles:                 []string{"backupReader"},
		TimeSeriesCollections: []string{"events"},
	}, nil
}

func TestProviderSpecificBackups(t *testing.T) {
	ctx := context.Background()

	sbBundle, err := ExportSupabaseResources(ctx, stubSupabaseClient{})
	if err != nil {
		t.Fatalf("supabase export failed: %v", err)
	}
	if sbBundle.Provider != "supabase" || sbBundle.Checksum == "" || len(sbBundle.Limitations) == 0 {
		t.Fatalf("invalid supabase bundle: %+v", sbBundle)
	}

	neonBundle, err := ExportNeonMetadata(ctx, stubNeonClient{})
	if err != nil {
		t.Fatalf("neon export failed: %v", err)
	}
	if neonBundle.Provider != "neon" || neonBundle.Checksum == "" || len(neonBundle.Resources) < 3 {
		t.Fatalf("invalid neon bundle: %+v", neonBundle)
	}

	mongoBundle, err := ExportMongoMetadata(ctx, stubMongoInspector{})
	if err != nil {
		t.Fatalf("mongo export failed: %v", err)
	}
	if mongoBundle.Provider != "mongodb" || mongoBundle.Checksum == "" || len(mongoBundle.Resources) < 5 {
		t.Fatalf("invalid mongo bundle: %+v", mongoBundle)
	}

	// Nil client fails closed.
	if _, err := ExportSupabaseResources(ctx, nil); err == nil {
		t.Fatal("expected error for nil supabase client")
	}
}

func TestIncrementalChainAndVerification(t *testing.T) {
	baseTime := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	chain := NewBackupChain()

	full := ChainEntry{
		ID:        "bkp-full-1",
		Kind:      BackupFull,
		LSN:       "0/16B3748",
		SHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CreatedAt: baseTime,
		Verified:  true,
	}
	if err := chain.Append(full); err != nil {
		t.Fatalf("append full failed: %v", err)
	}

	// Incremental with unknown parent must fail closed.
	if err := chain.Append(ChainEntry{
		ID:        "bkp-inc-bad",
		Kind:      BackupIncremental,
		ParentID:  "missing",
		LSN:       "0/16B3900",
		SHA256:    "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		CreatedAt: baseTime.Add(time.Hour),
		Verified:  true,
	}); err == nil {
		t.Fatal("expected broken parent chain error")
	}

	inc := ChainEntry{
		ID:        "bkp-inc-1",
		Kind:      BackupIncremental,
		ParentID:  "bkp-full-1",
		LSN:       "0/16B3900",
		SHA256:    "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		CreatedAt: baseTime.Add(time.Hour),
		Verified:  true,
	}
	if err := chain.Append(inc); err != nil {
		t.Fatalf("append incremental failed: %v", err)
	}

	seq, err := chain.ResolveRestoreChain("bkp-inc-1")
	if err != nil || len(seq) != 2 || seq[0].ID != "bkp-full-1" || seq[1].ID != "bkp-inc-1" {
		t.Fatalf("unexpected restore chain: %+v, err=%v", seq, err)
	}

	// Basic cross-provider migration rejects incompatible engines.
	if err := ValidateCompatibleMigration("postgres", "mongodb"); err == nil {
		t.Fatal("expected incompatible engine rejection")
	}
	if err := ValidateCompatibleMigration("supabase", "neon"); err != nil {
		t.Fatalf("expected compatible PG providers to pass, got %v", err)
	}
}
