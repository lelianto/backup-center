package portability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/lelianto/dbraft/internal/postgres"
	"github.com/lelianto/dbraft/internal/workflow"
)

const migrationServiceFile = "pg_service.conf"

type migrationRouteBaseline struct {
	Source          Snapshot          `json:"source"`
	SourceSequences map[string]string `json:"sourceSequences"`
	TargetSequences map[string]string `json:"targetSequences"`
}

type MigrationRouteReport struct {
	ServiceFile string `json:"serviceFile"`
	Active      string `json:"active"`
	Changed     bool   `json:"changed"`
}

// MigrationRoute manages a dedicated libpq service file inside the checkpoint
// directory. Clients must be disconnected during switching and then reconnect.
func MigrationRoute(ctx context.Context, plan PostgresMigration, action string) (MigrationRouteReport, error) {
	workflow.Stage("check-route")
	dir := plan.CheckpointDir
	if dir == "" {
		return MigrationRouteReport{}, errors.New("migration routing requires a checkpoint directory")
	}
	path, err := filepath.Abs(filepath.Join(dir, migrationServiceFile))
	if err != nil {
		return MigrationRouteReport{}, err
	}
	report := MigrationRouteReport{ServiceFile: path}
	lock, err := lockCheckpoint(dir, true)
	if err != nil {
		return report, err
	}
	defer lock.Close()
	hash, err := migrationPlanHash(plan)
	if err != nil {
		return report, err
	}
	cp, err := readCheckpoint(dir, hash)
	if err != nil {
		return report, err
	}
	if cp.Stage != checkpointComplete || !cp.Report.Committed || !cp.Report.Diff.Reconciled {
		return report, errors.New("migration routing requires a committed and reconciled checkpoint")
	}
	if cp.Routing == nil || cp.Routing.Source.Tables == nil || cp.Routing.SourceSequences == nil || cp.Routing.TargetSequences == nil {
		return report, errors.New("checkpoint has no cutover baseline; create a new checkpoint with this version")
	}
	ok, err := targetCheckpoint(ctx, plan.Target, cp)
	if err != nil {
		return report, err
	}
	if !ok {
		return report, errors.New("target has no matching committed migration marker")
	}
	source, err := serviceFile(plan.Source, cp.ID, "source")
	if err != nil {
		return report, err
	}
	target, err := serviceFile(plan.Target, cp.ID, "target")
	if err != nil {
		return report, err
	}
	current, err := readServiceFile(path)
	if errors.Is(err, os.ErrNotExist) && action == "initialize" {
		workflow.Stage("switch-route")
		if err := writePrivateAtomic(dir, migrationServiceFile, source, true); err != nil {
			return report, err
		}
		report.Active, report.Changed = "source", true
		return report, nil
	}
	if err != nil {
		return report, err
	}
	switch {
	case bytes.Equal(current, source):
		report.Active = "source"
	case bytes.Equal(current, target):
		report.Active = "target"
	default:
		return report, errors.New("service file does not match this migration and its configured endpoints")
	}
	if action == "initialize" {
		if report.Active != "source" {
			return report, errors.New("service file already routes to target; use migration rollback")
		}
		return report, nil
	}
	destination, desired := "target", target
	switch action {
	case "cutover":
	case "rollback":
		destination, desired = "source", source
	default:
		return report, errors.New("unknown migration route action")
	}
	if report.Active == destination {
		return report, nil
	}
	if err := verifyRouteSnapshot(ctx, plan.Source, false, cp.Routing.Source, cp.Routing.SourceSequences); err != nil {
		return report, fmt.Errorf("source drift check: %w", err)
	}
	if err := verifyRouteSnapshot(ctx, plan.Target, true, cp.Expected, cp.Routing.TargetSequences); err != nil {
		return report, fmt.Errorf("target drift check: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	workflow.Stage("switch-route")
	if err := writePrivateAtomic(dir, migrationServiceFile, desired, false); err != nil {
		return report, fmt.Errorf("could not confirm service file switch: %w", err)
	}
	report.Active, report.Changed = destination, true
	return report, nil
}

func serviceFile(connection postgres.Connection, id, role string) ([]byte, error) {
	var content strings.Builder
	port := os.Getenv(connection.Prefix + "PGPORT")
	if port == "" {
		port = "5432"
	}
	binding := os.Getenv(connection.Prefix + "PGCHANNELBINDING")
	if binding == "" {
		binding = "prefer"
	}
	fmt.Fprintf(&content, "# DBRaft migration %s %s\n[dbraft]\n", id, role)
	for _, field := range []struct{ key, value string }{
		{"host", os.Getenv(connection.Prefix + "PGHOST")},
		{"port", port},
		{"user", os.Getenv(connection.Prefix + "PGUSER")},
		{"dbname", connection.Database},
		{"passfile", os.Getenv(connection.Prefix + "PGPASSFILE")},
		{"sslrootcert", os.Getenv(connection.Prefix + "PGSSLROOTCERT")},
		{"channel_binding", binding},
	} {
		if field.value == "" || strings.TrimSpace(field.value) != field.value || strings.ContainsAny(field.value, "\x00\r\n#") {
			return nil, fmt.Errorf("invalid %s for migration service file", field.key)
		}
		if (field.key == "passfile" || field.key == "sslrootcert") && !filepath.IsAbs(field.value) {
			return nil, fmt.Errorf("migration service file requires an absolute %s path", field.key)
		}
		fmt.Fprintf(&content, "%s=%s\n", field.key, field.value)
	}
	content.WriteString("sslmode=verify-full\ngssencmode=disable\nconnect_timeout=15\n")
	return []byte(content.String()), nil
}

func readServiceFile(path string) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	const maxSize = 65536
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxSize {
		return nil, errors.New("invalid private migration service file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if len(data) > maxSize {
		return nil, errors.New("migration service file exceeds size limit")
	}
	return data, err
}

func verifyRouteSnapshot(ctx context.Context, connection postgres.Connection, target bool, expected Snapshot, sequences map[string]string) error {
	query := queryConnection(ctx, connection)
	inventory, err := supportedInventory(query)
	if err != nil {
		return err
	}
	if target {
		var appTables []migrationTable
		for _, table := range inventory {
			if table.Schema != markerSchema || table.Name != "checkpoint" {
				appTables = append(appTables, table)
			}
		}
		inventory = appTables
	}
	actual, err := migrationSnapshot(query, inventory)
	if err != nil {
		return err
	}
	if diff := DiffSnapshots(expected, actual); !diff.Reconciled {
		if diff.ViewsDiffer() {
			return fmt.Errorf("view definitions differ from the reconciled migration (missing=%v extra=%v changed=%v)",
				diff.MissingViews, diff.ExtraViews, diff.ChangedViews)
		}
		return errors.New("table data or definitions differ from the reconciled migration")
	}
	actualSequences, err := sequenceSnapshot(query)
	if err != nil {
		return err
	}
	if !maps.Equal(sequences, actualSequences) {
		return errors.New("sequence state differs from the reconciled migration")
	}
	return nil
}

func sequenceSnapshot(query queryRows) (map[string]string, error) {
	const sql = `SELECT json_build_array(n.nspname,c.relname,s.seqtypid::regtype::text,
        s.seqstart,s.seqincrement,s.seqmin,s.seqmax,s.seqcache,s.seqcycle)
FROM pg_catalog.pg_sequence s
JOIN pg_catalog.pg_class c ON c.oid=s.seqrelid
JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'`
	definitions := make(map[string]string)
	if err := query(sql, func(line string) error {
		var fields []json.RawMessage
		var schema, name string
		if json.Unmarshal([]byte(line), &fields) != nil || len(fields) != 9 ||
			json.Unmarshal(fields[0], &schema) != nil || json.Unmarshal(fields[1], &name) != nil {
			return errors.New("invalid PostgreSQL sequence inventory")
		}
		key := postgres.QuoteIdentifier(schema) + "." + postgres.QuoteIdentifier(name)
		definitions[key] = line
		return nil
	}); err != nil {
		return nil, err
	}
	for name, definition := range definitions {
		if err := query("SELECT last_value::text || ':' || is_called::text FROM "+name, func(line string) error {
			definitions[name] = definition + ":" + line
			return nil
		}); err != nil {
			return nil, fmt.Errorf("inspect sequence %s: %w", name, err)
		}
	}
	return definitions, nil
}
