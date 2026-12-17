// Package odrs implements Plan Utama 10: Open Data Resilience Standard (odrs/v1),
// providing a portable, openly documented backup manifest & recovery metadata format,
// cryptographic verification, legacy DBRaft interoperability, and federated recovery
// coordination with explicit trust boundaries.
package odrs

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/lelianto/dbraft/internal/remote"
)

const SpecVersion = "odrs/v1"

var (
	ErrInvalidManifest  = errors.New("invalid ODRS manifest")
	ErrInvalidSignature = errors.New("ODRS manifest signature verification failed")
	ErrUntrustedPeer    = errors.New("federated peer installation or signature is untrusted")
	ErrUntrustedOrigin  = errors.New("federated artifact URI is outside peer allowed origins")
)

type Artifact struct {
	URI    string `json:"uri"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
	Format string `json:"format"`
}

type Provenance struct {
	InstallationID string    `json:"installationId"`
	Tool           string    `json:"tool"`
	ToolVersion    string    `json:"toolVersion"`
	Engine         string    `json:"engine"`
	Provider       string    `json:"provider"`
	CapturedAt     time.Time `json:"capturedAt"`
}

type Encryption struct {
	Encrypted bool   `json:"encrypted"`
	Algorithm string `json:"algorithm"`
	KeyID     string `json:"keyId,omitempty"`
}

type Compatibility struct {
	MinEngineVersion string   `json:"minEngineVersion,omitempty"`
	MaxEngineVersion string   `json:"maxEngineVersion,omitempty"`
	Extensions       []string `json:"extensions,omitempty"`
	Exclusions       []string `json:"exclusions,omitempty"`
}

type Manifest struct {
	SpecVersion   string        `json:"specVersion"`
	ID            string        `json:"id"`
	Artifact      Artifact      `json:"artifact"`
	Provenance    Provenance    `json:"provenance"`
	Encryption    Encryption    `json:"encryption"`
	Dependencies  []string      `json:"dependencies,omitempty"`
	Compatibility Compatibility `json:"compatibility"`
	Signature     string        `json:"signature,omitempty"`
}

func (m Manifest) Validate() error {
	if m.SpecVersion != SpecVersion {
		return fmt.Errorf("%w: unsupported specVersion %q", ErrInvalidManifest, m.SpecVersion)
	}
	if strings.TrimSpace(m.ID) == "" || strings.TrimSpace(m.Artifact.URI) == "" ||
		m.Artifact.Bytes <= 0 || len(m.Artifact.SHA256) != 64 || strings.TrimSpace(m.Artifact.Format) == "" {
		return fmt.Errorf("%w: missing required artifact fields", ErrInvalidManifest)
	}
	if strings.TrimSpace(m.Provenance.Tool) == "" || strings.TrimSpace(m.Provenance.Engine) == "" || m.Provenance.CapturedAt.IsZero() {
		return fmt.Errorf("%w: missing required provenance fields", ErrInvalidManifest)
	}
	if !m.Encryption.Encrypted || strings.TrimSpace(m.Encryption.Algorithm) == "" {
		return fmt.Errorf("%w: ODRS v1 requires encrypted artifacts", ErrInvalidManifest)
	}
	return nil
}

func computeMAC(m Manifest, key []byte) (string, error) {
	if len(key) < 32 {
		return "", errors.New("ODRS signing key must be at least 32 bytes")
	}
	if err := m.Validate(); err != nil {
		return "", err
	}
	m.Signature = ""
	raw, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func Sign(m *Manifest, key []byte) error {
	sig, err := computeMAC(*m, key)
	if err != nil {
		return err
	}
	m.Signature = sig
	return nil
}

func VerifySignature(m Manifest, key []byte) error {
	expected, err := computeMAC(m, key)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected), []byte(m.Signature)) {
		return ErrInvalidSignature
	}
	return nil
}

// DecodeStrict parses an ODRS manifest rejecting unknown fields and trailing data.
func DecodeStrict(raw []byte) (Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Manifest{}, fmt.Errorf("%w: trailing data", ErrInvalidManifest)
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// FromLegacyManifest converts a DBRaft v1/v2 remote.Manifest to an ODRS v1 manifest.
func FromLegacyManifest(legacy remote.Manifest, engine, provider string) (Manifest, error) {
	id := legacy.Path
	if idx := strings.LastIndex(id, "/"); idx >= 0 {
		id = id[idx+1:]
	}
	id = strings.TrimSuffix(id, ".age")
	m := Manifest{
		SpecVersion: SpecVersion,
		ID:          id,
		Artifact: Artifact{
			URI:    legacy.Path,
			Bytes:  legacy.Bytes,
			SHA256: legacy.SHA256,
			Format: "dbraft-encrypted-archive",
		},
		Provenance: Provenance{
			InstallationID: "local",
			Tool:           "dbraft",
			ToolVersion:    fmt.Sprintf("legacy-v%d", legacy.Version),
			Engine:         engine,
			Provider:       provider,
			CapturedAt:     legacy.VerifiedAt,
		},
		Encryption: Encryption{
			Encrypted: true,
			Algorithm: "age",
			KeyID:     legacy.KeyID,
		},
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// ToLegacyManifest exports core fields of an ODRS v1 manifest to DBRaft remote.Manifest.
func ToLegacyManifest(m Manifest) remote.Manifest {
	version := 1
	if m.Encryption.KeyID != "" {
		version = 2
	}
	return remote.Manifest{
		Version:    version,
		KeyID:      m.Encryption.KeyID,
		Path:       m.Artifact.URI,
		Bytes:      m.Artifact.Bytes,
		SHA256:     m.Artifact.SHA256,
		VerifiedAt: m.Provenance.CapturedAt,
		Signature:  m.Signature,
	}
}

type PeerTrust struct {
	InstallationID string
	AllowedOrigins []string
	VerifyKey      []byte
}

// FederationCoordinator verifies manifests exchanged across independent DBRaft installations.
type FederationCoordinator struct {
	mu    sync.RWMutex
	peers map[string]PeerTrust
}

func NewFederationCoordinator() *FederationCoordinator {
	return &FederationCoordinator{peers: make(map[string]PeerTrust)}
}

func (f *FederationCoordinator) RegisterTrustedPeer(peer PeerTrust) error {
	if peer.InstallationID == "" || len(peer.VerifyKey) < 32 || len(peer.AllowedOrigins) == 0 {
		return errors.New("peer installationId, 32+ byte verifyKey, and allowedOrigins required")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := peer
	cp.VerifyKey = append([]byte(nil), peer.VerifyKey...)
	f.peers[peer.InstallationID] = cp
	return nil
}

func (f *FederationCoordinator) VerifyIncoming(ctx context.Context, m Manifest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.Validate(); err != nil {
		return err
	}
	f.mu.RLock()
	peer, ok := f.peers[m.Provenance.InstallationID]
	f.mu.RUnlock()
	if !ok {
		return ErrUntrustedPeer
	}
	if err := VerifySignature(m, peer.VerifyKey); err != nil {
		return ErrUntrustedPeer
	}
	allowed := false
	for _, prefix := range peer.AllowedOrigins {
		if strings.HasPrefix(m.Artifact.URI, prefix) {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("%w: %s", ErrUntrustedOrigin, m.Artifact.URI)
	}
	return nil
}
