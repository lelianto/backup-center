package odrs_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/dbraft/internal/remote"
	"github.com/lelianto/dbraft/pkg/odrs"
	"github.com/lelianto/dbraft/pkg/odrs/conformance"
)

func TestODRSConformanceSuite(t *testing.T) {
	conformance.RunManifestConformanceSuite(t)
}

func TestLegacyDBRaftInterop(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	legacy := remote.Manifest{
		Version:    2,
		KeyID:      "k-2026",
		Path:       "s3-prod:backups/pg-1.age",
		Bytes:      4096,
		SHA256:     strings.Repeat("a", 64),
		VerifiedAt: now,
		Signature:  "legacy-sig",
	}
	m, err := odrs.FromLegacyManifest(legacy, "postgresql", "neon")
	if err != nil {
		t.Fatalf("FromLegacyManifest failed: %v", err)
	}
	if m.SpecVersion != odrs.SpecVersion || m.Artifact.SHA256 != legacy.SHA256 || !m.Encryption.Encrypted {
		t.Fatalf("unexpected ODRS manifest: %+v", m)
	}
	back := odrs.ToLegacyManifest(m)
	if back.Path != legacy.Path || back.SHA256 != legacy.SHA256 || back.Bytes != legacy.Bytes {
		t.Fatalf("round-trip legacy mismatch: %+v", back)
	}
}

func TestFederatedRecoveryTrustBoundaries(t *testing.T) {
	keyPeerA := []byte(strings.Repeat("A", 32))
	keyUntrusted := []byte(strings.Repeat("X", 32))

	fed := odrs.NewFederationCoordinator()
	if err := fed.RegisterTrustedPeer(odrs.PeerTrust{
		InstallationID: "dc-singapore",
		AllowedOrigins: []string{"s3-sg:"},
		VerifyKey:      keyPeerA,
	}); err != nil {
		t.Fatalf("RegisterTrustedPeer failed: %v", err)
	}

	m := odrs.Manifest{
		SpecVersion: odrs.SpecVersion,
		ID:          "bkp-fed-1",
		Artifact: odrs.Artifact{
			URI:    "s3-sg:prod/bkp-fed-1.age",
			Bytes:  1024,
			SHA256: strings.Repeat("b", 64),
			Format: "pg_dump-custom",
		},
		Provenance: odrs.Provenance{
			InstallationID: "dc-singapore",
			Tool:           "dbraft",
			ToolVersion:    "1.0.0",
			Engine:         "postgresql",
			Provider:       "self-hosted",
			CapturedAt:     time.Now().UTC(),
		},
		Encryption: odrs.Encryption{
			Encrypted: true,
			Algorithm: "age",
			KeyID:     "k-sg-1",
		},
		Compatibility: odrs.Compatibility{
			MinEngineVersion: "16",
		},
	}

	// Signed by untrusted key must fail closed.
	bad := m
	if err := odrs.Sign(&bad, keyUntrusted); err != nil {
		t.Fatalf("sign bad: %v", err)
	}
	if err := fed.VerifyIncoming(context.Background(), bad); !errors.Is(err, odrs.ErrUntrustedPeer) {
		t.Fatalf("expected ErrUntrustedPeer, got %v", err)
	}

	// Signed by trusted peer with disallowed storage origin must fail closed.
	wrongOrigin := m
	wrongOrigin.Artifact.URI = "s3-evil:prod/bkp-fed-1.age"
	_ = odrs.Sign(&wrongOrigin, keyPeerA)
	if err := fed.VerifyIncoming(context.Background(), wrongOrigin); !errors.Is(err, odrs.ErrUntrustedOrigin) {
		t.Fatalf("expected ErrUntrustedOrigin, got %v", err)
	}

	// Valid trusted peer and origin passes federated verification.
	if err := odrs.Sign(&m, keyPeerA); err != nil {
		t.Fatalf("sign valid: %v", err)
	}
	if err := fed.VerifyIncoming(context.Background(), m); err != nil {
		t.Fatalf("expected trusted federated manifest to verify, got %v", err)
	}
}
