package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/dbraft/internal/remote"
)

func TestManagementBackupFreshness(t *testing.T) {
	now := time.Now().UTC()
	deliveryToken, managementToken := strings.Repeat("w", 32), strings.Repeat("m", 32)
	scheduledID := "smq-" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name    string
		records []Record
		query   string
		token   string
		code    int
		status  string
	}{
		{"no backup", nil, "900", managementToken, 503, "missing"},
		{"manual backup", []Record{{ID: "manual", Status: "succeeded", Started: now, Finished: now}}, "900", managementToken, 503, "missing"},
		{"stale backup", []Record{{ID: scheduledID, Status: "succeeded", Started: now.Add(-time.Hour), Finished: now}}, "900", managementToken, 503, "stale"},
		{"fresh backup", []Record{{ID: scheduledID, Status: "succeeded", Started: now.Add(-time.Minute), Finished: now}}, "900", managementToken, 200, "fresh"},
		{"failure", []Record{{ID: scheduledID, Status: "failed", Started: now, Finished: now}}, "900", managementToken, 503, "missing"},
		{"incomplete record", []Record{{ID: scheduledID, Status: "succeeded", Started: now}}, "900", managementToken, 503, "missing"},
		{"future record", []Record{{ID: scheduledID, Status: "succeeded", Started: now, Finished: now.Add(time.Hour)}}, "900", managementToken, 503, "missing"},
		{"invalid threshold", nil, "0", managementToken, 400, ""},
		{"delivery credential", nil, "900", deliveryToken, 401, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			w, err := New(deliveryToken, dir, func(context.Context, string, func() error) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			for _, record := range tc.records {
				data, err := json.Marshal(record)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, record.ID+".json"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			req := httptest.NewRequest(http.MethodGet, "/manage/backup-freshness?maxAgeSeconds="+tc.query, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			out := httptest.NewRecorder()
			w.Management(managementToken, &testCatalog{}).ServeHTTP(out, req)
			var body struct{ Status string }
			if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil || out.Code != tc.code || body.Status != tc.status {
				t.Fatalf("got %d %s, want %d and status %q", out.Code, out.Body, tc.code, tc.status)
			}
		})
	}
}

type testCatalog struct {
	verified []string
	deleted  []string
}

func (c *testCatalog) List(context.Context) ([]string, error) {
	return []string{"newest", "second", "older", "tampered"}, nil
}

func (c *testCatalog) Verify(_ context.Context, id string) (remote.Manifest, error) {
	c.verified = append(c.verified, id)
	age := map[string]int{"newest": 2, "second": 3, "older": 5}[id]
	if age == 0 {
		return remote.Manifest{}, remote.ErrUnverified
	}
	return remote.Manifest{VerifiedAt: time.Now().Add(-time.Duration(age) * 24 * time.Hour)}, nil
}

func (c *testCatalog) Quota(context.Context) (any, error) {
	return map[string]int{"total": 100}, nil
}

func (c *testCatalog) Delete(_ context.Context, id string) error {
	c.deleted = append(c.deleted, id)
	return nil
}

func TestRetentionDeletesOnlyFreshlyVerifiedCandidates(t *testing.T) {
	token := strings.Repeat("m", 32)
	w, err := New(strings.Repeat("w", 32), t.TempDir(), func(context.Context, string, func() error) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	catalog := &testCatalog{}
	h := w.Management(token, catalog)
	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/manage/retention/delete?days=1&minKeep=2", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		return response
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"confirm":"","ids":["older"]}`, 400},
		{`{"confirm":"DELETE","ids":["older","older"]}`, 400},
		{`{"confirm":"DELETE","ids":["older","newest"]}`, 409},
		{`{"confirm":"DELETE","ids":["tampered"]}`, 409},
	} {
		if response := call(tc.body); response.Code != tc.want || len(catalog.deleted) != 0 {
			t.Fatalf("unexpected deletion from %s: %d %s", tc.body, response.Code, response.Body)
		}
	}
	if response := call(`{"confirm":"DELETE","ids":["older"]}`); response.Code != 200 || strings.Join(catalog.deleted, ",") != "older" {
		t.Fatalf("eligible archive was not deleted: %d %s", response.Code, response.Body)
	}
}

func TestDrainDoesNotInterruptActiveBackup(t *testing.T) {
	delivery := strings.Repeat("w", 32)
	management := strings.Repeat("m", 32)
	started := make(chan struct{})
	release := make(chan struct{}, 1)
	w, err := New(delivery, t.TempDir(), func(context.Context, string, func() error) error {
		close(started)
		<-release
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case release <- struct{}{}:
		default:
		}
	})
	done := make(chan int, 1)
	go func() { done <- request(w, delivery, "first").Code }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("backup did not start")
	}
	handler := w.Management(management, &testCatalog{})
	drain := func() int {
		req := httptest.NewRequest(http.MethodPost, "/manage/drain", nil)
		req.Header.Set("Authorization", "Bearer "+management)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	if got := drain(); got != http.StatusConflict {
		t.Fatalf("drain during a backup returned %d", got)
	}
	release <- struct{}{}
	if got := <-done; got != http.StatusOK {
		t.Fatalf("existing backup returned %d", got)
	}
	if got := drain(); got != http.StatusOK {
		t.Fatalf("idle worker drain returned %d", got)
	}
	if got := request(w, delivery, "second").Code; got != http.StatusServiceUnavailable {
		t.Fatalf("drained worker accepted another backup: %d", got)
	}
}

func TestManagementAccessAndRetention(t *testing.T) {
	workerToken := strings.Repeat("w", 32)
	managementToken := strings.Repeat("m", 32)
	w, err := New(workerToken, t.TempDir(), func(context.Context, string, func() error) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	catalog := &testCatalog{}
	handler := w.Management(managementToken, catalog)
	call := func(method, url, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		return out
	}
	url := "/manage/retention?days=1&minKeep=2"
	if out := call(http.MethodPost, url, workerToken); out.Code != 401 || len(catalog.verified) != 0 {
		t.Fatalf("delivery token accessed control plane: %d", out.Code)
	}
	if out := request(w, managementToken, "manual"); out.Code != 401 {
		t.Fatalf("management token started backup: %d", out.Code)
	}
	if out := call(http.MethodPost, "/manage/retention?days=1&minKeep=1", managementToken); out.Code != 400 {
		t.Fatalf("invalid retention floor accepted: %d", out.Code)
	}
	out := call(http.MethodPost, url, managementToken)
	var result struct {
		DryRun        bool
		VerifiedCount int
		Candidates    []string
		Unverified    []string
	}
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &result) != nil || !result.DryRun ||
		result.VerifiedCount != 3 || strings.Join(result.Candidates, ",") != "older" ||
		strings.Join(result.Unverified, ",") != "tampered" || len(catalog.verified) != 4 {
		t.Fatalf("unexpected dry run: %d %s", out.Code, out.Body.String())
	}
	for path, want := range map[string]int{
		"/manage/recovery?id=older":      200,
		"/manage/recovery?id=tampered":   422,
		"/manage/recovery?id=..%2Fother": 400,
		"/manage/delete":                 404,
	} {
		if out = call(http.MethodPost, path, managementToken); out.Code != want {
			t.Errorf("%s returned %d, want %d", path, out.Code, want)
		}
	}
	if out = request(w, workerToken, "manual"); out.Code != 200 {
		t.Fatal(out.Code)
	}
	if out = call(http.MethodGet, "/manage/history", managementToken); out.Code != 200 || !strings.Contains(out.Body.String(), "manual") {
		t.Fatalf("history unavailable: %d %s", out.Code, out.Body.String())
	}
}
