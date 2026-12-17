package intel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAnomalyAndSchemaChangeDetection(t *testing.T) {
	history := []BackupMetric{
		{ID: "b1", Bytes: 1_000_000, Duration: 10 * time.Second, RecordedAt: time.Now().Add(-72 * time.Hour)},
		{ID: "b2", Bytes: 1_020_000, Duration: 11 * time.Second, RecordedAt: time.Now().Add(-48 * time.Hour)},
		{ID: "b3", Bytes: 990_000, Duration: 10 * time.Second, RecordedAt: time.Now().Add(-24 * time.Hour)},
	}
	// Sudden 85% size drop indicates possible data loss or truncated dump.
	drop := BackupMetric{ID: "b4", Bytes: 120_000, Duration: 45 * time.Second, RecordedAt: time.Now()}
	anomalies := DetectAnomalies(history, drop)
	if len(anomalies) < 2 {
		t.Fatalf("expected size drop and duration regression anomalies, got %+v", anomalies)
	}

	// Schema-change detector flags table drop and disabled RLS as high risk.
	changes := DetectSchemaRisks(
		SchemaDigest{Tables: []string{"users", "orders"}, RLSTables: []string{"users", "orders"}},
		SchemaDigest{Tables: []string{"users"}, RLSTables: []string{}},
	)
	if len(changes) < 2 {
		t.Fatalf("expected dropped table and disabled RLS risks, got %+v", changes)
	}
}

func TestSmartRetentionCostOptimizationAndImpact(t *testing.T) {
	rec := OptimizeRetention(RetentionInput{
		DailyBackupBytes: 50 * 1024 * 1024 * 1024, // 50 GiB
		CurrentKeepDays:  90,
		MinComplianceDay: 30,
		CostPerGiBMonth:  0.023,
	})
	if rec.RecommendedHotDays != 30 || rec.EstimatedMonthlySavingsUSD <= 0 {
		t.Fatalf("unexpected retention optimization: %+v", rec)
	}
}

func TestRemediationSafeguardsAndOptionalAIPrivacy(t *testing.T) {
	ctx := context.Background()
	engine := NewRemediationEngine("approve-remediate-01")

	// Destructive remediation without dry-run or approval fails closed.
	_, err := engine.Execute(ctx, RemediationPlan{
		Action:      "prune_orphaned_snapshots",
		Destructive: true,
		DryRun:      false,
	})
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired, got %v", err)
	}

	// Dry-run succeeds without approval and performs no destructive mutation.
	res, err := engine.Execute(ctx, RemediationPlan{
		Action:      "prune_orphaned_snapshots",
		Destructive: true,
		DryRun:      true,
	})
	if err != nil || !res.DryRun || res.Executed {
		t.Fatalf("unexpected dry-run result: %+v, err=%v", res, err)
	}

	// Deterministic summary works with AI disabled (nil provider).
	summary, err := SummarizeIncident(ctx, Incident{
		Database: "prod-pg",
		Summary:  "Backup b4 dropped 88% in size; PGPASSWORD=leakme",
		RawDump:  "COPY public.users FROM stdin; secret-row",
	}, nil)
	if err != nil || summary == "" {
		t.Fatalf("expected deterministic summary without AI, got %q err=%v", summary, err)
	}
	if strings.Contains(summary, "leakme") || strings.Contains(summary, "secret-row") {
		t.Fatalf("sensitive data leaked in summary: %q", summary)
	}

	// Opt-in AI summarizer must NEVER receive raw backup contents or credentials.
	var receivedPrompt string
	optIn := SummarizerFunc(func(_ context.Context, prompt string) (string, error) {
		receivedPrompt = prompt
		return "AI summary: investigate size drop on prod-pg", nil
	})
	_, err = SummarizeIncident(ctx, Incident{
		Database: "prod-pg",
		Summary:  "token=abc123456 backup b4 failed",
		RawDump:  "RAW SQL DUMP SECRET ROW",
	}, optIn)
	if err != nil {
		t.Fatalf("opt-in AI summarize failed: %v", err)
	}
	if strings.Contains(receivedPrompt, "abc123456") || strings.Contains(receivedPrompt, "RAW SQL DUMP") {
		t.Fatalf("AI prompt leaked credentials or raw dump: %q", receivedPrompt)
	}
}
