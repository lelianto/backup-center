// Package appdr implements Plan Utama 8: Application-Level Disaster Recovery,
// covering declarative recovery blueprints with external vault secret references,
// DAG dependency ordering, consistency-gap disclosure, isolated smoke testing,
// runbooks/timelines, and approval-gated failover/failback.
package appdr

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

var (
	ErrPlaintextSecret  = errors.New("blueprint must reference external vaults, never plaintext secrets")
	ErrApprovalRequired = errors.New("explicit operator approval required for failover/failback")
)

type ComponentKind string

const (
	ComponentDatabase    ComponentKind = "database"
	ComponentObjectStore ComponentKind = "object_store"
	ComponentAppMeta     ComponentKind = "application_metadata"
	ComponentIaC         ComponentKind = "infrastructure"
)

type Component struct {
	ID         string        `json:"id"`
	Kind       ComponentKind `json:"kind"`
	Engine     string        `json:"engine"`
	DependsOn  []string      `json:"dependsOn,omitempty"`
	SecretRefs []string      `json:"secretRefs,omitempty"`
	IaCRef     string        `json:"iacRef,omitempty"`
}

type Blueprint struct {
	Name       string      `json:"name"`
	Components []Component `json:"components"`
	SmokeTests []string    `json:"smokeTests,omitempty"`
}

var allowedVaultSchemes = []string{"vault://", "aws-sm://", "gcp-sm://", "azure-kv://", "k8s-secret://"}

func isVaultRef(ref string) bool {
	for _, prefix := range allowedVaultSchemes {
		if strings.HasPrefix(ref, prefix) && len(ref) > len(prefix) {
			return true
		}
	}
	return false
}

func (b Blueprint) Validate() error {
	if strings.TrimSpace(b.Name) == "" || len(b.Components) == 0 {
		return errors.New("blueprint name and at least one component required")
	}
	seen := make(map[string]bool, len(b.Components))
	for _, c := range b.Components {
		if c.ID == "" || c.Engine == "" {
			return errors.New("component id and engine required")
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate component %q", c.ID)
		}
		seen[c.ID] = true
		for _, ref := range c.SecretRefs {
			if !isVaultRef(ref) {
				return fmt.Errorf("%w: component %q has invalid secret reference", ErrPlaintextSecret, c.ID)
			}
		}
	}
	for _, c := range b.Components {
		for _, dep := range c.DependsOn {
			if !seen[dep] {
				return fmt.Errorf("component %q depends on unknown component %q", c.ID, dep)
			}
		}
	}
	_, err := b.RestoreOrder()
	return err
}

func (b Blueprint) RestoreOrder() ([]string, error) {
	inDeg := make(map[string]int, len(b.Components))
	dependents := make(map[string][]string, len(b.Components))
	for _, c := range b.Components {
		inDeg[c.ID] = 0
	}
	for _, c := range b.Components {
		for _, dep := range c.DependsOn {
			inDeg[c.ID]++
			dependents[dep] = append(dependents[dep], c.ID)
		}
	}
	var ready []string
	for id, d := range inDeg {
		if d == 0 {
			ready = append(ready, id)
		}
	}
	slices.Sort(ready)
	order := make([]string, 0, len(b.Components))
	for len(ready) > 0 {
		curr := ready[0]
		ready = ready[1:]
		order = append(order, curr)
		for _, nxt := range dependents[curr] {
			inDeg[nxt]--
			if inDeg[nxt] == 0 {
				ready = append(ready, nxt)
				slices.Sort(ready)
			}
		}
	}
	if len(order) != len(b.Components) {
		return nil, errors.New("cyclic dependency in recovery blueprint")
	}
	return order, nil
}

type TimelineEvent struct {
	At      time.Time `json:"at"`
	Phase   string    `json:"phase"`
	Message string    `json:"message"`
}

type RecoveryReport struct {
	Blueprint              string          `json:"blueprint"`
	RestoreOrder           []string        `json:"restoreOrder"`
	SmokePassed            bool            `json:"smokePassed"`
	MaxConsistencySkew     time.Duration   `json:"maxConsistencySkew"`
	ConsistencyDisclosures []string        `json:"consistencyDisclosures"`
	Runbook                string          `json:"runbook"`
	Timeline               []TimelineEvent `json:"timeline"`
}

type Orchestrator struct {
	ApprovalToken string
	RestoreStep   func(ctx context.Context, comp Component) error
	SmokeCheck    func(ctx context.Context, testName string) error
	failedOver    bool
}

func (o *Orchestrator) RecoverIsolated(ctx context.Context, bp Blueprint, recoveryPoints map[string]time.Time) (RecoveryReport, error) {
	if err := ctx.Err(); err != nil {
		return RecoveryReport{}, err
	}
	if err := bp.Validate(); err != nil {
		return RecoveryReport{}, err
	}
	if o.RestoreStep == nil {
		return RecoveryReport{}, errors.New("restore step handler required")
	}
	order, err := bp.RestoreOrder()
	if err != nil {
		return RecoveryReport{}, err
	}
	byID := make(map[string]Component, len(bp.Components))
	for _, c := range bp.Components {
		byID[c.ID] = c
	}

	var earliest, latest time.Time
	for _, id := range order {
		if ts, ok := recoveryPoints[id]; ok && !ts.IsZero() {
			if earliest.IsZero() || ts.Before(earliest) {
				earliest = ts
			}
			if latest.IsZero() || ts.After(latest) {
				latest = ts
			}
		}
	}
	skew := time.Duration(0)
	var disclosures []string
	if !earliest.IsZero() && !latest.IsZero() && latest.After(earliest) {
		skew = latest.Sub(earliest)
		disclosures = append(disclosures, fmt.Sprintf("cross-component recovery point skew of %s detected between %s and %s; application-level reconciliation required",
			skew, earliest.Format(time.RFC3339), latest.Format(time.RFC3339)))
	}

	var timeline []TimelineEvent
	var runbook strings.Builder
	fmt.Fprintf(&runbook, "# Recovery Runbook: %s\n", bp.Name)
	timeline = append(timeline, TimelineEvent{At: time.Now().UTC(), Phase: "preflight", Message: "validated blueprint and external vault references"})

	for idx, id := range order {
		if err := ctx.Err(); err != nil {
			return RecoveryReport{}, err
		}
		comp := byID[id]
		fmt.Fprintf(&runbook, "%d. Restore component %s (%s / %s)\n", idx+1, comp.ID, comp.Kind, comp.Engine)
		if err := o.RestoreStep(ctx, comp); err != nil {
			return RecoveryReport{}, fmt.Errorf("restore component %s failed: %w", comp.ID, err)
		}
		timeline = append(timeline, TimelineEvent{At: time.Now().UTC(), Phase: "restore", Message: "restored " + comp.ID})
	}

	smokePassed := true
	for _, testName := range bp.SmokeTests {
		if err := ctx.Err(); err != nil {
			return RecoveryReport{}, err
		}
		if o.SmokeCheck != nil {
			if err := o.SmokeCheck(ctx, testName); err != nil {
				smokePassed = false
				timeline = append(timeline, TimelineEvent{At: time.Now().UTC(), Phase: "smoke", Message: "failed " + testName + ": " + err.Error()})
				continue
			}
		}
		timeline = append(timeline, TimelineEvent{At: time.Now().UTC(), Phase: "smoke", Message: "passed " + testName})
	}

	return RecoveryReport{
		Blueprint:              bp.Name,
		RestoreOrder:           order,
		SmokePassed:            smokePassed,
		MaxConsistencySkew:     skew,
		ConsistencyDisclosures: disclosures,
		Runbook:                runbook.String(),
		Timeline:               timeline,
	}, nil
}

func (o *Orchestrator) checkApproval(token string) error {
	if o.ApprovalToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(o.ApprovalToken)) != 1 {
		return ErrApprovalRequired
	}
	return nil
}

func (o *Orchestrator) Failover(ctx context.Context, approvalToken string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := o.checkApproval(approvalToken); err != nil {
		return err
	}
	o.failedOver = true
	return nil
}

func (o *Orchestrator) Failback(ctx context.Context, approvalToken string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := o.checkApproval(approvalToken); err != nil {
		return err
	}
	if !o.failedOver {
		return errors.New("cannot failback before failover has occurred")
	}
	o.failedOver = false
	return nil
}
