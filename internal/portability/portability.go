// Package portability implements Plan Utama 2: Database Portability, covering
// cross-provider compatibility reports, deterministic non-prod data masking,
// schema/data reconciliation diffs, continuous replication checkpoints, and
// explicit cutover/rollback procedures.
package portability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrIncompatibleEngine = errors.New("cross-engine migration is not supported")
	ErrUnmaskedPII        = errors.New("strict non-production sync requires masking rules for all PII columns")
	ErrLagExceeded        = errors.New("replication lag exceeds cutover threshold")
)

type Endpoint struct {
	Provider          string
	Engine            string
	MajorVersion      int
	Extensions        []string
	AllowedExtensions []string
	HasSuperuserRoles bool
}

type MigrationPlan struct {
	Source Endpoint
	Target Endpoint
	DryRun bool
}

type CompatibilityReport struct {
	DryRun     bool     `json:"dryRun"`
	Compatible bool     `json:"compatible"`
	Blockers   []string `json:"blockers"`
	Warnings   []string `json:"warnings"`
	Steps      []string `json:"steps"`
}

func EvaluateMigration(ctx context.Context, plan MigrationPlan) (CompatibilityReport, error) {
	if err := ctx.Err(); err != nil {
		return CompatibilityReport{}, err
	}
	srcEngine := strings.ToLower(strings.TrimSpace(plan.Source.Engine))
	dstEngine := strings.ToLower(strings.TrimSpace(plan.Target.Engine))
	if srcEngine == "" || dstEngine == "" || srcEngine != dstEngine {
		return CompatibilityReport{}, fmt.Errorf("%w: %s -> %s", ErrIncompatibleEngine, plan.Source.Engine, plan.Target.Engine)
	}

	report := CompatibilityReport{
		DryRun:     plan.DryRun,
		Compatible: true,
		Steps: []string{
			"1. Verify source and target connectivity with TLS verify-full",
			"2. Run preflight schema and extension compatibility check",
			"3. Export logical backup or establish native replication stream",
			"4. Restore into verified-empty target database",
			"5. Reconcile row counts, checksums, indexes, triggers, and RLS",
			"6. Execute explicit cutover or rollback runbook",
		},
	}

	if plan.Source.MajorVersion > 0 && plan.Target.MajorVersion > 0 && plan.Source.MajorVersion > plan.Target.MajorVersion {
		report.Compatible = false
		report.Blockers = append(report.Blockers, fmt.Sprintf("major version downgrade %d -> %d is unsupported", plan.Source.MajorVersion, plan.Target.MajorVersion))
	}

	if len(plan.Target.AllowedExtensions) > 0 {
		for _, ext := range plan.Source.Extensions {
			if !slices.Contains(plan.Target.AllowedExtensions, ext) {
				report.Compatible = false
				report.Blockers = append(report.Blockers, fmt.Sprintf("extension %q is not allow-listed on target provider %s", ext, plan.Target.Provider))
			}
		}
	}

	if plan.Source.HasSuperuserRoles && isManagedProvider(plan.Target.Provider) {
		report.Warnings = append(report.Warnings, fmt.Sprintf("target provider %s restricts superuser roles; use --no-owner --no-privileges", plan.Target.Provider))
	}
	return report, nil
}

func isManagedProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "supabase", "neon", "rds", "aurora", "cloudsql", "azure":
		return true
	default:
		return false
	}
}

// MaskStrategy defines deterministic non-production masking transforms.
type MaskStrategy string

const (
	MaskEmail    MaskStrategy = "email"
	MaskRedact   MaskStrategy = "redact"
	MaskHash     MaskStrategy = "hash"
	MaskNullify  MaskStrategy = "nullify"
	MaskConstant MaskStrategy = "constant"
)

type MaskRule struct {
	Table    string
	Column   string
	Strategy MaskStrategy
	Constant string
}

type MaskingPolicy struct {
	TargetEnvironment string
	StrictPII         bool
	RequiredColumns   []string // format: "table.column"
	Rules             []MaskRule
}

func ApplyMasking(ctx context.Context, table string, rows []map[string]any, policy MaskingPolicy) ([]map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ruleMap := make(map[string]MaskRule, len(policy.Rules))
	for _, r := range policy.Rules {
		if r.Table == table {
			ruleMap[r.Column] = r
		}
	}

	if policy.StrictPII && strings.ToLower(policy.TargetEnvironment) != "production" {
		for _, req := range policy.RequiredColumns {
			tbl, col, ok := strings.Cut(req, ".")
			if ok && tbl == table {
				if _, exists := ruleMap[col]; !exists {
					return nil, fmt.Errorf("%w: %s", ErrUnmaskedPII, req)
				}
			}
		}
	}

	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cloned := make(map[string]any, len(row))
		for k, v := range row {
			if rule, ok := ruleMap[k]; ok {
				cloned[k] = applyRule(rule, v)
			} else {
				cloned[k] = v
			}
		}
		out = append(out, cloned)
	}
	return out, nil
}

func applyRule(rule MaskRule, val any) any {
	raw := fmt.Sprint(val)
	sum := sha256.Sum256([]byte(rule.Table + ":" + rule.Column + ":" + raw))
	short := hex.EncodeToString(sum[:8])
	switch rule.Strategy {
	case MaskEmail:
		return "user-" + short + "@masked.invalid"
	case MaskRedact:
		return "[REDACTED]"
	case MaskHash:
		return short
	case MaskNullify:
		return nil
	case MaskConstant:
		return rule.Constant
	default:
		return "[REDACTED]"
	}
}

type TableState struct {
	Columns     []string
	Indexes     []string
	Constraints []string
	Triggers    []string
	Policies    []string
	Kind        string
	RLSEnabled  bool
	RLSForced   bool
	RowCount    int64
	Checksum    string
}

type Snapshot struct {
	Tables map[string]TableState
	Views  map[string]string
}

type TableMismatch struct {
	Table   string   `json:"table"`
	Reasons []string `json:"reasons"`
}

type DiffReport struct {
	Reconciled       bool            `json:"reconciled"`
	MissingTables    []string        `json:"missingTables"`
	ExtraTables      []string        `json:"extraTables"`
	MismatchedTables []TableMismatch `json:"mismatchedTables"`
	MissingViews     []string        `json:"missingViews,omitempty"`
	ExtraViews       []string        `json:"extraViews,omitempty"`
	ChangedViews     []string        `json:"changedViews,omitempty"`
}

func (r DiffReport) ViewsDiffer() bool {
	return len(r.MissingViews)+len(r.ExtraViews)+len(r.ChangedViews) != 0
}

func DiffSnapshots(source, target Snapshot) DiffReport {
	report := DiffReport{Reconciled: true}
	var srcNames []string
	for name := range source.Tables {
		srcNames = append(srcNames, name)
	}
	slices.Sort(srcNames)

	for _, name := range srcNames {
		s := source.Tables[name]
		t, ok := target.Tables[name]
		if !ok {
			report.Reconciled = false
			report.MissingTables = append(report.MissingTables, name)
			continue
		}
		var reasons []string
		if !slices.Equal(s.Columns, t.Columns) {
			reasons = append(reasons, "columns differ")
		}
		if !slices.Equal(s.Indexes, t.Indexes) {
			reasons = append(reasons, "indexes differ")
		}
		if !slices.Equal(s.Constraints, t.Constraints) {
			reasons = append(reasons, "constraints differ")
		}
		if !slices.Equal(s.Triggers, t.Triggers) {
			reasons = append(reasons, "triggers differ")
		}
		if s.Kind != t.Kind {
			reasons = append(reasons, "table kind differs")
		}
		if s.RLSEnabled != t.RLSEnabled || s.RLSForced != t.RLSForced || !slices.Equal(s.Policies, t.Policies) {
			reasons = append(reasons, "RLS state differs")
		}
		if s.RowCount != t.RowCount {
			reasons = append(reasons, fmt.Sprintf("row count %d != %d", s.RowCount, t.RowCount))
		}
		if s.Checksum != t.Checksum {
			reasons = append(reasons, "checksum differs")
		}
		if len(reasons) > 0 {
			report.Reconciled = false
			report.MismatchedTables = append(report.MismatchedTables, TableMismatch{Table: name, Reasons: reasons})
		}
	}

	for name := range target.Tables {
		if _, ok := source.Tables[name]; !ok {
			report.Reconciled = false
			report.ExtraTables = append(report.ExtraTables, name)
		}
	}
	slices.Sort(report.ExtraTables)
	for name, definition := range source.Views {
		if actual, ok := target.Views[name]; !ok {
			report.MissingViews = append(report.MissingViews, name)
		} else if definition != actual {
			report.ChangedViews = append(report.ChangedViews, name)
		}
	}
	for name := range target.Views {
		if _, ok := source.Views[name]; !ok {
			report.ExtraViews = append(report.ExtraViews, name)
		}
	}
	slices.Sort(report.MissingViews)
	slices.Sort(report.ExtraViews)
	slices.Sort(report.ChangedViews)
	report.Reconciled = report.Reconciled && !report.ViewsDiffer()
	return report
}

type CutoverState string

const (
	StateReplicating      CutoverState = "replicating"
	StateCutoverCompleted CutoverState = "cutover_completed"
	StateRolledBack       CutoverState = "rolled_back"
)

type Checkpoint struct {
	LSN        string
	Lag        time.Duration
	RecordedAt time.Time
}

type CutoverMachine struct {
	mu             sync.Mutex
	id             string
	maxLag         time.Duration
	state          CutoverState
	checkpoints    []Checkpoint
	rollbackReason string
}

func NewCutoverMachine(id string, maxLag time.Duration) *CutoverMachine {
	return &CutoverMachine{
		id:     id,
		maxLag: maxLag,
		state:  StateReplicating,
	}
}

func (m *CutoverMachine) RecordCheckpoint(cp Checkpoint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checkpoints = append(m.checkpoints, cp)
}

func (m *CutoverMachine) LatestCheckpoint() (Checkpoint, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.checkpoints) == 0 {
		return Checkpoint{}, false
	}
	return m.checkpoints[len(m.checkpoints)-1], true
}

func (m *CutoverMachine) LagHealthy() bool {
	cp, ok := m.LatestCheckpoint()
	return ok && cp.Lag <= m.maxLag
}

func (m *CutoverMachine) Cutover() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state != StateReplicating {
		return fmt.Errorf("cannot cutover from state %s", m.state)
	}
	if len(m.checkpoints) == 0 {
		return errors.New("no replication checkpoint recorded")
	}
	latest := m.checkpoints[len(m.checkpoints)-1]
	if latest.Lag > m.maxLag {
		return fmt.Errorf("%w: %s > %s", ErrLagExceeded, latest.Lag, m.maxLag)
	}
	m.state = StateCutoverCompleted
	return nil
}

func (m *CutoverMachine) Rollback(reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(reason) == "" {
		return errors.New("rollback reason required")
	}
	if m.state == StateRolledBack {
		return errors.New("already rolled back")
	}
	m.state = StateRolledBack
	m.rollbackReason = reason
	return nil
}

func (m *CutoverMachine) State() CutoverState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func (m *CutoverMachine) RollbackReason() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rollbackReason
}
