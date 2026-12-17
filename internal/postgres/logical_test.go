package postgres

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestBuildDumpArgsModesAndValidation(t *testing.T) {
	t.Run("full mode default", func(t *testing.T) {
		args, err := BuildDumpArgs(DumpOptions{Mode: ModeFull})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !slices.Contains(args, "--format=custom") || !slices.Contains(args, "--no-password") {
			t.Fatalf("expected custom format and --no-password, got %v", args)
		}
	})

	t.Run("data-only mode", func(t *testing.T) {
		args, err := BuildDumpArgs(DumpOptions{Mode: ModeDataOnly})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !slices.Contains(args, "--data-only") {
			t.Fatalf("expected --data-only, got %v", args)
		}
	})

	t.Run("schema-only mode with managed restrictions", func(t *testing.T) {
		args, err := BuildDumpArgs(DumpOptions{
			Mode:           ModeSchemaOnly,
			ManagedService: true,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--schema-only", "--no-owner", "--no-privileges"} {
			if !slices.Contains(args, want) {
				t.Fatalf("expected %s in %v", want, args)
			}
		}
	})

	t.Run("selective mode requires schemas or tables", func(t *testing.T) {
		if _, err := BuildDumpArgs(DumpOptions{Mode: ModeSelective}); err == nil {
			t.Fatal("expected error for selective mode without targets")
		}
		args, err := BuildDumpArgs(DumpOptions{
			Mode:          ModeSelective,
			Tables:        []string{"public.users", "public.orders"},
			ExcludeTables: []string{"public.audit_tmp"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		joined := strings.Join(args, " ")
		for _, want := range []string{"--strict-names", `--table="public"."users"`, `--table="public"."orders"`, `--exclude-table="public"."audit_tmp"`} {
			if !strings.Contains(joined, want) {
				t.Fatalf("expected %q in %q", want, joined)
			}
		}
	})

	t.Run("rejects unsafe identifiers and unknown modes", func(t *testing.T) {
		if _, err := BuildDumpArgs(DumpOptions{Schemas: []string{"public"}, Tables: []string{"public.users"}}); err == nil {
			t.Fatal("expected mixed schema and table selectors to be rejected")
		}
		if _, err := BuildDumpArgs(DumpOptions{Mode: "invalid"}); err == nil {
			t.Fatal("expected invalid mode error")
		}
		if _, err := BuildDumpArgs(DumpOptions{Mode: ModeSelective, Tables: []string{"users; DROP TABLE users"}}); err == nil {
			t.Fatal("expected unsafe table identifier rejection")
		}
		if _, err := BuildDumpArgs(DumpOptions{Mode: ModeSelective, Schemas: []string{"--file=/etc/passwd"}}); err == nil {
			t.Fatal("expected flag injection rejection")
		}
	})
}

func TestBuildRestoreArgsAndLimitations(t *testing.T) {
	t.Run("requires archive and clean empty target guard", func(t *testing.T) {
		if _, err := BuildRestoreArgs(RestoreOptions{}); err == nil {
			t.Fatal("expected missing archive error")
		}
		if _, err := BuildRestoreArgs(RestoreOptions{ArchivePath: "/tmp/a.dump", TargetVerifiedEmpty: false}); err == nil {
			t.Fatal("expected fail-closed non-empty target rejection")
		}
	})

	t.Run("builds safe pg_restore command for managed target", func(t *testing.T) {
		args, err := BuildRestoreArgs(RestoreOptions{
			ArchivePath:         "/tmp/a.dump",
			TargetVerifiedEmpty: true,
			ManagedService:      true,
			SingleTransaction:   true,
			Jobs:                4,
			Tables:              []string{"users"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"--no-password", "--exit-on-error", "--no-owner", "--no-privileges", "--single-transaction", "--jobs=4", "--table=users", "/tmp/a.dump"} {
			if !slices.Contains(args, want) {
				t.Fatalf("expected %s in %v", want, args)
			}
		}
	})

	t.Run("documents provider limitations", func(t *testing.T) {
		for _, provider := range []string{"supabase", "neon", "rds"} {
			lims := ProviderLimitations(provider)
			if len(lims) == 0 {
				t.Fatalf("expected documented limitations for %s", provider)
			}
		}
	})

	t.Run("restore runner fails closed on cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := Restore(ctx, RestoreOptions{ArchivePath: "/tmp/a.dump", TargetVerifiedEmpty: true})
		if err == nil {
			t.Fatal("expected error on cancelled context")
		}
	})
}
