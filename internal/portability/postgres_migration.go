package portability

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/lelianto/dbraft/internal/backup"
	"github.com/lelianto/dbraft/internal/postgres"
	"github.com/lelianto/dbraft/internal/workflow"
)

type PostgresMigration struct {
	Source        postgres.Connection
	Scratch       postgres.Connection // maintenance database on an isolated scratch server
	Target        postgres.Connection
	Policy        MaskingPolicy
	CheckpointDir string
	Resume        bool
}

type PostgresMigrationReport struct {
	SourceSHA256 string     `json:"sourceSha256"`
	MaskedSHA256 string     `json:"maskedSha256"`
	MaskRules    int        `json:"maskRules"`
	Tables       int        `json:"tables"`
	Rows         int64      `json:"rows"`
	Target       string     `json:"target"`
	Diff         DiffReport `json:"diff"`
	Committed    bool       `json:"committed"`
}

// MigratePostgres stages a native export in an isolated, ephemeral database.
// The final target only receives the masked export and is reconciled before COMMIT.
func MigratePostgres(ctx context.Context, plan PostgresMigration) (report PostgresMigrationReport, resultErr error) {
	report.Target = plan.Target.Database
	if err := validateMigrationPolicy(plan.Policy); err != nil {
		return report, err
	}
	if plan.Source.Database == "" || plan.Target.Database == "" || plan.Scratch.Database == "" ||
		plan.Source.Database == plan.Target.Database || plan.Scratch.Database == plan.Target.Database {
		return report, errors.New("source, scratch maintenance, and target database names are required; target must have a distinct name")
	}
	if plan.CheckpointDir != "" {
		return migrateWithCheckpoint(ctx, plan)
	}
	if plan.Resume {
		return report, errors.New("resume requires a migration checkpoint directory")
	}
	dir, err := os.MkdirTemp("", "dbraft-migrate-*")
	if err != nil {
		return report, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("clean up private migration archives at %q: %w", dir, err))
		}
	}()
	id, err := migrationNonce()
	if err != nil {
		return report, err
	}
	maskedPath := filepath.Join(dir, "masked.dump")
	expected, err := prepareMigration(ctx, plan, maskedPath, id, nil, &report)
	if err != nil {
		return report, err
	}
	err = applyMigration(ctx, plan.Target, maskedPath, expected, nil, &report)
	return report, err
}

func prepareMigration(ctx context.Context, plan PostgresMigration, maskedPath, id string, routing *migrationRouteBaseline, report *PostgresMigrationReport) (_ Snapshot, resultErr error) {
	workflow.Stage("export")
	if err := checkMigrationVersions(ctx, plan); err != nil {
		return Snapshot{}, err
	}
	if _, err := supportedInventory(queryConnection(ctx, plan.Source)); err != nil {
		return Snapshot{}, fmt.Errorf("inspect source: %w", err)
	}

	temp := filepath.Dir(maskedPath)
	sourcePath := filepath.Join(temp, "source.dump")
	var err error
	report.SourceSHA256, err = exportVerified(ctx, plan.Source, sourcePath, "verify-source")
	if err != nil {
		return Snapshot{}, fmt.Errorf("export and verify source: %w", err)
	}

	workflow.Stage("mask")
	scratchName := "dbraft_migrate_" + id
	identifier := postgres.QuoteIdentifier(scratchName)
	if err := plan.Scratch.SQL(ctx, strings.NewReader("CREATE DATABASE "+identifier+
		" WITH TEMPLATE template0 ALLOW_CONNECTIONS false;\n"), io.Discard); err != nil {
		return Snapshot{}, fmt.Errorf("could not confirm creation of scratch database %q: %w", scratchName, err)
	}
	defer func() {
		resultErr = errors.Join(resultErr, dropMigrationScratch(ctx, plan.Scratch, id))
	}()
	if err := plan.Scratch.SQL(ctx, strings.NewReader("REVOKE CONNECT ON DATABASE "+identifier+
		" FROM PUBLIC;\nALTER DATABASE "+identifier+" ALLOW_CONNECTIONS true;\n"), io.Discard); err != nil {
		return Snapshot{}, fmt.Errorf("secure scratch database: %w", err)
	}
	scratch := postgres.Connection{Prefix: plan.Scratch.Prefix, Database: scratchName}
	if err := restoreFile(ctx, scratch, sourcePath, nil); err != nil {
		return Snapshot{}, fmt.Errorf("stage source archive in scratch database: %w", err)
	}
	if err := os.Remove(sourcePath); err != nil {
		return Snapshot{}, fmt.Errorf("remove unmasked source archive: %w", err)
	}
	query := queryConnection(ctx, scratch)
	if routing != nil {
		if err := query("SELECT pg_catalog.to_regnamespace('"+markerSchema+"') IS NULL", func(row string) error {
			if row != "t" {
				return errors.New("source contains the reserved dbraft_migration schema")
			}
			return nil
		}); err != nil {
			return Snapshot{}, err
		}
	}
	inventory, err := supportedInventory(query)
	if err != nil {
		return Snapshot{}, fmt.Errorf("inspect scratch database: %w", err)
	}
	if routing != nil {
		routing.Source, err = migrationSnapshot(query, inventory)
		if err != nil {
			return Snapshot{}, fmt.Errorf("fingerprint unmasked export for cutover: %w", err)
		}
		routing.SourceSequences, err = sequenceSnapshot(query)
		if err != nil {
			return Snapshot{}, fmt.Errorf("fingerprint source sequences for cutover: %w", err)
		}
	}
	salt, err := migrationNonce()
	if err != nil {
		return Snapshot{}, err
	}
	sql, err := maskSQL(plan.Policy, inventory, salt)
	if err != nil {
		return Snapshot{}, err
	}
	if err := scratch.SQL(ctx, strings.NewReader(sql), io.Discard); err != nil {
		return Snapshot{}, fmt.Errorf("apply masking in scratch database: %w", err)
	}
	report.MaskRules = len(plan.Policy.Rules)
	expected, err := migrationSnapshot(query, inventory)
	if err != nil {
		return Snapshot{}, fmt.Errorf("fingerprint masked source: %w", err)
	}
	if routing != nil {
		routing.TargetSequences, err = sequenceSnapshot(query)
		if err != nil {
			return Snapshot{}, fmt.Errorf("fingerprint masked sequences for cutover: %w", err)
		}
	}
	report.Tables = len(expected.Tables)
	for _, table := range expected.Tables {
		report.Rows += table.RowCount
	}
	report.MaskedSHA256, err = exportVerified(ctx, scratch, maskedPath, "")
	if err != nil {
		return Snapshot{}, fmt.Errorf("export and verify masked archive: %w", err)
	}
	return expected, nil
}

func applyMigration(ctx context.Context, target postgres.Connection, maskedPath string, expected Snapshot,
	mark func(*postgres.RestoreSession) error, report *PostgresMigrationReport) error {
	workflow.Stage("restore")
	if err := restoreFile(ctx, target, maskedPath, func(session *postgres.RestoreSession) error {
		workflow.Stage("reconcile")
		inventory, err := supportedInventory(session.Rows)
		if err != nil {
			return err
		}
		actual, err := migrationSnapshot(session.Rows, inventory)
		if err != nil {
			return err
		}
		report.Diff = DiffSnapshots(expected, actual)
		if !report.Diff.Reconciled {
			return errors.New("migration reconciliation failed; target transaction rolled back")
		}
		if mark != nil {
			return mark(session)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("restore masked archive into target: %w", err)
	}
	report.Committed = true
	return nil
}

func supportedInventory(query queryRows) ([]migrationTable, error) {
	const unsupported = `SELECT
    EXISTS (SELECT FROM pg_catalog.pg_largeobject_metadata) OR
    EXISTS (SELECT FROM pg_catalog.pg_event_trigger) OR
    EXISTS (SELECT FROM pg_catalog.pg_foreign_server)`
	if err := query(unsupported, func(value string) error {
		if value != "f" {
			return errors.New("migration does not support PostgreSQL large objects, event triggers, or foreign servers")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return migrationInventory(query)
}

func queryConnection(ctx context.Context, connection postgres.Connection) queryRows {
	return func(sql string, row func(string) error) error {
		return connection.Rows(ctx, sql, row)
	}
}

func checkMigrationVersions(ctx context.Context, plan PostgresMigration) error {
	versions := make([]int, 0, 3)
	for _, c := range []postgres.Connection{plan.Source, plan.Scratch, plan.Target} {
		major := 0
		err := c.Rows(ctx, "SHOW server_version_num", func(line string) error {
			version, err := strconv.Atoi(line)
			major = version / 10000
			return err
		})
		if err != nil || major == 0 {
			return fmt.Errorf("could not determine PostgreSQL version for %q", c.Database)
		}
		if major < 12 {
			return errors.New("migration requires PostgreSQL 12 or newer")
		}
		versions = append(versions, major)
	}
	if versions[0] != versions[1] {
		return errors.New("scratch database must use the source PostgreSQL major version")
	}
	report, err := EvaluateMigration(ctx, MigrationPlan{
		Source: Endpoint{Engine: "postgresql", MajorVersion: versions[0]},
		Target: Endpoint{Engine: "postgresql", MajorVersion: versions[2]},
	})
	if err != nil {
		return err
	}
	if !report.Compatible {
		return errors.New(strings.Join(report.Blockers, "; "))
	}
	return nil
}

func migrationNonce() (string, error) {
	var random [16]byte
	_, err := rand.Read(random[:])
	return hex.EncodeToString(random[:]), err
}

func exportVerified(ctx context.Context, source postgres.Connection, path, verificationStage string) (string, error) {
	export, err := backup.Run(ctx, source, path)
	if err != nil {
		return "", err
	}
	if verificationStage != "" {
		workflow.Stage(verificationStage)
	}
	if err := verifyMigrationArchive(ctx, path, export.SHA256, export.Bytes); err != nil {
		return "", err
	}
	return export.SHA256, nil
}

func verifyMigrationArchive(ctx context.Context, path, sha string, size int64) error {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return errors.New("migration archive must be a private regular file")
	}
	hash := sha256.New()
	bytes, err := io.Copy(hash, migrationReader{ctx, file})
	if err != nil {
		return err
	}
	if (size >= 0 && bytes != size) || hex.EncodeToString(hash.Sum(nil)) != sha {
		return errors.New("PostgreSQL archive integrity check failed")
	}
	if err := exec.CommandContext(ctx, "pg_restore", "--list", path).Run(); err != nil {
		return errors.New("PostgreSQL archive table of contents could not be verified")
	}
	return nil
}

type migrationReader struct {
	ctx    context.Context
	source io.Reader
}

func (r migrationReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(buffer)
}

func restoreFile(ctx context.Context, target postgres.Connection, path string, check func(*postgres.RestoreSession) error) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return target.Restore(ctx, file, check)
}
