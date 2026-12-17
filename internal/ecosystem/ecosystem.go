// Package ecosystem implements Plan Utama 5: Open Ecosystem, covering
// the verified plugin registry, IaC/CI generators (Terraform, Kubernetes CRD,
// GitHub Actions), and an approval-gated JSON-RPC 2.0 MCP server.
package ecosystem

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrPluginChecksum     = errors.New("plugin binary SHA-256 checksum mismatch")
	ErrIncompatiblePlugin = errors.New("plugin is incompatible with this DBRaft core version")
)

type TrustTier string

const (
	TrustOfficial  TrustTier = "official"
	TrustVerified  TrustTier = "verified"
	TrustCommunity TrustTier = "community"
)

type PluginManifest struct {
	Name            string    `json:"name"`
	Version         string    `json:"version"`
	MinCoreVersion  string    `json:"minCoreVersion"`
	MaxCoreVersion  string    `json:"maxCoreVersion"`
	SHA256          string    `json:"sha256"`
	TrustTier       TrustTier `json:"trustTier"`
	AdapterCategory string    `json:"adapterCategory"`
}

type PluginRegistry struct {
	mu          sync.RWMutex
	coreVersion string
	plugins     map[string]PluginManifest
}

func NewPluginRegistry(coreVersion string) *PluginRegistry {
	return &PluginRegistry{coreVersion: coreVersion, plugins: make(map[string]PluginManifest)}
}

func parseSemver(v string) ([3]int, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return [3]int{}, fmt.Errorf("invalid semver %q", v)
	}
	var out [3]int
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, fmt.Errorf("invalid semver %q", v)
		}
		out[i] = n
	}
	return out, nil
}

func compareSemver(a, b [3]int) int {
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func (r *PluginRegistry) Register(m PluginManifest) error {
	if m.Name == "" || len(m.SHA256) != 64 {
		return errors.New("plugin name and 64-char sha256 required")
	}
	coreV, err := parseSemver(r.coreVersion)
	if err != nil {
		return err
	}
	minV, err := parseSemver(m.MinCoreVersion)
	if err != nil {
		return err
	}
	maxV, err := parseSemver(m.MaxCoreVersion)
	if err != nil {
		return err
	}
	if compareSemver(coreV, minV) < 0 || compareSemver(coreV, maxV) > 0 {
		return fmt.Errorf("%w: core=%s supported=[%s,%s]", ErrIncompatiblePlugin, r.coreVersion, m.MinCoreVersion, m.MaxCoreVersion)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plugins[m.Name] = m
	return nil
}

func (r *PluginRegistry) VerifyBinary(name string, binary []byte) error {
	r.mu.RLock()
	m, ok := r.plugins[name]
	r.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin %q not registered", name)
	}
	sum := sha256.Sum256(binary)
	if hex.EncodeToString(sum[:]) != m.SHA256 {
		return fmt.Errorf("%w: %s", ErrPluginChecksum, name)
	}
	return nil
}

func (r *PluginRegistry) List() []PluginManifest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]PluginManifest, 0, len(r.plugins))
	for _, m := range r.plugins {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b PluginManifest) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// IaC & CI integration generators.
type PolicySpec struct {
	Name        string
	Engine      string
	Schedule    string
	Destination string
	Retention   int
}

func sanitizeIdentifier(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, s)
}

func RenderTerraform(spec PolicySpec) (string, error) {
	if spec.Name == "" || spec.Engine == "" || spec.Destination == "" || spec.Retention < 1 {
		return "", errors.New("valid policy spec required")
	}
	id := sanitizeIdentifier(spec.Name)
	return fmt.Sprintf(`resource "dbraft_backup_policy" %q {
  name           = %q
  engine         = %q
  schedule       = %q
  destination    = %q
  retention_days = %d
  encrypted_only = true
}
`, id, spec.Name, spec.Engine, spec.Schedule, spec.Destination, spec.Retention), nil
}

func RenderKubernetesCRD(spec PolicySpec) (string, error) {
	if spec.Name == "" || spec.Engine == "" || spec.Destination == "" || spec.Retention < 1 {
		return "", errors.New("valid policy spec required")
	}
	return fmt.Sprintf(`apiVersion: dbraft.io/v1alpha1
kind: BackupPolicy
metadata:
  name: %s
spec:
  engine: %s
  schedule: %q
  destination: %q
  retentionDays: %d
  encryptedOnly: true
`, spec.Name, spec.Engine, spec.Schedule, spec.Destination, spec.Retention), nil
}

func RenderGitHubAction(spec PolicySpec) (string, error) {
	if spec.Name == "" || spec.Engine == "" || spec.Destination == "" {
		return "", errors.New("valid policy spec required")
	}
	return fmt.Sprintf(`name: dbraft-backup-%s
on:
  schedule:
    - cron: %q
  workflow_dispatch:
jobs:
  backup:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Run encrypted DBRaft backup
        env:
          DBRAFT_AGE_RECIPIENT: ${{ secrets.DBRAFT_AGE_RECIPIENT }}
          DBRAFT_REMOTE: %q
        run: dbraft backup -source %s
`, spec.Name, spec.Schedule, spec.Destination, spec.Engine), nil
}

// MCP Server with scoped permissions and mandatory approval for destructive actions.
type MCPConfig struct {
	AllowedScopes []string
	ApprovalToken string
}

type MCPTool struct {
	Name        string `json:"name"`
	Scope       string `json:"scope"`
	Destructive bool   `json:"destructive"`
	Description string `json:"description"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type MCPServer struct {
	cfg   MCPConfig
	tools []MCPTool
}

func NewMCPServer(cfg MCPConfig) *MCPServer {
	return &MCPServer{
		cfg: cfg,
		tools: []MCPTool{
			{Name: "list_backups", Scope: "read", Destructive: false, Description: "List verified backup manifests in remote catalog"},
			{Name: "run_backup", Scope: "backup", Destructive: false, Description: "Trigger an encrypted backup execution"},
			{Name: "prune_retention", Scope: "destructive", Destructive: true, Description: "Delete verified expired backups (requires explicit approval token)"},
			{Name: "restore_database", Scope: "destructive", Destructive: true, Description: "Restore archive into verified empty database (requires explicit approval token)"},
		},
	}
}

func (s *MCPServer) HandleJSONRPC(ctx context.Context, payload []byte) []byte {
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      any             `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(payload, &req); err != nil {
		return marshalRPC(nil, nil, &RPCError{Code: -32700, Message: "parse error"})
	}
	if err := ctx.Err(); err != nil {
		return marshalRPC(req.ID, nil, &RPCError{Code: -32000, Message: "request cancelled"})
	}
	switch req.Method {
	case "initialize":
		return marshalRPC(req.ID, map[string]any{
			"protocolVersion": "2024-11-05",
			"serverInfo":      map[string]string{"name": "dbraft-mcp", "version": "1.0.0"},
		}, nil)
	case "tools/list":
		allowed := make([]MCPTool, 0)
		for _, t := range s.tools {
			if slices.Contains(s.cfg.AllowedScopes, t.Scope) {
				allowed = append(allowed, t)
			}
		}
		return marshalRPC(req.ID, map[string]any{"tools": allowed}, nil)
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return marshalRPC(req.ID, nil, &RPCError{Code: -32602, Message: "invalid params"})
		}
		var found *MCPTool
		for i := range s.tools {
			if s.tools[i].Name == p.Name {
				found = &s.tools[i]
				break
			}
		}
		if found == nil {
			return marshalRPC(req.ID, nil, &RPCError{Code: -32601, Message: "unknown tool"})
		}
		if !slices.Contains(s.cfg.AllowedScopes, found.Scope) {
			return marshalRPC(req.ID, nil, &RPCError{Code: -32001, Message: "insufficient scope"})
		}
		if found.Destructive {
			tok, _ := p.Arguments["approval_token"].(string)
			if s.cfg.ApprovalToken == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.ApprovalToken)) != 1 {
				return marshalRPC(req.ID, nil, &RPCError{Code: -32003, Message: "explicit approval required for destructive operation"})
			}
		}
		return marshalRPC(req.ID, map[string]any{
			"tool":   found.Name,
			"status": "accepted",
		}, nil)
	default:
		return marshalRPC(req.ID, nil, &RPCError{Code: -32601, Message: "method not found"})
	}
}

func marshalRPC(id any, result any, rpcErr *RPCError) []byte {
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
	}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	b, _ := json.Marshal(resp)
	return b
}
