package cli

import (
	"archive/zip"
	"bufio"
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

	"github.com/lelianto/dbraft/internal/postgres"
)

func runRestore(args []string) error {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	id := flags.String("id", "", "backup ID in DBRAFT_REMOTE, without .age")
	manifest := flags.String("manifest", "", "trusted local manifest")
	identity := flags.String("identity", "", "age identity file")
	target := flags.String("target-db", "", "explicit name of an existing empty PostgreSQL database")
	timeout := flags.Duration("timeout", 30*time.Minute, "deadline for recovery and database restore")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || (*id == "") == (*manifest == "") || *identity == "" || *target == "" || *timeout <= 0 {
		return errors.New("restore requires either -id or -manifest, plus -identity, -target-db, and a positive -timeout")
	}
	for _, tool := range []string{"pg_restore", "psql"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("restore requires %s on PATH: %w", tool, err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	dir, err := os.MkdirTemp("", "dbraft-restore-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "archive")
	if _, err := recoverArchive(ctx, *id, *manifest, *identity, path); err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	dump, err := postgresDump(file)
	if err != nil {
		return err
	}
	defer dump.Close()
	if err := postgres.RestoreIntoEmpty(ctx, *target, dump); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Database string
		Restored bool
	}{Database: *target, Restored: true})
}

func postgresDump(file *os.File) (io.ReadCloser, error) {
	const invalid = "restore requires a PostgreSQL custom-format dump or a PostgreSQL metadata ZIP"
	raw := bufio.NewReader(file)
	if prefix, err := raw.Peek(5); err == nil && string(prefix) == "PGDMP" {
		return io.NopCloser(raw), nil
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil || len(archive.File) != 2 {
		return nil, errors.New(invalid)
	}
	var dump *zip.File
	var hasMetadata bool
	for _, entry := range archive.File {
		switch entry.Name {
		case "database.dump":
			dump = entry
		case "provider-metadata.json":
			hasMetadata = true
		}
	}
	if dump == nil || !hasMetadata {
		return nil, errors.New(invalid)
	}
	entry, err := dump.Open()
	if err != nil {
		return nil, err
	}
	reader := bufio.NewReader(entry)
	if prefix, err := reader.Peek(5); err != nil || string(prefix) != "PGDMP" {
		_ = entry.Close()
		return nil, errors.New(invalid)
	}
	return struct {
		io.Reader
		io.Closer
	}{reader, entry}, nil
}
