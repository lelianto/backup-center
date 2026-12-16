package cli

import (
	"testing"

	"github.com/lelianto/dbraft/internal/mongo"
	"github.com/lelianto/dbraft/internal/mysql"
	"github.com/lelianto/dbraft/internal/postgres"
	"github.com/lelianto/dbraft/internal/sqlite"
)

func TestValidSource(t *testing.T) {
	for _, source := range []string{"postgres", "supabase", "mongo", "sqlite", "mysql", "mariadb"} {
		if !validSource(source) {
			t.Fatalf("valid source rejected: %q", source)
		}
	}
	for _, source := range []string{"", "remote-sqlite", "sqlserver"} {
		if validSource(source) {
			t.Fatalf("invalid source accepted: %q", source)
		}
	}
}

func TestDatabaseSourceMapping(t *testing.T) {
	if _, ok := databaseSource("mongo").(mongo.Source); !ok {
		t.Fatal("mongo source mapping failed")
	}
	if _, ok := databaseSource("remote-mongo").(mongo.Source); !ok {
		t.Fatal("remote mongo source mapping failed")
	}
	if _, ok := databaseSource("sqlite").(sqlite.Source); !ok {
		t.Fatal("sqlite source mapping failed")
	}
	if _, ok := databaseSource("remote-sqlite").(sqlite.Source); !ok {
		t.Fatal("remote sqlite source mapping failed")
	}
	for _, mode := range []string{"mysql", "remote-mysql"} {
		src, ok := databaseSource(mode).(mysql.Source)
		if !ok || src.MariaDB {
			t.Fatalf("%s source mapping failed", mode)
		}
	}
	for _, mode := range []string{"mariadb", "remote-mariadb"} {
		src, ok := databaseSource(mode).(mysql.Source)
		if !ok || !src.MariaDB {
			t.Fatalf("%s source mapping failed", mode)
		}
	}
	pg, ok := databaseSource("postgres").(postgres.Source)
	if !ok || pg.Supabase {
		t.Fatal("postgres source mapping failed")
	}
	supabase, ok := databaseSource("remote-supabase").(postgres.Source)
	if !ok || !supabase.Supabase {
		t.Fatal("supabase source mapping failed")
	}
}
