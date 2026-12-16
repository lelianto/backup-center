package remote

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogQuotaSeparatesBackupBytesFromProviderQuota(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$1" in
  listremotes) [ "$2" = --long ] || exit 2; printf 'other: drive\nfixture: %s\n' "$FIXTURE_BACKEND" ;;
  size)
    [ "$*" = 'size --json --max-depth 1 --include /*.age --include /*.age.json -- fixture:backups/db' ] || exit 2
    [ "$FIXTURE_SIZE" != unavailable ] || exit 1
    printf '%s\n' "$FIXTURE_SIZE" ;;
  about)
    [ "$*" = 'about fixture:backups/db --json' ] || exit 2
    [ "$FIXTURE_QUOTA" != unavailable ] || exit 1
    printf '%s\n' "$FIXTURE_QUOTA" ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "rclone"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Run("destination only", func(t *testing.T) {
		t.Setenv("FIXTURE_BACKEND", "drive")
		got, err := (Catalog{Destination: "fixture:backups/db"}).storageDestination(context.Background())
		if err != nil || got != (storageDestination{Destination: "fixture:backups/db", Backend: "drive"}) {
			t.Fatalf("destination = %+v, %v", got, err)
		}
	})
	for _, tc := range []struct{ backend, size, quota, want string }{
		{"drive", `{"bytes":42,"sizeless":0}`, `{"total":1000,"used":700,"free":300}`,
			`{"total":1000,"used":700,"free":300,"destination":"fixture:backups/db","backend":"drive","backupBytes":42}`},
		{"local", `{"bytes":0,"sizeless":0}`, `{"total":1000,"free":300}`,
			`{"total":1000,"used":null,"free":300,"destination":"fixture:backups/db","backend":"local","backupBytes":0}`},
		{"s3", `{"bytes":9,"sizeless":0}`, "unavailable",
			`{"total":null,"used":null,"free":null,"destination":"fixture:backups/db","backend":"s3","backupBytes":9}`},
		{"sftp", "unavailable", `{"used":700}`,
			`{"total":null,"used":700,"free":null,"destination":"fixture:backups/db","backend":"sftp","backupBytes":null}`},
		{"drive", `{"bytes":5,"sizeless":1}`, "unavailable",
			`{"total":null,"used":null,"free":null,"destination":"fixture:backups/db","backend":"drive","backupBytes":null}`},
	} {
		t.Run(tc.backend+tc.size, func(t *testing.T) {
			t.Setenv("FIXTURE_BACKEND", tc.backend)
			t.Setenv("FIXTURE_SIZE", tc.size)
			t.Setenv("FIXTURE_QUOTA", tc.quota)
			got, err := (Catalog{Destination: "fixture:backups/db"}).Quota(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(got)
			if err != nil || string(raw) != tc.want {
				t.Fatalf("got %s (%v), want %s", raw, err, tc.want)
			}
		})
	}
}
