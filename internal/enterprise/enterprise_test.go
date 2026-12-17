package enterprise

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func TestOrgPolicyInheritanceAndRegionalPrivateNetworking(t *testing.T) {
	orgPolicy := OrgPolicy{
		OrgID:                  "org-acme",
		MinRetentionDays:       30,
		RequireCMEK:            true,
		RequirePrivateEndpoint: true,
		AllowedRegions:         []string{"ap-southeast-1", "eu-central-1"},
	}

	// Project trying to weaken org policy must fail closed.
	weak := ProjectConfig{
		TenantID:        "tenant-1",
		RetentionDays:   7,
		UseCMEK:         false,
		PrivateEndpoint: false,
		Region:          "us-east-1",
	}
	violations := EvaluateOrgPolicy(orgPolicy, weak)
	if len(violations) != 4 {
		t.Fatalf("expected 4 org policy violations, got %d: %v", len(violations), violations)
	}

	compliant := ProjectConfig{
		TenantID:        "tenant-1",
		RetentionDays:   45,
		UseCMEK:         true,
		PrivateEndpoint: true,
		Region:          "ap-southeast-1",
	}
	if v := EvaluateOrgPolicy(orgPolicy, compliant); len(v) != 0 {
		t.Fatalf("expected compliant config, got violations: %v", v)
	}
}

func TestSSOVerificationAndCMEKTenantIsolation(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	verifier := SSOVerifier{
		TrustedIssuer: "https://idp.acme.example",
		Audience:      "dbraft-enterprise",
		Now:           func() time.Time { return now },
	}
	// Expired assertion fails closed.
	if err := verifier.Verify(SSOAssertion{
		Issuer:    "https://idp.acme.example",
		Audience:  "dbraft-enterprise",
		Subject:   "alice@acme.example",
		TenantID:  "tenant-a",
		Groups:    []string{"db-admins"},
		ExpiresAt: now.Add(-time.Minute),
	}); !errors.Is(err, ErrInvalidSSO) {
		t.Fatalf("expected ErrInvalidSSO for expired token, got %v", err)
	}

	// Valid assertion succeeds.
	if err := verifier.Verify(SSOAssertion{
		Issuer:    "https://idp.acme.example",
		Audience:  "dbraft-enterprise",
		Subject:   "alice@acme.example",
		TenantID:  "tenant-a",
		Groups:    []string{"db-admins"},
		ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("valid SSO rejected: %v", err)
	}

	// CMEK wrap/unwrap enforces tenant AAD binding (cross-tenant unwrap fails closed).
	kms := NewLocalCMEKProvider()
	if err := kms.RegisterKey("tenant-a", "cmek-a-1", bytes.Repeat([]byte{0x42}, 32)); err != nil {
		t.Fatalf("register key: %v", err)
	}
	dek := []byte("age-secret-data-encryption-key-32")
	wrapped, err := kms.Wrap(context.Background(), "tenant-a", "cmek-a-1", dek)
	if err != nil {
		t.Fatalf("Wrap failed: %v", err)
	}
	if _, err := kms.Unwrap(context.Background(), "tenant-b", wrapped); !errors.Is(err, ErrTenantIsolation) {
		t.Fatalf("expected cross-tenant ErrTenantIsolation, got %v", err)
	}
	unwrapped, err := kms.Unwrap(context.Background(), "tenant-a", wrapped)
	if err != nil || !bytes.Equal(unwrapped, dek) {
		t.Fatalf("unwrap mismatch: err=%v", err)
	}
}

func TestFleetSLOAndCapacityPlanning(t *testing.T) {
	slo := EvaluateFleetSLO(SLOMetrics{
		TotalJobs:       100,
		SucceededJobs:   99,
		RPOMetCount:     99,
		RTOMetCount:     98,
		TargetSuccess:   0.99,
		TargetRPOCompliance: 0.98,
	})
	if !slo.Healthy || slo.SuccessRate != 0.99 {
		t.Fatalf("unexpected SLO report: %+v", slo)
	}

	capPlan := PlanCapacity(CapacityInput{
		CurrentBytes:      100 * 1024 * 1024 * 1024,
		MonthlyGrowthRate: 0.15,
		MonthsHorizon:     12,
		RetentionCopies:   30,
	})
	if capPlan.ProjectedStorageBytes <= capPlan.CurrentBytes {
		t.Fatalf("expected positive storage growth projection: %+v", capPlan)
	}
}
