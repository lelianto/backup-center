package worker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSendMQDelivery(t *testing.T) {
	token := strings.Repeat("s", 32)
	dir := t.TempDir()
	var calls atomic.Int32
	started := make(chan struct{})
	var release sync.Once
	complete := make(chan struct{})
	finishFirst := func() { release.Do(func() { close(complete) }) }
	t.Cleanup(finishFirst)
	runner := func(ctx context.Context, _ string, beforeUpload func() error) error {
		if err := beforeUpload(); err != nil {
			return err
		}
		if calls.Add(1) == 1 {
			close(started)
			<-complete
		}
		return ctx.Err()
	}
	w, err := New(token, dir, runner)
	if err != nil {
		t.Fatal(err)
	}
	deliver := func(delivery, attempt, auth string, extras map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := httptest.NewRequest("POST", "/backup", nil).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("X-SendMQ-Delivery-Id", delivery)
		r.Header.Set("X-SendMQ-Job-Id", "job-"+attempt)
		r.Header.Set("X-SendMQ-Attempt", attempt)
		for key, value := range extras {
			r.Header.Add(key, value)
		}
		out := httptest.NewRecorder()
		w.ServeHTTP(out, r)
		return out
	}
	if out := deliver("delivery-1", "1", "wrong", nil); out.Code != 401 || calls.Load() != 0 {
		t.Fatalf("delivery ID bypassed authentication: %d", out.Code)
	}
	for _, headers := range []map[string]string{{"Idempotency-Key": "manual"}, {"X-SendMQ-Delivery-Id": "duplicate"}} {
		if out := deliver("delivery-1", "1", token, headers); out.Code != 400 || calls.Load() != 0 {
			t.Fatalf("ambiguous identity was accepted: %d", out.Code)
		}
	}

	first := deliver("delivery-1", "1", token, nil)
	expected := fmt.Sprintf("smq-%x", sha256.Sum256([]byte("delivery-1")))
	var rec Record
	if first.Code != 202 || json.Unmarshal(first.Body.Bytes(), &rec) != nil || rec.ID != expected || rec.Status != "running" {
		t.Fatalf("first delivery: %d %s", first.Code, first.Body)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("accepted delivery did not start")
	}
	persisted, err := os.ReadFile(filepath.Join(dir, expected+".json"))
	var running Record
	if err != nil || json.Unmarshal(persisted, &running) != nil ||
		running.Status != "running" || running.UploadState != "started" {
		t.Errorf("upload must be marked in progress before completion: %s (%v)", persisted, err)
	}
	if out := deliver("delivery-1", "2", token, nil); out.Code != 202 || calls.Load() != 1 {
		t.Fatalf("active delivery was not acknowledged idempotently: %d", out.Code)
	}
	if out := deliver("delivery-2", "1", token, nil); out.Code != 503 {
		t.Fatalf("another execution bypassed the worker gate: %d", out.Code)
	}
	finishFirst()
	w.mu.Lock()
	w.mu.Unlock()

	w, err = New(token, dir, runner)
	if err != nil {
		t.Fatal(err)
	}
	retry := deliver("delivery-1", "3", token, nil)
	if retry.Code != 200 || json.Unmarshal(retry.Body.Bytes(), &rec) != nil || rec.ID != expected ||
		rec.Status != "succeeded" || calls.Load() != 1 {
		t.Fatalf("delivery retried after restart or failed after HTTP cancellation: %d %s", retry.Code, retry.Body)
	}
	if out := request(w, token, expected); out.Code != 400 || calls.Load() != 1 {
		t.Fatalf("manual execution accepted a reserved SendMQ ID: %d", out.Code)
	}
	second := deliver("delivery-2", "2", token, nil)
	w.mu.Lock()
	w.mu.Unlock()
	if second.Code != 202 || calls.Load() != 2 {
		t.Fatalf("new delivery: %d (%d calls)", second.Code, calls.Load())
	}
	get := httptest.NewRequest(http.MethodGet, "/backup", nil)
	get.Header.Set("Authorization", "Bearer "+token)
	get.Header.Set("Idempotency-Key", expected)
	out := httptest.NewRecorder()
	w.ServeHTTP(out, get)
	if out.Code != 200 || out.Body.String() != retry.Body.String() {
		t.Fatalf("could not lookup successful trial: %d %s", out.Code, out.Body)
	}
	interruptedID := fmt.Sprintf("smq-%x", sha256.Sum256([]byte("interrupted")))
	data, err := json.Marshal(Record{ID: interruptedID, Status: "running", Started: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, interruptedID+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if out := deliver("interrupted", "2", token, nil); out.Code != 409 || calls.Load() != 2 {
		t.Fatalf("interrupted delivery was retried: %d", out.Code)
	}

}
