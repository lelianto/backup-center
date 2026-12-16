package sqlite

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lelianto/dbraft/internal/backup"
)

func TestMissingConfig(t *testing.T) {
	t.Setenv("DBRAFT_SQLITE_PATH", "")
	t.Setenv("BACKUP_SQLITE_PATH", "")
	if err := (Source{}).Export(context.Background(), io.Discard); err == nil {
		t.Fatal("expected missing config error")
	}
}

func TestDirectoryRejected(t *testing.T) {
	t.Setenv("DBRAFT_SQLITE_PATH", t.TempDir())
	if err := (Source{}).Export(context.Background(), io.Discard); err == nil {
		t.Fatal("expected directory rejection")
	}
}

func TestMissingFileRejected(t *testing.T) {
	t.Setenv("DBRAFT_SQLITE_PATH", filepath.Join(t.TempDir(), "missing.sqlite"))
	if err := (Source{}).Export(context.Background(), io.Discard); err == nil {
		t.Fatal("expected missing file error")
	}
}

func TestCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (Source{}).Export(ctx, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestSQLiteIntegration(t *testing.T) {
	if os.Getenv("DBRAFT_SQLITE_INTEGRATION") != "1" {
		t.Skip("requires sqlite3 and disposable SQLite database")
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("missing sqlite3")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.sqlite")
	seed := exec.CommandContext(context.Background(), "sqlite3", source,
		"CREATE TABLE records (id INTEGER PRIMARY KEY, value TEXT NOT NULL); INSERT INTO records VALUES (1, 'first');")
	if err := seed.Run(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBRAFT_SQLITE_PATH", source)
	output := filepath.Join(dir, "backup.sqlite")
	result, err := backup.Run(context.Background(), Source{}, output)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bytes == 0 {
		t.Fatal("empty backup")
	}
	check := exec.Command("sqlite3", output, "SELECT value FROM records WHERE id = 1;")
	data, err := check.Output()
	if err != nil || strings.TrimSpace(string(data)) != "first" {
		t.Fatalf("restored data mismatch: %q %v", data, err)
	}
}
