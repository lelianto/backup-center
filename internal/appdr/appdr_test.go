package appdr

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBlueprintRejectsPlaintextSecretsAndOrdersDependencies(t *testing.T) {
	// Plaintext secret value must fail closed; only external vault URIs allowed.
	bad := Blueprint{
		Name: "shop-app",
		Components: []Component{
			{ID: "db-primary", Kind: ComponentDatabase, Engine: "postgresql", SecretRefs: []string{"postgres://user:plaintextpass@host/db"}},
		},
	}
	if err := bad.Validate(); !errors.Is(err, ErrPlaintextSecret) {
		t.Fatalf("expected ErrPlaintextSecret, got %v", err)
	}

	bp := Blueprint{
		Name: "shop-app",
		Components: []Component{
			{ID: "app-meta", Kind: ComponentAppMeta, Engine: "supabase-auth", DependsOn: []string{"db-primary"}, SecretRefs: []string{"vault://prod/shop/auth"}},
			{ID: "obj-store", Kind: ComponentObjectStore, Engine: "s3", DependsOn: []string{"db-primary"}, SecretRefs: []string{"aws-sm://prod/shop/s3"}},
			{ID: "db-primary", Kind: ComponentDatabase, Engine: "postgresql", SecretRefs: []string{"aws-sm://prod/shop/db"}},
		},
		SmokeTests: []string{"http-health", "db-storage-referential-check"},
	}
	if err := bp.Validate(); err != nil {
		t.Fatalf("valid blueprint rejected: %v", err)
	}
	order, err := bp.RestoreOrder()
	if err != nil {
		t.Fatalf("RestoreOrder failed: %v", err)
	}
	if order[0] != "db-primary" || len(order) != 3 {
		t.Fatalf("db-primary must restore first, got %v", order)
	}
}

func TestCoordinatedRecoveryConsistencyGapAndSmokeVerification(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	bp := Blueprint{
		Name: "shop-app",
		Components: []Component{
			{ID: "db-primary", Kind: ComponentDatabase, Engine: "postgresql", SecretRefs: []string{"vault://db"}},
			{ID: "obj-store", Kind: ComponentObjectStore, Engine: "s3", DependsOn: []string{"db-primary"}, SecretRefs: []string{"vault://s3"}},
		},
		SmokeTests: []string{"db-query", "storage-link-check"},
	}

	points := map[string]time.Time{
		"db-primary": t0,
		"obj-store":  t0.Add(45 * time.Second),
	}

	var restored []string
	orch := Orchestrator{
		ApprovalToken: "approve-failover-2026",
		RestoreStep: func(_ context.Context, comp Component) error {
			restored = append(restored, comp.ID)
			return nil
		},
		SmokeCheck: func(_ context.Context, testName string) error {
			return nil
		},
	}

	report, err := orch.RecoverIsolated(ctx, bp, points)
	if err != nil {
		t.Fatalf("RecoverIsolated failed: %v", err)
	}
	if !report.SmokePassed || !slices.Equal(restored, []string{"db-primary", "obj-store"}) {
		t.Fatalf("unexpected recovery report: %+v restored=%v", report, restored)
	}
	if report.MaxConsistencySkew != 45*time.Second || len(report.ConsistencyDisclosures) == 0 {
		t.Fatalf("expected disclosed 45s consistency gap, got %+v", report)
	}
	if !strings.Contains(report.Runbook, "db-primary") || len(report.Timeline) < 3 {
		t.Fatalf("expected populated runbook and timeline, got %+v", report)
	}

	// Approval-gated failover and failback.
	if err := orch.Failover(ctx, "wrong-token"); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired on failover, got %v", err)
	}
	if err := orch.Failover(ctx, "approve-failover-2026"); err != nil {
		t.Fatalf("approved failover failed: %v", err)
	}
	if err := orch.Failback(ctx, "approve-failover-2026"); err != nil {
		t.Fatalf("approved failback failed: %v", err)
	}
}
