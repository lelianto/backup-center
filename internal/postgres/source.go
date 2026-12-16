package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Source uses libpq environment settings and a password file.
type Source struct {
	Supabase bool
}

func (s Source) Export(ctx context.Context, w io.Writer) error {
	for _, key := range []string{"PGHOST", "PGUSER", "PGDATABASE", "PGPASSFILE", "PGSSLROOTCERT"} {
		if os.Getenv(key) == "" {
			return fmt.Errorf("%s required", key)
		}
	}
	if os.Getenv("PGPASSWORD") != "" || os.Getenv("PGSERVICE") != "" {
		return errors.New("use PGPASSFILE and explicit connection settings")
	}
	if strings.ContainsAny(os.Getenv("PGDATABASE"), "=:/") {
		return errors.New("PGDATABASE must be a database name, not a connection string")
	}
	if s.Supabase && os.Getenv("PGPORT") != "5432" {
		return errors.New("Supabase requires direct or session pooler port 5432")
	}
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--no-password")
	env := []string{}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "PG") {
			env = append(env, v)
		}
	}
	for _, key := range []string{"PGHOST", "PGPORT", "PGUSER", "PGDATABASE", "PGPASSFILE", "PGSSLROOTCERT", "PGCHANNELBINDING"} {
		if v := os.Getenv(key); v != "" {
			env = append(env, key+"="+v)
		}
	}
	cmd.Env = append(env, "PGSSLMODE=verify-full", "PGCONNECT_TIMEOUT=15", "PGGSSENCMODE=disable")
	cmd.Stdout = w
	// Do not emit raw server errors, which may contain sensitive information.
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("pg_dump failed: %w", err)
	}
	return nil
}
