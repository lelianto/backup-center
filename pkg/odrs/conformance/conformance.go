// Package conformance provides independent conformance tests for the
// Open Data Resilience Standard (odrs/v1).
package conformance

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/dbraft/pkg/odrs"
)

func RunManifestConformanceSuite(t *testing.T) {
	t.Helper()
	key := []byte(strings.Repeat("k", 32))
	base := odrs.Manifest{
		SpecVersion: odrs.SpecVersion,
		ID:          "conformance-001",
		Artifact: odrs.Artifact{
			URI:    "s3-bucket:backups/conformance-001.age",
			Bytes:  2048,
			SHA256: strings.Repeat("c", 64),
			Format: "pg_dump-custom",
		},
		Provenance: odrs.Provenance{
			InstallationID: "independent-impl-1",
			Tool:           "reference-tool",
			ToolVersion:    "1.0.0",
			Engine:         "postgresql",
			Provider:       "self-hosted",
			CapturedAt:     time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		},
		Encryption: odrs.Encryption{
			Encrypted: true,
			Algorithm: "age",
			KeyID:     "key-1",
		},
		Compatibility: odrs.Compatibility{
			MinEngineVersion: "15",
			Extensions:       []string{"pgcrypto"},
			Exclusions:       []string{"cluster superuser roles"},
		},
	}

	t.Run("sign_serialize_decode_verify", func(t *testing.T) {
		m := base
		if err := odrs.Sign(&m, key); err != nil {
			t.Fatalf("Sign failed: %v", err)
		}
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("Marshal failed: %v", err)
		}
		decoded, err := odrs.DecodeStrict(raw)
		if err != nil {
			t.Fatalf("DecodeStrict failed: %v", err)
		}
		if err := odrs.VerifySignature(decoded, key); err != nil {
			t.Fatalf("VerifySignature failed: %v", err)
		}
	})

	t.Run("rejects_unencrypted_manifest", func(t *testing.T) {
		m := base
		m.Encryption.Encrypted = false
		if err := m.Validate(); !errors.Is(err, odrs.ErrInvalidManifest) {
			t.Fatalf("expected ErrInvalidManifest for unencrypted artifact, got %v", err)
		}
	})

	t.Run("rejects_tampered_manifest", func(t *testing.T) {
		m := base
		_ = odrs.Sign(&m, key)
		m.Artifact.Bytes = 9999
		if err := odrs.VerifySignature(m, key); !errors.Is(err, odrs.ErrInvalidSignature) {
			t.Fatalf("expected ErrInvalidSignature on tampered manifest, got %v", err)
		}
	})

	t.Run("rejects_unknown_fields", func(t *testing.T) {
		raw := []byte(`{"specVersion":"odrs/v1","id":"x","unknownField":true}`)
		if _, err := odrs.DecodeStrict(raw); !errors.Is(err, odrs.ErrInvalidManifest) {
			t.Fatalf("expected ErrInvalidManifest for unknown field, got %v", err)
		}
	})
}
