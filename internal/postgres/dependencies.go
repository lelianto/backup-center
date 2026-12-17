package postgres

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

//go:embed dependencies.sql
var dependencyQuery string

type dependencySelection struct {
	Snapshot string
	Missing  []string
	Schemas  []string
	Exclude  []struct {
		Schema string
		Name   string
	}
}

func exportWithDependencies(ctx context.Context, opts DumpOptions, env []string, out io.Writer) error {
	schemas, err := json.Marshal(opts.Schemas)
	if err != nil {
		return err
	}
	tables, err := json.Marshal(opts.Tables)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "psql", "-XqAt", "--no-password", "-v", "ON_ERROR_STOP=1",
		"-v", "schemas="+string(schemas), "-v", "tables="+string(tables))
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start PostgreSQL dependency discovery: %w", err)
	}
	// Keep the exporting transaction open until pg_dump finishes using its snapshot.
	defer func() {
		stdin.Close()
		cmd.Wait()
	}()
	if _, err := io.WriteString(stdin, dependencyQuery); err != nil {
		return fmt.Errorf("send PostgreSQL dependency query: %w", err)
	}
	line, err := bufio.NewReader(stdout).ReadBytes('\n')
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("PostgreSQL dependency discovery failed (check psql, connection settings, and catalog access)")
	}
	var selection dependencySelection
	if err := json.Unmarshal(line, &selection); err != nil {
		return errors.New("invalid result from PostgreSQL dependency discovery")
	}
	if len(selection.Missing) != 0 {
		return fmt.Errorf("PostgreSQL dependency discovery could not select %q", selection.Missing)
	}
	if len(selection.Schemas) == 0 || selection.Snapshot == "" {
		return errors.New("PostgreSQL dependency discovery returned no schemas or snapshot")
	}

	// pg_dump ignores schema selection in table mode. Dump definitions by
	// schema and exclude rows outside the requested relation closure instead.
	opts.IncludeDependencies = false
	opts.Schemas, opts.Tables = nil, nil
	if opts.Mode == ModeSelective {
		opts.Mode = ModeFull
	}
	args, err := BuildDumpArgs(opts)
	if err != nil {
		return err
	}
	args = append(args, "--snapshot="+selection.Snapshot, "--strict-names")
	for _, schema := range selection.Schemas {
		args = append(args, "--schema="+dumpPattern(schema))
	}
	if opts.Mode != ModeSchemaOnly {
		for _, relation := range selection.Exclude {
			args = append(args, "--exclude-table-data="+dumpPattern(relation.Schema)+"."+dumpPattern(relation.Name))
		}
	}
	return runDump(ctx, args, env, out)
}
