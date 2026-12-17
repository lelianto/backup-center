package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRoadmapCLICommands(t *testing.T) {
	t.Run("adapters command lists all 27 universal adapters", func(t *testing.T) {
		var out bytes.Buffer
		if err := runRoadmapCommand("adapters", nil, &out); err != nil {
			t.Fatalf("adapters command failed: %v", err)
		}
		var names []string
		if err := json.Unmarshal(out.Bytes(), &names); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if len(names) < 27 {
			t.Fatalf("expected at least 27 universal adapters, got %d", len(names))
		}
	})

	t.Run("scope command outputs P0/P1/P2 object matrix", func(t *testing.T) {
		var out bytes.Buffer
		if err := runRoadmapCommand("scope", nil, &out); err != nil {
			t.Fatalf("scope command failed: %v", err)
		}
		if !strings.Contains(out.String(), "rls_policy") || !strings.Contains(out.String(), "wal_pitr") {
			t.Fatalf("missing expected scope entries: %s", out.String())
		}
	})

	t.Run("migrate-check evaluates provider compatibility dry-run", func(t *testing.T) {
		var out bytes.Buffer
		if err := runRoadmapCommand("migrate-check", []string{"-source", "supabase", "-target", "neon"}, &out); err != nil {
			t.Fatalf("migrate-check failed: %v", err)
		}
		if !strings.Contains(out.String(), `"dryRun":true`) {
			t.Fatalf("expected dryRun report: %s", out.String())
		}
	})

	t.Run("iac generates terraform, k8s, and github actions", func(t *testing.T) {
		for _, target := range []string{"terraform", "k8s", "github-actions"} {
			var out bytes.Buffer
			if err := runRoadmapCommand("iac", []string{"-format", target, "-name", "prod-db", "-engine", "postgres", "-destination", "s3:backups"}, &out); err != nil {
				t.Fatalf("iac %s failed: %v", target, err)
			}
			if out.Len() == 0 {
				t.Fatalf("empty iac output for %s", target)
			}
		}
	})

	t.Run("odrs-spec prints versioned spec metadata", func(t *testing.T) {
		var out bytes.Buffer
		if err := runRoadmapCommand("odrs-spec", nil, &out); err != nil {
			t.Fatalf("odrs-spec failed: %v", err)
		}
		if !strings.Contains(out.String(), "odrs/v1") {
			t.Fatalf("expected odrs/v1 in output: %s", out.String())
		}
	})

	t.Run("mcp-check executes read-only tools/list JSON-RPC", func(t *testing.T) {
		var out bytes.Buffer
		if err := runRoadmapCommand("mcp-check", nil, &out); err != nil {
			t.Fatalf("mcp-check failed: %v", err)
		}
		if !strings.Contains(out.String(), "list_backups") {
			t.Fatalf("expected MCP tools list, got %s", out.String())
		}
	})
}
