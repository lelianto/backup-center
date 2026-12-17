package ecosystem

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPluginRegistryChecksumAndCompatibility(t *testing.T) {
	reg := NewPluginRegistry("1.2.0")
	binary := []byte("compiled-adapter-plugin-v1")
	sum := sha256.Sum256(binary)

	entry := PluginManifest{
		Name:            "dbraft-adapter-duckdb",
		Version:         "1.0.0",
		MinCoreVersion:  "1.0.0",
		MaxCoreVersion:  "1.9.9",
		SHA256:          hex.EncodeToString(sum[:]),
		TrustTier:       TrustCommunity,
		AdapterCategory: "embedded",
	}
	if err := reg.Register(entry); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if err := reg.VerifyBinary("dbraft-adapter-duckdb", binary); err != nil {
		t.Fatalf("VerifyBinary failed: %v", err)
	}
	// Tampered plugin binary must fail closed.
	if err := reg.VerifyBinary("dbraft-adapter-duckdb", []byte("tampered")); !errors.Is(err, ErrPluginChecksum) {
		t.Fatalf("expected ErrPluginChecksum, got %v", err)
	}
	// Incompatible core version must fail closed.
	incompat := entry
	incompat.Name = "future-plugin"
	incompat.MinCoreVersion = "2.0.0"
	if err := reg.Register(incompat); !errors.Is(err, ErrIncompatiblePlugin) {
		t.Fatalf("expected ErrIncompatiblePlugin, got %v", err)
	}
}

func TestIaCGenerators(t *testing.T) {
	spec := PolicySpec{
		Name:        "prod-postgres",
		Engine:      "postgres",
		Schedule:    "0 2 * * *",
		Destination: "s3-prod:backups/prod",
		Retention:   30,
	}
	tf, err := RenderTerraform(spec)
	if err != nil || !strings.Contains(tf, `resource "dbraft_backup_policy" "prod_postgres"`) {
		t.Fatalf("invalid terraform output: %v\n%s", err, tf)
	}
	k8s, err := RenderKubernetesCRD(spec)
	if err != nil || !strings.Contains(k8s, "apiVersion: dbraft.io/v1alpha1") || !strings.Contains(k8s, "kind: BackupPolicy") {
		t.Fatalf("invalid k8s CRD output: %v\n%s", err, k8s)
	}
	gha, err := RenderGitHubAction(spec)
	if err != nil || !strings.Contains(gha, "secrets.DBRAFT_AGE_RECIPIENT") {
		t.Fatalf("invalid GitHub Action output: %v\n%s", err, gha)
	}
}

func TestMCPServerScopedPermissionsAndDestructiveApproval(t *testing.T) {
	srv := NewMCPServer(MCPConfig{
		AllowedScopes: []string{"read", "backup", "destructive"},
		ApprovalToken: "approve-restore-20261216",
	})

	// List tools returns read, backup, and destructive tools.
	listResp := srv.HandleJSONRPC(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	var parsed struct {
		Result struct {
			Tools []MCPTool `json:"tools"`
		} `json:"result"`
		Error *RPCError `json:"error"`
	}
	if err := json.Unmarshal(listResp, &parsed); err != nil || parsed.Error != nil || len(parsed.Result.Tools) < 3 {
		t.Fatalf("unexpected tools/list response: %s", string(listResp))
	}

	// Destructive tool call WITHOUT approval token must fail closed.
	denyResp := srv.HandleJSONRPC(context.Background(), []byte(`{
		"jsonrpc":"2.0","id":2,"method":"tools/call",
		"params":{"name":"prune_retention","arguments":{"backup_ids":["bkp-1"]}}
	}`))
	if !strings.Contains(string(denyResp), "approval required") {
		t.Fatalf("expected approval denial, got: %s", string(denyResp))
	}

	// Destructive tool call WITH valid approval token succeeds.
	okResp := srv.HandleJSONRPC(context.Background(), []byte(`{
		"jsonrpc":"2.0","id":3,"method":"tools/call",
		"params":{"name":"prune_retention","arguments":{"backup_ids":["bkp-1"],"approval_token":"approve-restore-20261216"}}
	}`))
	if strings.Contains(string(okResp), `"error"`) {
		t.Fatalf("expected approved destructive call to succeed, got: %s", string(okResp))
	}
}
