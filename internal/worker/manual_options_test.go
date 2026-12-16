package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestManualBackupTimeout(t *testing.T) {
	token := strings.Repeat("t", 32)
	var duration time.Duration
	w, err := New(token, t.TempDir(), func(ctx context.Context, _ string, _ func() error) error {
		deadline, _ := ctx.Deadline()
		duration = time.Until(deadline)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value string
		want  int
	}{
		{"7201", 400},
		{"0", 400},
		{"7200", 200},
	} {
		req := httptest.NewRequest(http.MethodPost, "/backup", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", "manual-"+tc.value)
		req.Header.Set("X-DBRaft-Timeout-Seconds", tc.value)
		out := httptest.NewRecorder()
		w.ServeHTTP(out, req)
		if out.Code != tc.want {
			t.Fatalf("timeout %s returned %d, want %d", tc.value, out.Code, tc.want)
		}
	}
	if duration < 119*time.Minute || duration > 120*time.Minute {
		t.Fatalf("worker used unexpected timeout %s", duration)
	}
}
