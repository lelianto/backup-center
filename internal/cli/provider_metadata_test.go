package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/dbraft/internal/backup"
	"github.com/lelianto/dbraft/internal/config"
	"github.com/lelianto/dbraft/internal/postgres"
	"github.com/lelianto/dbraft/internal/remote"
)

type metadataTransport func(*http.Request) (*http.Response, error)

func (f metadataTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type metadataFixture struct{}

func (metadataFixture) Export(_ context.Context, w io.Writer) error {
	_, err := io.WriteString(w, "synthetic dump")
	return err
}

func TestHostedMetadataBackup(t *testing.T) {
	t.Setenv("DBRAFT_SUPABASE_PROJECT_REF", "fixture-ref")
	t.Setenv("DBRAFT_SUPABASE_API_TOKEN", "fixture-supabase-token")
	t.Setenv("DBRAFT_NEON_PROJECT_ID", "fixture-project")
	t.Setenv("DBRAFT_NEON_API_KEY", "fixture-neon-key")
	t.Setenv("BACKUP_SUPABASE_API_TOKEN", "")
	t.Setenv("BACKUP_NEON_API_KEY", "")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := "Bearer fixture-neon-key"
		if r.Host == "api.supabase.com" {
			expected = "Bearer fixture-supabase-token"
		}
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != expected {
			t.Error("mock received unexpected method or authorization")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/projects/failure-ref":
			w.Header().Set("Location", "https://unexpected.example/credentials")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/v1/projects/fixture-ref":
			io.WriteString(w, `{"ref":"fixture-ref","name":"synthetic","region":"test","service_key":"must-not-appear"}`)
		case "/v1/projects/fixture-ref/storage/buckets":
			io.WriteString(w, `[{"id":"fixture-bucket","name":"fixture-bucket","public":false}]`)
		case "/v1/projects/fixture-ref/functions":
			io.WriteString(w, `[{"slug":"fixture-function","version":2,"verify_jwt":true}]`)
		case "/api/v2/projects/fixture-project/branches":
			if r.URL.Query().Get("cursor") == "second" {
				io.WriteString(w, `{"branches":[{"id":"br-second"}]}`)
			} else {
				io.WriteString(w, `{"branches":[{"id":"br-first"}],"pagination":{"next":"second"}}`)
			}
		case "/api/v2/projects/fixture-project/branches/br-first/roles":
			io.WriteString(w, `{"roles":[{"name":"fixture-owner","password":"must-not-appear"}]}`)
		case "/api/v2/projects/fixture-project/branches/br-second/roles":
			io.WriteString(w, `{"roles":[{"name":"fixture-reader"}]}`)
		case "/api/v2/projects/fixture-project/endpoints":
			io.WriteString(w, `{"endpoints":[{"id":"ep-fixture","branch_id":"br-second","connection_uri":"must-not-appear"}]}`)
		default:
			t.Errorf("unexpected provider route %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	mockURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = metadataTransport(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Host = r.URL.Host
		r.URL.Scheme, r.URL.Host = mockURL.Scheme, mockURL.Host
		return server.Client().Transport.RoundTrip(r)
	})

	fixtureDir := os.Getenv("DBRAFT_HOSTED_METADATA_FIXTURE")
	for _, tc := range []struct {
		provider, source string
		expected         []string
	}{
		{"supabase", "supabase", []string{"fixture-ref", "fixture-bucket", "fixture-function"}},
		{"neon", "postgres", []string{"br-first/fixture-owner", "br-second/fixture-reader", "br-second/ep-fixture"}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			var source backup.Source = metadataFixture{}
			if fixtureDir != "" {
				source = postgres.Source{}
			}
			wrapped, err := withProviderMetadata(source, tc.source, tc.provider)
			if err != nil {
				t.Fatal(err)
			}
			var data []byte
			if fixtureDir == "" {
				var buffer bytes.Buffer
				if err := wrapped.Export(ctx, &buffer); err != nil {
					t.Fatal(err)
				}
				data = buffer.Bytes()
			} else {
				dest := config.Env("REMOTE")
				id := "metadata-" + tc.provider
				if _, err := remote.Run(ctx, wrapped, config.Env("AGE_RECIPIENT"), dest, id+".age"); err != nil {
					t.Fatal(err)
				}
				output := filepath.Join(t.TempDir(), "recovered.zip")
				if _, err := (remote.Catalog{Destination: dest}).Restore(ctx, id, filepath.Join(fixtureDir, "identity"), output); err != nil {
					t.Fatal(err)
				}
				data, err = os.ReadFile(output)
				if err != nil {
					t.Fatal(err)
				}
			}
			archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil || len(archive.File) != 2 {
				t.Fatalf("invalid metadata backup ZIP: %v", err)
			}
			readEntry := func(name string) []byte {
				t.Helper()
				file, err := archive.Open(name)
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				raw, err := io.ReadAll(file)
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			metadata := readEntry("provider-metadata.json")
			var bundle struct {
				Provider, Checksum string
				Resources          json.RawMessage
			}
			if json.Unmarshal(metadata, &bundle) != nil || bundle.Provider != tc.provider ||
				bundle.Checksum != fmt.Sprintf("%x", sha256.Sum256(bundle.Resources)) {
				t.Fatal("invalid provider bundle")
			}
			for _, want := range tc.expected {
				if !strings.Contains(string(metadata), want) {
					t.Errorf("missing metadata %q", want)
				}
			}
			if bytes.Contains(metadata, []byte("must-not-appear")) || bytes.Contains(metadata, []byte("fixture-neon-key")) || bytes.Contains(metadata, []byte("fixture-supabase-token")) {
				t.Fatal("metadata contains a credential")
			}
			dump := readEntry("database.dump")
			if fixtureDir == "" {
				if string(dump) != "synthetic dump" {
					t.Fatal("database dump was changed")
				}
				return
			}
			path := filepath.Join(t.TempDir(), "database.dump")
			if err := os.WriteFile(path, dump, 0600); err != nil {
				t.Fatal(err)
			}
			target := "restore_metadata_" + tc.provider
			if out, err := exec.CommandContext(ctx, "pg_restore", "--exit-on-error", "--single-transaction", "--dbname", target, path).CombinedOutput(); err != nil {
				t.Fatalf("native restore: %v: %s", err, out)
			}
			out, err := exec.CommandContext(ctx, "psql", "-XAt", "-d", target, "-c", "SELECT count(*) FROM drill_rows").Output()
			if err != nil || strings.TrimSpace(string(out)) != "2" {
				t.Fatalf("restored fixture count: %q, %v", out, err)
			}
		})
	}

	t.Setenv("DBRAFT_SUPABASE_PROJECT_REF", "failure-ref")
	wrapped, err := withProviderMetadata(metadataFixture{}, "supabase", "supabase")
	if err != nil {
		t.Fatal(err)
	}
	var unpublished bytes.Buffer
	if err := wrapped.Export(context.Background(), &unpublished); err == nil || unpublished.Len() != 0 {
		t.Fatal("provider failure produced a backup")
	}
	if fixtureDir != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := remote.Run(ctx, wrapped, config.Env("AGE_RECIPIENT"), config.Env("REMOTE"), "provider-failed.age"); err == nil {
			t.Fatal("encrypted backup succeeded after provider failure")
		}
		for _, name := range []string{"provider-failed.age", "provider-failed.age.json"} {
			if _, err := os.Stat(filepath.Join(fixtureDir, "hosted-metadata", name)); !os.IsNotExist(err) {
				t.Fatalf("provider failure did not leave %s absent: %v", name, err)
			}
		}
	}
}
