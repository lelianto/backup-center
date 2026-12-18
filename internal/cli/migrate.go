package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/lelianto/dbraft/internal/portability"
	"github.com/lelianto/dbraft/internal/postgres"
)

func runMigrate(args []string) error {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	target := flags.String("target-db", "", "existing empty PostgreSQL target database")
	policyFile := flags.String("mask-policy", "", "JSON file describing columns to mask before migration")
	checkpoint := flags.String("checkpoint-dir", "", "private checkpoint directory (new unless resuming)")
	resume := flags.Bool("resume", false, "resume the migration in -checkpoint-dir")
	timeout := flags.Duration("timeout", time.Hour, "deadline for the migration")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *target == "" || *policyFile == "" || *timeout <= 0 {
		return errors.New("migrate requires -target-db, -mask-policy, and a positive -timeout")
	}
	if *resume && *checkpoint == "" {
		return errors.New("-resume requires -checkpoint-dir")
	}
	for _, tool := range []string{"pg_dump", "pg_restore", "psql"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("migrate requires %s on PATH: %w", tool, err)
		}
	}
	policy, err := readMigrationPolicy(*policyFile)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	plan := migrationConfig(*target, *checkpoint, policy)
	plan.Resume = *resume
	report, err := portability.MigratePostgres(ctx, plan)
	if err != nil {
		if len(report.Diff.MissingTables)+len(report.Diff.ExtraTables)+len(report.Diff.MismatchedTables) > 0 || report.Diff.ViewsDiffer() {
			_ = json.NewEncoder(os.Stderr).Encode(report.Diff)
		}
		if report.Committed {
			return fmt.Errorf("target migration committed, but migration finalization failed: %w", err)
		}
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}

func migrationConfig(target, checkpoint string, policy portability.MaskingPolicy) portability.PostgresMigration {
	return portability.PostgresMigration{
		Source:        postgres.Connection{Database: os.Getenv("PGDATABASE")},
		Scratch:       postgres.Connection{Prefix: "DBRAFT_MIGRATE_SCRATCH_", Database: os.Getenv("DBRAFT_MIGRATE_SCRATCH_PGDATABASE")},
		Target:        postgres.Connection{Prefix: "DBRAFT_MIGRATE_TARGET_", Database: target},
		Policy:        policy,
		CheckpointDir: checkpoint,
	}
}

func runMigrationRoute(mode string, args []string) error {
	flags := flag.NewFlagSet(mode, flag.ContinueOnError)
	target := flags.String("target-db", "", "target PostgreSQL database from the migration")
	checkpoint := flags.String("checkpoint-dir", "", "completed migration checkpoint directory")
	policyFile := flags.String("mask-policy", "", "masking policy from the migration")
	quiesced := flags.Bool("confirm-quiesced", false, "confirm writers and connection pools on both databases are stopped")
	timeout := flags.Duration("timeout", 30*time.Minute, "deadline for route verification")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *target == "" || *checkpoint == "" || *policyFile == "" || *timeout <= 0 {
		return fmt.Errorf("%s requires -target-db, -checkpoint-dir, -mask-policy, and a positive -timeout", mode)
	}
	action := "initialize"
	if mode != "migrate-route" {
		if !*quiesced {
			return errors.New("cutover and rollback require -confirm-quiesced with writers and connection pools stopped")
		}
		action = "cutover"
		if mode == "migrate-rollback" {
			action = "rollback"
		}
	}
	policy, err := readMigrationPolicy(*policyFile)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	report, err := portability.MigrationRoute(ctx, migrationConfig(*target, *checkpoint, policy), action)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}

func readMigrationPolicy(path string) (portability.MaskingPolicy, error) {
	var policy portability.MaskingPolicy
	clean := filepath.Clean(path)
	// #nosec G703 -- CLI operator explicitly passes the local masking policy file path via -policy.
	file, err := os.Open(clean)
	if err != nil {
		return policy, err
	}
	defer file.Close()
	const maxPolicyBytes = 1 << 20
	limited := &io.LimitedReader{R: file, N: maxPolicyBytes + 1}
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return policy, errors.New("invalid migration masking policy")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || limited.N <= 0 {
		return policy, errors.New("migration masking policy exceeds the size limit or contains extra data")
	}
	return policy, nil
}
