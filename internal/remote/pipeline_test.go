package remote

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type fixture struct{ fail bool }
type emptyFixture struct{}

func (emptyFixture) Export(context.Context, io.Writer) error { return nil }

func (s fixture) Export(_ context.Context, w io.Writer) error {
	_, e := io.WriteString(w, "synthetic secret")
	if s.fail {
		return errors.New("export failed")
	}
	return e
}
func TestPipeline(t *testing.T) {
	for _, bin := range []string{"age", "age-keygen", "rclone"} {
		if _, e := exec.LookPath(bin); e != nil {
			t.Skip("missing " + bin)
		}
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "manifest-key")
	if e := os.WriteFile(key, []byte(strings.Repeat("k", 32)), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("BACKUP_MANIFEST_KEY_FILE", key)
	identity := filepath.Join(dir, "identity")
	if e := exec.Command("age-keygen", "-o", identity).Run(); e != nil {
		t.Fatal(e)
	}
	pub, e := exec.Command("age-keygen", "-y", identity).Output()
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("RCLONE_CONFIG_FIXTURE_TYPE", "local")
	dest := "fixture:" + dir
	ctx := context.Background()
	r, e := Run(ctx, fixture{}, strings.TrimSpace(string(pub)), dest, "good.age")
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(dir, "good.age"))
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(raw), "synthetic secret") {
		t.Fatal("plaintext leaked")
	}
	m, e := LoadManifest(filepath.Join(dir, "good.age.json"))
	if e != nil {
		t.Fatal(e)
	}
	if m.SHA256 != r.SHA256 {
		t.Fatal("manifest mismatch")
	}
	catalog := Catalog{Destination: dest}
	if ids, err := catalog.List(ctx); err != nil || !slices.Equal(ids, []string{"good"}) {
		t.Fatalf("unexpected catalog: %v, %v", ids, err)
	}
	if verified, err := catalog.Verify(ctx, "good"); err != nil || verified.Signature != m.Signature {
		t.Fatalf("catalog verification failed: %v", err)
	}
	if complete, err := catalog.Reconcile(ctx, "good"); err != nil || !complete {
		t.Fatalf("completed artifact not recovered: %v %v", complete, err)
	}
	if complete, err := catalog.Reconcile(ctx, "missing"); err != nil || complete {
		t.Fatalf("absent artifact not retryable: %v %v", complete, err)
	}
	if e = os.WriteFile(filepath.Join(dir, "orphan.age"), []byte("incomplete"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, err := catalog.Reconcile(ctx, "orphan"); err == nil {
		t.Fatal("partial upload reported safe to retry")
	}
	manifest, err := os.ReadFile(filepath.Join(dir, "good.age.json"))
	if err != nil {
		t.Fatal(err)
	}
	if e = os.WriteFile(filepath.Join(dir, "copied.age.json"), manifest, 0600); e != nil {
		t.Fatal(e)
	}
	if _, err := catalog.Verify(ctx, "copied"); !errors.Is(err, ErrUnverified) {
		t.Fatalf("manifest accepted for a different path: %v", err)
	}

	out := filepath.Join(dir, "restored")
	if _, e = RestoreArchive(ctx, m, identity, out); e != nil {
		t.Fatal(e)
	}
	plain, e := os.ReadFile(out)
	if e != nil || string(plain) != "synthetic secret" {
		t.Fatal("round trip failed")
	}
	if _, e = Run(ctx, fixture{true}, strings.TrimSpace(string(pub)), dest, "bad.age"); e == nil {
		t.Fatal("expected failure")
	}
	if _, e = os.Stat(filepath.Join(dir, "bad.age")); !os.IsNotExist(e) {
		t.Fatal("failed export uploaded")
	}
	if _, err := Run(ctx, emptyFixture{}, strings.TrimSpace(string(pub)), dest, "empty.age"); err == nil {
		t.Fatal("expected empty export to fail")
	}
	for _, name := range []string{"empty.age", "empty.age.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("empty export published %s: %v", name, err)
		}
	}
	blocked := errors.New("upload boundary not persisted")
	if _, err := RunWithUploadCheck(ctx, fixture{}, strings.TrimSpace(string(pub)), dest, "blocked.age",
		func() error { return blocked }); !errors.Is(err, blocked) {
		t.Fatalf("upload boundary error lost: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "blocked.age")); !os.IsNotExist(err) {
		t.Fatalf("backup uploaded after failed upload boundary: %v", err)
	}
	if e = os.WriteFile(filepath.Join(dir, "good.age"), []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = Verify(ctx, m); e == nil {
		t.Fatal("corruption accepted")
	}
	if _, err := catalog.Verify(ctx, "good"); !errors.Is(err, ErrUnverified) {
		t.Fatalf("catalog accepted corrupt backup: %v", err)
	}
}
