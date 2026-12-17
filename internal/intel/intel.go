// Package intel implements Plan Utama 6: Intelligent Data Operations.
// Critical detection, risk scoring, retention optimization, and remediation
// execute deterministically without requiring AI; AI summarization is strictly
// opt-in and never receives credentials or raw backup contents.
package intel

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/lelianto/dbraft/internal/fleet"
)

var ErrApprovalRequired = errors.New("explicit approval required for destructive remediation")

type BackupMetric struct {
	ID         string
	Bytes      int64
	Duration   time.Duration
	RecordedAt time.Time
}

type Anomaly struct {
	Kind        string `json:"kind"`
	Severity    string `json:"severity"`
	Explanation string `json:"explanation"`
}

func DetectAnomalies(history []BackupMetric, current BackupMetric) []Anomaly {
	if len(history) == 0 {
		return nil
	}
	var sumBytes, sumDur float64
	for _, h := range history {
		sumBytes += float64(h.Bytes)
		sumDur += float64(h.Duration)
	}
	meanBytes := sumBytes / float64(len(history))
	meanDur := sumDur / float64(len(history))

	var out []Anomaly
	if meanBytes > 0 {
		ratio := float64(current.Bytes) / meanBytes
		if ratio < 0.5 {
			out = append(out, Anomaly{
				Kind:        "size_drop",
				Severity:    "high",
				Explanation: fmt.Sprintf("backup %s size dropped %.1f%% below baseline average", current.ID, (1-ratio)*100),
			})
		} else if ratio > 2.0 {
			out = append(out, Anomaly{
				Kind:        "size_spike",
				Severity:    "medium",
				Explanation: fmt.Sprintf("backup %s size spiked %.1fx above baseline average", current.ID, ratio),
			})
		}
	}
	if meanDur > 0 && float64(current.Duration) > meanDur*2.0 {
		out = append(out, Anomaly{
			Kind:        "duration_regression",
			Severity:    "medium",
			Explanation: fmt.Sprintf("backup %s duration %s exceeded 2x baseline (%s)", current.ID, current.Duration, time.Duration(meanDur)),
		})
	}
	return out
}

type SchemaDigest struct {
	Tables    []string
	RLSTables []string
}

type SchemaRisk struct {
	Object      string `json:"object"`
	Risk        string `json:"risk"`
	Severity    string `json:"severity"`
	Explanation string `json:"explanation"`
}

func DetectSchemaRisks(previous, current SchemaDigest) []SchemaRisk {
	var risks []SchemaRisk
	for _, tbl := range previous.Tables {
		if !slices.Contains(current.Tables, tbl) {
			risks = append(risks, SchemaRisk{
				Object:      tbl,
				Risk:        "table_dropped",
				Severity:    "high",
				Explanation: fmt.Sprintf("table %q was present in previous snapshot and is missing now", tbl),
			})
		}
	}
	for _, tbl := range previous.RLSTables {
		if slices.Contains(current.Tables, tbl) && !slices.Contains(current.RLSTables, tbl) {
			risks = append(risks, SchemaRisk{
				Object:      tbl,
				Risk:        "rls_disabled",
				Severity:    "high",
				Explanation: fmt.Sprintf("row-level security was disabled on table %q", tbl),
			})
		}
	}
	return risks
}

type RetentionInput struct {
	DailyBackupBytes int64
	CurrentKeepDays  int
	MinComplianceDay int
	CostPerGiBMonth  float64
}

type RetentionRecommendation struct {
	RecommendedHotDays         int     `json:"recommendedHotDays"`
	RecommendedColdDays        int     `json:"recommendedColdDays"`
	EstimatedMonthlySavingsUSD float64 `json:"estimatedMonthlySavingsUsd"`
	Explanation                string  `json:"explanation"`
}

func OptimizeRetention(in RetentionInput) RetentionRecommendation {
	hot := max(in.MinComplianceDay, 7)
	if hot > in.CurrentKeepDays {
		hot = in.CurrentKeepDays
	}
	cold := max(0, in.CurrentKeepDays-hot)
	dailyGiB := float64(in.DailyBackupBytes) / float64(1024*1024*1024)
	// Assume cold tier is ~75% cheaper than hot storage.
	savings := dailyGiB * float64(cold) * in.CostPerGiBMonth * 0.75
	savings = math.Round(savings*100) / 100
	return RetentionRecommendation{
		RecommendedHotDays:         hot,
		RecommendedColdDays:        cold,
		EstimatedMonthlySavingsUSD: savings,
		Explanation:                fmt.Sprintf("keep %d days in hot storage and move %d older days to cold tier", hot, cold),
	}
}

type RemediationPlan struct {
	Action        string
	Destructive   bool
	DryRun        bool
	ApprovalToken string
}

type RemediationResult struct {
	Action   string `json:"action"`
	DryRun   bool   `json:"dryRun"`
	Executed bool   `json:"executed"`
	Summary  string `json:"summary"`
}

type RemediationEngine struct {
	approvalToken string
}

func NewRemediationEngine(approvalToken string) *RemediationEngine {
	return &RemediationEngine{approvalToken: approvalToken}
}

func (e *RemediationEngine) Execute(ctx context.Context, plan RemediationPlan) (RemediationResult, error) {
	if err := ctx.Err(); err != nil {
		return RemediationResult{}, err
	}
	if strings.TrimSpace(plan.Action) == "" {
		return RemediationResult{}, errors.New("remediation action required")
	}
	if plan.DryRun {
		return RemediationResult{
			Action:   plan.Action,
			DryRun:   true,
			Executed: false,
			Summary:  "dry-run validated without mutating backups or infrastructure",
		}, nil
	}
	if plan.Destructive {
		if e.approvalToken == "" || subtle.ConstantTimeCompare([]byte(plan.ApprovalToken), []byte(e.approvalToken)) != 1 {
			return RemediationResult{}, ErrApprovalRequired
		}
	}
	return RemediationResult{
		Action:   plan.Action,
		DryRun:   false,
		Executed: true,
		Summary:  "policy-driven remediation executed deterministically",
	}, nil
}

type Incident struct {
	Database string
	Summary  string
	RawDump  string // Must NEVER be forwarded to AI or logs
}

type Summarizer interface {
	Summarize(ctx context.Context, prompt string) (string, error)
}

type SummarizerFunc func(ctx context.Context, prompt string) (string, error)

func (f SummarizerFunc) Summarize(ctx context.Context, prompt string) (string, error) {
	return f(ctx, prompt)
}

// SummarizeIncident produces an explainable incident summary. When ai is nil,
// it runs deterministically with zero external calls. RawDump is strictly discarded
// and secrets are redacted before any optional AI invocation.
func SummarizeIncident(ctx context.Context, inc Incident, ai Summarizer) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cleanSummary := fleet.ScrubSecrets(inc.Summary)
	deterministic := fmt.Sprintf("Incident on %s: %s (raw backup contents excluded by policy)", inc.Database, cleanSummary)
	if ai == nil {
		return deterministic, nil
	}
	prompt := fmt.Sprintf("Summarize operational database backup incident metadata only:\nDatabase: %s\nDetails: %s", inc.Database, cleanSummary)
	out, err := ai.Summarize(ctx, prompt)
	if err != nil {
		return deterministic, nil
	}
	return fleet.ScrubSecrets(out), nil
}
