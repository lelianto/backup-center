package config

import "testing"

func TestEnvPrecedence(t *testing.T) {
	const key = "ENV_PRECEDENCE_TEST"
	t.Setenv("BACKUP_"+key, "legacy")
	if got := Env(key); got != "legacy" {
		t.Fatalf("legacy setting = %q, want legacy", got)
	}
	t.Setenv("DBRAFT_"+key, "canonical")
	if got := Env(key); got != "canonical" {
		t.Fatalf("canonical setting = %q, want canonical", got)
	}
	t.Setenv("DBRAFT_"+key, "")
	if got := Env(key); got != "" {
		t.Fatalf("explicit empty canonical setting = %q, want empty", got)
	}
}
