package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRedactRemovesSecrets(t *testing.T) {
	raw := "failed postgres://admin:SuperSecret123@db.internal:5432/prod Bearer tok_abc123 AGE-SECRET-KEY-1QQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQQ password=mysecret"
	got := Redact(raw, 500)
	for _, secret := range []string{"SuperSecret123", "tok_abc123", "AGE-SECRET-KEY-", "mysecret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("redacted output leaked secret %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "[redacted]") {
		t.Fatalf("expected [redacted] placeholder in %q", got)
	}
}

func TestRecordToFilePersistsRedactedJSONLWithPrivatePermissions(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "audit.jsonl")

	if err := RecordToFile(logPath, Event{
		Actor:    "worker",
		Action:   "worker.auth_denied",
		Resource: "/manage/history",
		Outcome:  OutcomeDenied,
		Detail:   "rejected Bearer super-secret-worker-token",
	}); err != nil {
		t.Fatalf("RecordToFile failed: %v", err)
	}

	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if strings.Contains(string(raw), "super-secret-worker-token") {
		t.Fatalf("audit file leaked bearer token: %s", string(raw))
	}

	var decoded Event
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(raw))), &decoded); err != nil {
		t.Fatalf("invalid jsonl: %v", err)
	}
	if decoded.Action != "worker.auth_denied" || decoded.Outcome != OutcomeDenied {
		t.Fatalf("unexpected decoded event: %+v", decoded)
	}
}
