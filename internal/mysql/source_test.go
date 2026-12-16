package mysql

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/dbraft/internal/backup"
)

func TestMissingConfig(t *testing.T) {
	t.Setenv("DBRAFT_MYSQL_CONFIG", "")
	t.Setenv("BACKUP_MYSQL_CONFIG", "")
	if err := (Source{}).Export(context.Background(), io.Discard); err == nil {
		t.Fatal("expected missing config error")
	}
}

func TestUnsafePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.cnf")
	if err := os.WriteFile(path, []byte("[client]\nuser=test\n"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBRAFT_MYSQL_CONFIG", path)
	if _, err := configFile(); err == nil {
		t.Fatal("unsafe permissions accepted")
	}
}

func TestInvalidDatabaseName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.cnf")
	if err := os.WriteFile(path, []byte("[client]\nuser=test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBRAFT_MYSQL_CONFIG", path)
	for _, name := range []string{"", "bad-name", "name;drop", "x.y", strings.Repeat("a", 65)} {
		t.Setenv("DBRAFT_MYSQL_DATABASE", name)
		if err := (Source{}).Export(context.Background(), io.Discard); err == nil {
			t.Fatalf("invalid database accepted: %q", name)
		}
	}
}

func TestMissingConfigFile(t *testing.T) {
	t.Setenv("DBRAFT_MYSQL_CONFIG", filepath.Join(t.TempDir(), "missing.cnf"))
	t.Setenv("DBRAFT_MYSQL_DATABASE", "app")
	if err := (Source{}).Export(context.Background(), io.Discard); err == nil {
		t.Fatal("expected missing config file error")
	}
}

func TestCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := (Source{}).Export(ctx, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestCleanEnv(t *testing.T) {
	t.Setenv("MYSQL_PWD", "secret")
	t.Setenv("MARIADB_HOST", "invalid")
	t.Setenv("DBRAFT_MYSQL_CONFIG", "/tmp/c.cnf")
	t.Setenv("BACKUP_MYSQL_DATABASE", "app")
	for _, value := range cleanEnv() {
		upper := strings.ToUpper(value)
		for _, prefix := range []string{"MYSQL_PWD=", "MARIADB_HOST=", "DBRAFT_MYSQL_CONFIG=", "BACKUP_MYSQL_DATABASE="} {
			if strings.HasPrefix(upper, prefix) {
				t.Fatalf("client environment leaked: %s", value)
			}
		}
	}
}

func TestMySQLIntegration(t *testing.T) {
	if os.Getenv("DBRAFT_MYSQL_INTEGRATION") != "1" {
		t.Skip("requires disposable MySQL or MariaDB and tools")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	output := filepath.Join(t.TempDir(), "dump.sql")
	result, err := backup.Run(ctx, Source{}, output)
	if err != nil {
		t.Fatal(err)
	}
	if result.Bytes == 0 {
		t.Fatal("empty backup")
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "CREATE TABLE") {
		t.Fatal("dump does not contain tables")
	}
}
