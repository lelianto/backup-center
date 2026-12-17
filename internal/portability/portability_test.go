package portability

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMigrationCompatibilityReport(t *testing.T) {
	plan := MigrationPlan{
		Source: Endpoint{Provider: "supabase", Engine: "postgresql", MajorVersion: 16, Extensions: []string{"pgcrypto", "pg_graphql"}, HasSuperuserRoles: true},
		Target: Endpoint{Provider: "neon", Engine: "postgresql", MajorVersion: 16, AllowedExtensions: []string{"pgcrypto", "uuid-ossp"}},
		DryRun: true,
	}
	report, err := EvaluateMigration(context.Background(), plan)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !report.DryRun {
		t.Fatal("expected dry-run report")
	}
	if report.Compatible {
		t.Fatal("expected incompatible due to unsupported extension pg_graphql")
	}
	if len(report.Blockers) == 0 || len(report.Warnings) == 0 {
		t.Fatalf("expected blockers and warnings, got %+v", report)
	}

	// Cross-engine must fail closed.
	bad := MigrationPlan{
		Source: Endpoint{Provider: "supabase", Engine: "postgresql", MajorVersion: 16},
		Target: Endpoint{Provider: "atlas", Engine: "mongodb", MajorVersion: 7},
	}
	if _, err := EvaluateMigration(context.Background(), bad); !errors.Is(err, ErrIncompatibleEngine) {
		t.Fatalf("expected ErrIncompatibleEngine, got %v", err)
	}

	// Downgrade version skew must fail closed as blocker.
	downgrade := MigrationPlan{
		Source: Endpoint{Provider: "rds", Engine: "postgresql", MajorVersion: 16},
		Target: Endpoint{Provider: "self-hosted", Engine: "postgresql", MajorVersion: 14},
	}
	rep2, err := EvaluateMigration(context.Background(), downgrade)
	if err != nil || rep2.Compatible {
		t.Fatalf("expected major version downgrade blocker, got rep=%+v err=%v", rep2, err)
	}
}

func TestDataMaskingForNonProdSync(t *testing.T) {
	policy := MaskingPolicy{
		TargetEnvironment: "staging",
		StrictPII:         true,
		RequiredColumns:   []string{"users.email", "users.phone", "users.ssn"},
		Rules: []MaskRule{
			{Table: "users", Column: "email", Strategy: MaskEmail},
			{Table: "users", Column: "phone", Strategy: MaskRedact},
			{Table: "users", Column: "ssn", Strategy: MaskHash},
		},
	}
	rows := []map[string]any{
		{"id": 1, "email": "alice@corp.com", "phone": "+628123456", "ssn": "123-45-6789", "plan": "pro"},
	}
	masked, err := ApplyMasking(context.Background(), "users", rows, policy)
	if err != nil {
		t.Fatalf("ApplyMasking failed: %v", err)
	}
	if masked[0]["email"] == "alice@corp.com" || !strings.HasSuffix(masked[0]["email"].(string), "@masked.invalid") {
		t.Fatalf("email not masked properly: %v", masked[0]["email"])
	}
	if masked[0]["phone"] != "[REDACTED]" {
		t.Fatalf("phone not redacted: %v", masked[0]["phone"])
	}
	if masked[0]["ssn"] == "123-45-6789" || len(masked[0]["ssn"].(string)) != 16 {
		t.Fatalf("ssn not hashed: %v", masked[0]["ssn"])
	}
	if masked[0]["plan"] != "pro" {
		t.Fatalf("non-PII column should remain intact: %v", masked[0]["plan"])
	}

	// Fail closed when strict PII column lacks a masking rule.
	incomplete := policy
	incomplete.Rules = policy.Rules[:2]
	if _, err := ApplyMasking(context.Background(), "users", rows, incomplete); !errors.Is(err, ErrUnmaskedPII) {
		t.Fatalf("expected ErrUnmaskedPII, got %v", err)
	}
}

func TestSchemaAndDataDiffReconciliation(t *testing.T) {
	src := Snapshot{
		Tables: map[string]TableState{
			"public.users":  {Columns: []string{"id", "email"}, Indexes: []string{"users_pkey"}, RLSEnabled: true, RowCount: 100, Checksum: "abc"},
			"public.orders": {Columns: []string{"id", "total"}, Indexes: []string{"orders_pkey"}, RLSEnabled: true, RowCount: 50, Checksum: "def"},
		},
	}
	dst := Snapshot{
		Tables: map[string]TableState{
			"public.users": {Columns: []string{"id", "email"}, Indexes: []string{"users_pkey"}, RLSEnabled: false, RowCount: 98, Checksum: "xyz"},
		},
	}
	diff := DiffSnapshots(src, dst)
	if diff.Reconciled {
		t.Fatal("expected unreconciled diff")
	}
	if len(diff.MissingTables) != 1 || diff.MissingTables[0] != "public.orders" {
		t.Fatalf("expected missing public.orders, got %v", diff.MissingTables)
	}
	if len(diff.MismatchedTables) != 1 || diff.MismatchedTables[0].Table != "public.users" {
		t.Fatalf("expected mismatched public.users, got %+v", diff.MismatchedTables)
	}
}

func TestReplicationCheckpointsAndCutoverRollback(t *testing.T) {
	sm := NewCutoverMachine("mig-1", 5*time.Second)
	// Cannot cutover before replication checkpoint is healthy.
	if err := sm.Cutover(); err == nil {
		t.Fatal("expected cutover rejection before healthy lag")
	}

	now := time.Now().UTC()
	sm.RecordCheckpoint(Checkpoint{LSN: "0/2000", Lag: 20 * time.Second, RecordedAt: now})
	if sm.LagHealthy() {
		t.Fatal("expected unhealthy lag")
	}
	if err := sm.Cutover(); !errors.Is(err, ErrLagExceeded) {
		t.Fatalf("expected ErrLagExceeded, got %v", err)
	}

	sm.RecordCheckpoint(Checkpoint{LSN: "0/2500", Lag: 500 * time.Millisecond, RecordedAt: now.Add(time.Second)})
	if err := sm.Cutover(); err != nil {
		t.Fatalf("expected cutover to succeed: %v", err)
	}
	if sm.State() != StateCutoverCompleted {
		t.Fatalf("unexpected state: %s", sm.State())
	}

	// Explicit rollback procedure restores previous state cleanly.
	if err := sm.Rollback("smoke test regression"); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if sm.State() != StateRolledBack || sm.RollbackReason() != "smoke test regression" {
		t.Fatalf("unexpected rollback state: %s / %s", sm.State(), sm.RollbackReason())
	}
}
