package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/lelianto/backup-center/internal/backup"
	"github.com/lelianto/backup-center/internal/remote"
)

const usage = `Usage: backup-center <command> [flags]

  backup            Export, encrypt, upload, and verify a database backup
  verify            Verify a remote archive using its signed manifest
  restore-archive   Recover a local database dump from an encrypted backup
  serve             Run the backup worker
  remote-postgres, remote-supabase, remote-mongo
                    Run an encrypted backup with an explicit name
  postgres, supabase, mongo, import
                    Write a plaintext local backup

Run backup-center backup -h for backup flags.
`

func runBackup(args []string) error {
	flags := flag.NewFlagSet("backup", flag.ContinueOnError)
	source := flags.String("source", "", "database engine: postgres, supabase, or mongo")
	timeout := flags.Duration("timeout", 30*time.Minute, "deadline for export, upload, and verification")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *timeout <= 0 {
		return errors.New("backup accepts flags only and requires a positive -timeout")
	}

	var dumpTool string
	switch *source {
	case "postgres", "supabase":
		dumpTool = "pg_dump"
	case "mongo":
		dumpTool = "mongodump"
	default:
		return errors.New("-source must be postgres, supabase, or mongo")
	}
	for _, tool := range []string{dumpTool, "age", "rclone"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("backup requires %s on PATH: %w", tool, err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("generate backup name: %w", err)
	}
	name := *source + "-" + time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(random[:]) + ".age"
	result, err := remote.Run(ctx, databaseSource(*source), os.Getenv("BACKUP_AGE_RECIPIENT"), os.Getenv("BACKUP_REMOTE"), name)
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("backup interrupted (%w): %w", ctx.Err(), err)
		}
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		backup.Result
		Manifest string
	}{Result: result, Manifest: result.Path + ".json"})
}
