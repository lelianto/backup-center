package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lelianto/backup-center/internal/remote"
)

type testCatalog struct {
	verified []string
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
