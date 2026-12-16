package mongo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/lelianto/dbraft/internal/config"
)

type Source struct{}

func configFile() (string, error) {
	p := config.Env("MONGO_CONFIG")
	if p == "" {
		return "", errors.New("DBRAFT_MONGO_CONFIG required")
	}
	info, e := os.Stat(p)
	if e != nil {
		return "", e
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("MongoDB config must be a private regular file")
	}
	return p, nil
}
func (Source) Export(ctx context.Context, w io.Writer) error {
	p, e := configFile()
	if e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, "mongodump", "--config", p, "--archive", "--gzip")
	cmd.Stdout = w
	cmd.Stderr = io.Discard
	if e = cmd.Run(); e != nil {
		return fmt.Errorf("mongodump failed: %w", e)
	}
	return ctx.Err()
}

// ValidateArchive uses mongorestore dry-run against an explicitly configured
// disposable MongoDB instance. Never pass a production target.
func ValidateArchive(ctx context.Context, path string) error {
	p := config.Env("MONGO_TEST_RESTORE_CONFIG")
	if p == "" || path == "" {
		return errors.New("disposable restore config and archive required")
	}
	cmd := exec.CommandContext(ctx, "mongorestore", "--config", p, "--archive="+path, "--gzip", "--dryRun")
	cmd.Stderr = io.Discard
	if e := cmd.Run(); e != nil {
		return fmt.Errorf("archive validation failed: %w", e)
	}
	return nil
}
