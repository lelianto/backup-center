// Package enterprise implements Plan Utama 9: Enterprise & Managed Resilience,
// preserving the open-source execution plane while adding organization policy
// enforcement, SSO assertion validation, CMEK AES-256-GCM tenant-bound envelope
// encryption, fleet SLO tracking, and capacity planning.
package enterprise

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidSSO      = errors.New("invalid or expired SSO assertion")
	ErrTenantIsolation = errors.New("cross-tenant cryptographic key access denied")
)

type OrgPolicy struct {
	OrgID                  string   `json:"orgId"`
	MinRetentionDays       int      `json:"minRetentionDays"`
	RequireCMEK            bool     `json:"requireCmek"`
	RequirePrivateEndpoint bool     `json:"requirePrivateEndpoint"`
	AllowedRegions         []string `json:"allowedRegions"`
}

type ProjectConfig struct {
	TenantID        string `json:"tenantId"`
	RetentionDays   int    `json:"retentionDays"`
	UseCMEK         bool   `json:"useCmek"`
	PrivateEndpoint bool   `json:"privateEndpoint"`
	Region          string `json:"region"`
}

func EvaluateOrgPolicy(policy OrgPolicy, cfg ProjectConfig) []string {
	var violations []string
	if cfg.RetentionDays < policy.MinRetentionDays {
		violations = append(violations, fmt.Sprintf("retention %d days is below organization minimum %d days", cfg.RetentionDays, policy.MinRetentionDays))
	}
	if policy.RequireCMEK && !cfg.UseCMEK {
		violations = append(violations, "organization requires customer-managed encryption keys (CMEK)")
	}
	if policy.RequirePrivateEndpoint && !cfg.PrivateEndpoint {
		violations = append(violations, "organization requires private networking endpoints")
	}
	if len(policy.AllowedRegions) > 0 && !slices.Contains(policy.AllowedRegions, cfg.Region) {
		violations = append(violations, fmt.Sprintf("region %q is outside organization allowed regions %v", cfg.Region, policy.AllowedRegions))
	}
	return violations
}

type SSOAssertion struct {
	Issuer    string
	Audience  string
	Subject   string
	TenantID  string
	Groups    []string
	ExpiresAt time.Time
}

type SSOVerifier struct {
	TrustedIssuer string
	Audience      string
	Now           func() time.Time
}

func (v SSOVerifier) Verify(a SSOAssertion) error {
	nowFn := v.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	if strings.TrimSpace(a.Issuer) == "" || a.Issuer != v.TrustedIssuer {
		return fmt.Errorf("%w: untrusted issuer", ErrInvalidSSO)
	}
	if strings.TrimSpace(a.Audience) == "" || a.Audience != v.Audience {
		return fmt.Errorf("%w: audience mismatch", ErrInvalidSSO)
	}
	if strings.TrimSpace(a.Subject) == "" || strings.TrimSpace(a.TenantID) == "" {
		return fmt.Errorf("%w: missing subject or tenant", ErrInvalidSSO)
	}
	if a.ExpiresAt.IsZero() || !a.ExpiresAt.After(nowFn()) {
		return fmt.Errorf("%w: assertion expired", ErrInvalidSSO)
	}
	return nil
}

// WrappedDEK represents a data encryption key wrapped under a tenant-bound CMEK.
type WrappedDEK struct {
	KeyID      string `json:"keyId"`
	TenantID   string `json:"tenantId"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

type cmekEntry struct {
	tenantID string
	key      []byte
}

// LocalCMEKProvider implements AES-256-GCM envelope key wrapping with tenant AAD binding.
type LocalCMEKProvider struct {
	mu   sync.RWMutex
	keys map[string]cmekEntry
}

func NewLocalCMEKProvider() *LocalCMEKProvider {
	return &LocalCMEKProvider{keys: make(map[string]cmekEntry)}
}

func (p *LocalCMEKProvider) RegisterKey(tenantID, keyID string, key32 []byte) error {
	if tenantID == "" || keyID == "" || len(key32) != 32 {
		return errors.New("tenantID, keyID, and 32-byte AES-256 key required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cp := append([]byte(nil), key32...)
	p.keys[keyID] = cmekEntry{tenantID: tenantID, key: cp}
	return nil
}

func (p *LocalCMEKProvider) Wrap(ctx context.Context, tenantID, keyID string, plaintext []byte) (WrappedDEK, error) {
	if err := ctx.Err(); err != nil {
		return WrappedDEK{}, err
	}
	p.mu.RLock()
	entry, ok := p.keys[keyID]
	p.mu.RUnlock()
	if !ok {
		return WrappedDEK{}, errors.New("unknown CMEK key ID")
	}
	if entry.tenantID != tenantID {
		return WrappedDEK{}, ErrTenantIsolation
	}
	block, err := aes.NewCipher(entry.key)
	if err != nil {
		return WrappedDEK{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return WrappedDEK{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return WrappedDEK{}, err
	}
	aad := []byte("dbraft-cmek:" + tenantID + ":" + keyID)
	ct := gcm.Seal(nil, nonce, plaintext, aad)
	return WrappedDEK{
		KeyID:      keyID,
		TenantID:   tenantID,
		Nonce:      nonce,
		Ciphertext: ct,
	}, nil
}

func (p *LocalCMEKProvider) Unwrap(ctx context.Context, tenantID string, wrapped WrappedDEK) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if wrapped.TenantID != tenantID {
		return nil, ErrTenantIsolation
	}
	p.mu.RLock()
	entry, ok := p.keys[wrapped.KeyID]
	p.mu.RUnlock()
	if !ok {
		return nil, errors.New("unknown CMEK key ID")
	}
	if entry.tenantID != tenantID {
		return nil, ErrTenantIsolation
	}
	block, err := aes.NewCipher(entry.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	aad := []byte("dbraft-cmek:" + tenantID + ":" + wrapped.KeyID)
	pt, err := gcm.Open(nil, wrapped.Nonce, wrapped.Ciphertext, aad)
	if err != nil {
		return nil, ErrTenantIsolation
	}
	return pt, nil
}

type SLOMetrics struct {
	TotalJobs           int
	SucceededJobs       int
	RPOMetCount         int
	RTOMetCount         int
	TargetSuccess       float64
	TargetRPOCompliance float64
}

type SLOReport struct {
	Healthy       bool    `json:"healthy"`
	SuccessRate   float64 `json:"successRate"`
	RPOCompliance float64 `json:"rpoCompliance"`
	RTOCompliance float64 `json:"rtoCompliance"`
	ErrorBudget   float64 `json:"errorBudgetRemaining"`
}

func EvaluateFleetSLO(m SLOMetrics) SLOReport {
	if m.TotalJobs <= 0 {
		return SLOReport{Healthy: false}
	}
	success := float64(m.SucceededJobs) / float64(m.TotalJobs)
	rpo := float64(m.RPOMetCount) / float64(m.TotalJobs)
	rto := float64(m.RTOMetCount) / float64(m.TotalJobs)
	allowedErr := 1.0 - m.TargetSuccess
	actualErr := 1.0 - success
	budget := 0.0
	if allowedErr > 0 {
		budget = math.Max(0, (allowedErr-actualErr)/allowedErr)
	}
	return SLOReport{
		Healthy:       success >= m.TargetSuccess && rpo >= m.TargetRPOCompliance,
		SuccessRate:   math.Round(success*10000) / 10000,
		RPOCompliance: math.Round(rpo*10000) / 10000,
		RTOCompliance: math.Round(rto*10000) / 10000,
		ErrorBudget:   math.Round(budget*10000) / 10000,
	}
}

type CapacityInput struct {
	CurrentBytes      int64
	MonthlyGrowthRate float64
	MonthsHorizon     int
	RetentionCopies   int
}

type CapacityPlan struct {
	CurrentBytes          int64 `json:"currentBytes"`
	ProjectedSingleBytes  int64 `json:"projectedSingleBytes"`
	ProjectedStorageBytes int64 `json:"projectedStorageBytes"`
}

func PlanCapacity(in CapacityInput) CapacityPlan {
	factor := math.Pow(1.0+in.MonthlyGrowthRate, float64(max(0, in.MonthsHorizon)))
	single := int64(math.Ceil(float64(in.CurrentBytes) * factor))
	copies := max(1, in.RetentionCopies)
	return CapacityPlan{
		CurrentBytes:          in.CurrentBytes,
		ProjectedSingleBytes:  single,
		ProjectedStorageBytes: single * int64(copies),
	}
}
