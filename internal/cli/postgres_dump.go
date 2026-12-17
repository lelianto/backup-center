package cli

import (
	"errors"
	"flag"
	"strings"

	"github.com/lelianto/dbraft/internal/backup"
	"github.com/lelianto/dbraft/internal/postgres"
)

func isPostgresSource(mode string) bool {
	source := strings.TrimPrefix(mode, "remote-")
	return source == "postgres" || source == "supabase"
}

func registerDumpFlags(flags *flag.FlagSet, enabled bool) *postgres.DumpOptions {
	opts := &postgres.DumpOptions{}
	if !enabled {
		return opts
	}
	flags.Func("mode", "PostgreSQL dump mode: full (default), selective, schema-only, or data-only", func(value string) error {
		switch mode := postgres.BackupMode(value); mode {
		case postgres.ModeFull, postgres.ModeSelective, postgres.ModeSchemaOnly, postgres.ModeDataOnly:
			opts.Mode = mode
			return nil
		default:
			return errors.New("expected full, selective, schema-only, or data-only")
		}
	})
	flags.Func("schema", "PostgreSQL schema name (repeatable, mutually exclusive with -table)", func(value string) error {
		opts.Schemas = append(opts.Schemas, value)
		return nil
	})
	flags.Func("table", "PostgreSQL table name, preferably schema.table (repeatable)", func(value string) error {
		opts.Tables = append(opts.Tables, value)
		return nil
	})
	flags.BoolVar(&opts.IncludeDependencies, "include-dependencies", false, "include catalog dependencies of selected PostgreSQL schemas or tables")
	return opts
}

func databaseSourceWithDump(mode string, opts postgres.DumpOptions) (backup.Source, error) {
	src := databaseSource(mode)
	pg, ok := src.(postgres.Source)
	if !ok {
		if opts.Mode != "" || len(opts.Schemas) != 0 || len(opts.Tables) != 0 || opts.IncludeDependencies {
			return nil, errors.New("PostgreSQL dump options are only supported for postgres and supabase")
		}
		return src, nil
	}
	if _, err := postgres.BuildDumpArgs(opts); err != nil {
		return nil, err
	}
	pg.DumpOptions = opts
	return pg, nil
}
