package portability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/lelianto/dbraft/internal/postgres"
)

const (
	checkpointVersion        = 2
	checkpointPreparing      = "preparing"
	checkpointReady          = "ready"
	checkpointComplete       = "complete"
	checkpointLimit          = 32 << 20
	checkpointCleanupTimeout = 30 * time.Second
	markerSchema             = "dbraft_migration"
)

var checkpointIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var checkpointHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type migrationCheckpoint struct {
	Version  int                     `json:"version"`
	ID       string                  `json:"id"`
	PlanHash string                  `json:"planHash"`
	Stage    string                  `json:"stage"`
	Report   PostgresMigrationReport `json:"report"`
	Expected Snapshot                `json:"expected"`
	Routing  *migrationRouteBaseline `json:"routing,omitempty"`
}

func migrationPlanHash(plan PostgresMigration) (string, error) {
	var connections [][]string
	for _, endpoint := range []postgres.Connection{plan.Source, plan.Scratch, plan.Target} {
		values := []string{endpoint.Database}
		for _, key := range []string{"PGHOST", "PGPORT", "PGUSER", "PGSSLROOTCERT", "PGCHANNELBINDING"} {
			values = append(values, os.Getenv(endpoint.Prefix+key))
		}
		connections = append(connections, values)
	}
	data, err := json.Marshal(struct {
		Connections [][]string
		Policy      MaskingPolicy
	}{connections, plan.Policy})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func lockCheckpoint(dir string, resume bool) (*os.File, error) {
	if !resume {
		if err := os.Mkdir(dir, 0700); err != nil {
			return nil, fmt.Errorf("create new checkpoint directory: %w", err)
		}
		parent, err := os.Open(filepath.Dir(filepath.Clean(dir)))
		if err != nil {
			return nil, err
		}
		if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("checkpoint requires a private directory")
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	info, err = lock.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		_ = lock.Close()
		return nil, errors.New("invalid checkpoint lock file")
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("checkpoint is locked: %w", err)
	}
	return lock, nil
}

func readCheckpoint(dir, planHash string) (migrationCheckpoint, error) {
	var cp migrationCheckpoint
	file, err := os.OpenFile(filepath.Join(dir, "checkpoint.json"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return cp, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > checkpointLimit {
		return cp, errors.New("invalid migration checkpoint file")
	}
	data, err := io.ReadAll(io.LimitReader(file, checkpointLimit+1))
	if err != nil || len(data) > checkpointLimit || json.Unmarshal(data, &cp) != nil || !checkpointIDPattern.MatchString(cp.ID) {
		return cp, errors.New("invalid migration checkpoint")
	}
	if cp.Version != checkpointVersion {
		return cp, errors.New("checkpoint predates the masking and view checks; start a new migration with an empty target and new checkpoint")
	}
	if cp.PlanHash != planHash {
		return cp, errors.New("migration checkpoint does not match the configured connections or masking policy")
	}
	switch cp.Stage {
	case checkpointPreparing:
	case checkpointReady, checkpointComplete:
		if !checkpointHashPattern.MatchString(cp.Report.SourceSHA256) ||
			!checkpointHashPattern.MatchString(cp.Report.MaskedSHA256) || cp.Expected.Tables == nil || cp.Expected.Views == nil ||
			cp.Routing == nil || cp.Routing.Source.Views == nil ||
			cp.Report.Committed != (cp.Stage == checkpointComplete) {
			return cp, errors.New("checkpoint is missing a verified migration result")
		}
	default:
		return cp, errors.New("unknown migration checkpoint stage")
	}
	return cp, nil
}

func saveCheckpoint(dir string, cp migrationCheckpoint) error {
	data, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	if len(data) > checkpointLimit {
		return errors.New("migration checkpoint exceeds its size limit")
	}
	return writePrivateAtomic(dir, "checkpoint.json", data, false)
}

func writePrivateAtomic(dir, name string, data []byte, create bool) error {
	file, err := os.CreateTemp(dir, ".migration-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if create {
		err = os.Link(file.Name(), path)
	} else {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return err
	}
	folder, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}

func targetCheckpoint(ctx context.Context, target postgres.Connection, cp migrationCheckpoint) (bool, error) {
	exists := false
	if err := target.Rows(ctx, "SELECT pg_catalog.to_regclass('dbraft_migration.checkpoint') IS NOT NULL", func(row string) error {
		exists = row == "t"
		return nil
	}); err != nil || !exists {
		return false, err
	}
	matches := 0
	err := target.Rows(ctx, "SELECT id || ':' || masked_sha256 FROM dbraft_migration.checkpoint", func(row string) error {
		if row != cp.ID+":"+cp.Report.MaskedSHA256 || matches != 0 {
			return errors.New("target already contains a marker for a different migration")
		}
		matches++
		return nil
	})
	return matches == 1, err
}

func (cp migrationCheckpoint) markTarget(session *postgres.RestoreSession) error {
	// The ID and digest are generated hex strings, or validated on resume.
	sql := `CREATE SCHEMA dbraft_migration;
CREATE TABLE dbraft_migration.checkpoint (id text PRIMARY KEY, masked_sha256 text NOT NULL);
INSERT INTO dbraft_migration.checkpoint VALUES ('` + cp.ID + "','" + cp.Report.MaskedSHA256 + "')"
	return session.Rows(sql, func(string) error { return errors.New("unexpected migration marker output") })
}

func dropMigrationScratch(ctx context.Context, c postgres.Connection, id string) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointCleanupTimeout)
	defer cancel()
	name := "dbraft_migrate_" + id
	sql := "DROP DATABASE IF EXISTS " + postgres.QuoteIdentifier(name)
	if err := c.SQL(cleanup, strings.NewReader(sql+";\n"), io.Discard); err == nil {
		return nil
	}
	// A session pooler can hold an idle backend after every DBRaft client exits.
	// Only force-disconnect from the job's private database if our role owns it.
	force := `SELECT pg_catalog.format('DROP DATABASE %I WITH (FORCE)', datname)
FROM pg_catalog.pg_database
WHERE datname = '` + name + `'
  AND pg_catalog.pg_get_userbyid(datdba) = current_user
  AND pg_catalog.current_setting('server_version_num')::integer >= 130000
\gexec
` + sql + ";\n"
	if err := c.SQL(cleanup, strings.NewReader(force), io.Discard); err != nil {
		return fmt.Errorf("could not remove private scratch database %q: %w", name, err)
	}
	return nil
}

func migrateWithCheckpoint(ctx context.Context, plan PostgresMigration) (report PostgresMigrationReport, resultErr error) {
	dir := plan.CheckpointDir
	report.Target = plan.Target.Database
	lock, err := lockCheckpoint(dir, plan.Resume)
	if err != nil {
		return report, err
	}
	defer lock.Close()
	planHash, err := migrationPlanHash(plan)
	if err != nil {
		return report, err
	}
	var cp migrationCheckpoint
	if plan.Resume {
		cp, err = readCheckpoint(dir, planHash)
		if err != nil {
			return report, err
		}
	} else {
		id, err := migrationNonce()
		if err != nil {
			return report, err
		}
		cp = migrationCheckpoint{Version: checkpointVersion, ID: id, PlanHash: planHash, Stage: checkpointPreparing, Report: report}
		if err := saveCheckpoint(dir, cp); err != nil {
			return report, err
		}
	}
	masked := filepath.Join(dir, "masked.dump")
	work := filepath.Join(dir, "work")
	if cp.Stage == checkpointPreparing {
		if plan.Resume {
			if err := dropMigrationScratch(ctx, plan.Scratch, cp.ID); err != nil {
				return report, err
			}
			if err := os.RemoveAll(work); err != nil {
				return report, err
			}
			if err := removeCheckpointArchive(masked); err != nil {
				return report, err
			}
		}
		if err := os.Mkdir(work, 0700); err != nil {
			return report, err
		}
		defer func() {
			if err := os.RemoveAll(work); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("clean up checkpoint staging directory: %w", err))
			}
		}()
		staged := filepath.Join(work, "masked.dump")
		cp.Routing = &migrationRouteBaseline{}
		cp.Expected, err = prepareMigration(ctx, plan, staged, cp.ID, cp.Routing, &report)
		if err != nil {
			return report, err
		}
		if err := os.Link(staged, masked); err != nil {
			return report, err
		}
		cp.Stage, cp.Report = checkpointReady, report
		if err := saveCheckpoint(dir, cp); err != nil {
			return report, err
		}
	}
	report = cp.Report
	report.Target = plan.Target.Database
	report.Committed = false
	committed, err := targetCheckpoint(ctx, plan.Target, cp)
	if err != nil {
		return report, fmt.Errorf("confirm target migration marker: %w", err)
	}
	if committed {
		report.Committed = true
		report.Diff = DiffReport{Reconciled: true}
	} else {
		if cp.Stage == checkpointComplete {
			return report, errors.New("completed migration checkpoint has no matching marker on the target")
		}
		if err := verifyMigrationArchive(ctx, masked, cp.Report.MaskedSHA256, -1); err != nil {
			return report, fmt.Errorf("verify checkpoint masked archive: %w", err)
		}
		if err := applyMigration(ctx, plan.Target, masked, cp.Expected, cp.markTarget, &report); err != nil {
			// A previous COMMIT may have become visible while this attempt
			// waited for the target lock, or this attempt lost the reply.
			if confirmed, _ := targetCheckpoint(ctx, plan.Target, cp); !confirmed {
				return report, err
			}
			report.Committed = true
			report.Diff = DiffReport{Reconciled: true}
		}
	}
	cp.Stage, cp.Report = checkpointComplete, report
	if err := saveCheckpoint(dir, cp); err != nil {
		return report, err
	}
	return report, errors.Join(removeCheckpointArchive(masked), os.RemoveAll(work))
}

func removeCheckpointArchive(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove checkpoint archive: %w", err)
	}
	return nil
}
