package protection

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/dbraft/internal/storage"
)

func TestObjectLockEnforcesRetentionFailClosed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	vault := NewImmutableVault(storage.NewMemoryBackend("primary"))

	payload := []byte("age-ciphertext-1")
	sum := sha256.Sum256(payload)
	spec := storage.ObjectSpec{
		Key:        "bkp-001.age",
		SHA256:     hex.EncodeToString(sum[:]),
		Bytes:      int64(len(payload)),
		Encrypted:  true,
		Encryption: "age",
	}
	lock := LockPolicy{
		Mode:        LockCompliance,
		RetainUntil: now.Add(30 * 24 * time.Hour),
	}
	if err := vault.PutLocked(ctx, spec, bytes.NewReader(payload), lock); err != nil {
		t.Fatalf("PutLocked failed: %v", err)
	}

	// Premature deletion must be refused.
	if err := vault.DeleteAt(ctx, spec.Key, now.Add(24*time.Hour), false); !errors.Is(err, ErrObjectLocked) {
		t.Fatalf("expected ErrObjectLocked before retention expiry, got %v", err)
	}
	// Even governance bypass must NOT delete a Compliance-locked object.
	if err := vault.DeleteAt(ctx, spec.Key, now.Add(24*time.Hour), true); !errors.Is(err, ErrObjectLocked) {
		t.Fatalf("compliance lock must not allow bypass: %v", err)
	}
	// After retention expires, deletion succeeds.
	if err := vault.DeleteAt(ctx, spec.Key, now.Add(31*24*time.Hour), false); err != nil {
		t.Fatalf("expected delete after expiry, got %v", err)
	}
}

func TestMultiDestinationReplicationWithIndependentCredentials(t *testing.T) {
	ctx := context.Background()
	d1 := Destination{Name: "s3-primary", CredentialID: "cred-write-1", Backend: storage.NewMemoryBackend("s3")}
	d2 := Destination{Name: "r2-secondary", CredentialID: "cred-write-2", Backend: storage.NewMemoryBackend("r2")}

	payload := []byte("encrypted-multi-dest")
	sum := sha256.Sum256(payload)
	spec := storage.ObjectSpec{
		Key:        "multi-1.age",
		SHA256:     hex.EncodeToString(sum[:]),
		Bytes:      int64(len(payload)),
		Encrypted:  true,
		Encryption: "age",
	}

	// Shared credentials across destinations must fail closed when independent creds are required.
	shared := []Destination{d1, {Name: "r2-secondary", CredentialID: "cred-write-1", Backend: storage.NewMemoryBackend("r2")}}
	if _, err := ReplicateEncrypted(ctx, spec, payload, shared, true); !errors.Is(err, ErrSharedCredentials) {
		t.Fatalf("expected ErrSharedCredentials, got %v", err)
	}

	// Unencrypted payload must fail closed.
	plainSpec := spec
	plainSpec.Encrypted = false
	if _, err := ReplicateEncrypted(ctx, plainSpec, payload, []Destination{d1, d2}, true); !errors.Is(err, storage.ErrUnencryptedUpload) {
		t.Fatalf("expected ErrUnencryptedUpload, got %v", err)
	}

	// Valid multi-destination replication succeeds across both backends.
	res, err := ReplicateEncrypted(ctx, spec, payload, []Destination{d1, d2}, true)
	if err != nil {
		t.Fatalf("ReplicateEncrypted failed: %v", err)
	}
	if len(res.Succeeded) != 2 || len(res.Failed) != 0 {
		t.Fatalf("unexpected replication result: %+v", res)
	}
}

func TestDRDrillRPOTOAndComplianceEvidence(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	backupCreated := now.Add(-20 * time.Minute)

	runner := DrillRunner{
		Now: func() time.Time { return now },
		RestoreFunc: func(ctx context.Context, backupID string) error {
			if backupID == "corrupted-1" {
				return errors.New("checksum mismatch in isolated target")
			}
			return nil
		},
	}

	okReport, err := runner.RunDrill(ctx, DrillSpec{
		BackupID:     "bkp-healthy-1",
		BackupTime:   backupCreated,
		TargetRPO:    time.Hour,
		TargetRTO:    15 * time.Minute,
		SimulatedRTO: 2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("RunDrill failed: %v", err)
	}
	if !okReport.Passed || !okReport.RPOMet || !okReport.RTOMet {
		t.Fatalf("expected healthy drill report, got %+v", okReport)
	}

	// Simulated corruption must fail drill and raise alert.
	badReport, err := runner.RunDrill(ctx, DrillSpec{
		BackupID:   "corrupted-1",
		BackupTime: now.Add(-2 * time.Hour),
		TargetRPO:  time.Hour,
		TargetRTO:  15 * time.Minute,
	})
	if err != nil {
		t.Fatalf("expected drill report with failure status, got err=%v", err)
	}
	if badReport.Passed || badReport.RPOMet || len(badReport.Alerts) == 0 {
		t.Fatalf("expected failed drill with alerts, got %+v", badReport)
	}

	// Compliance evidence report must include explicit non-certification disclaimer.
	evidence := BuildComplianceEvidence("prod-core", []DrillReport{okReport, badReport}, true)
	if evidence.Summary.TotalDrills != 2 || evidence.Summary.PassedDrills != 1 {
		t.Fatalf("unexpected evidence summary: %+v", evidence.Summary)
	}
	if !strings.Contains(strings.ToLower(evidence.Disclaimer), "not a certification") {
		t.Fatalf("expected explicit non-certification disclaimer, got %q", evidence.Disclaimer)
	}
}
