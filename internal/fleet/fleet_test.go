package fleet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFleetRBACAndTenantIsolation(t *testing.T) {
	mgr := NewManager("1.0.0")
	if err := mgr.RegisterDatabase(DatabaseRecord{ID: "db-a", TenantID: "tenant-a", Name: "Alpha", Engine: "postgres", Environment: "production"}); err != nil {
		t.Fatalf("register db-a: %v", err)
	}
	if err := mgr.RegisterDatabase(DatabaseRecord{ID: "db-b", TenantID: "tenant-b", Name: "Beta", Engine: "postgres", Environment: "production"}); err != nil {
		t.Fatalf("register db-b: %v", err)
	}

	mgr.GrantRole(RoleBinding{UserID: "alice", TenantID: "tenant-a", DatabaseID: "db-a", Role: RoleOperator})
	mgr.GrantRole(RoleBinding{UserID: "bob", TenantID: "tenant-a", DatabaseID: "db-a", Role: RoleViewer})

	// Operator can trigger backup on own database, not delete retention, not access tenant-b.
	if !mgr.Authorize("alice", "tenant-a", "db-a", ActionBackup) {
		t.Fatal("operator should be allowed to trigger backup")
	}
	if mgr.Authorize("alice", "tenant-a", "db-a", ActionDeleteRetention) {
		t.Fatal("operator must not be allowed to delete retention")
	}
	if mgr.Authorize("alice", "tenant-b", "db-b", ActionRead) {
		t.Fatal("tenant-a operator must not read tenant-b database")
	}
	if mgr.Authorize("bob", "tenant-a", "db-a", ActionBackup) {
		t.Fatal("viewer must not trigger backup")
	}
}

func TestAgentRegistrationCompatibilityAndConcurrency(t *testing.T) {
	mgr := NewManager("1.2.0")
	// Incompatible major version agent must fail closed.
	if err := mgr.RegisterAgent(Agent{ID: "ag-old", TenantID: "tenant-a", Version: "2.0.0", Token: strings.Repeat("t", 32), MaxConcurrency: 2}); !errors.Is(err, ErrIncompatibleAgent) {
		t.Fatalf("expected ErrIncompatibleAgent, got %v", err)
	}

	if err := mgr.RegisterAgent(Agent{ID: "ag-1", TenantID: "tenant-a", Version: "1.1.0", Token: strings.Repeat("a", 32), MaxConcurrency: 1}); err != nil {
		t.Fatalf("register agent: %v", err)
	}
	// Concurrency limit = 1: second concurrent job must fail closed.
	job1, err := mgr.StartJob(context.Background(), "tenant-a", "ag-1", "db-a")
	if err != nil {
		t.Fatalf("start job1: %v", err)
	}
	if _, err := mgr.StartJob(context.Background(), "tenant-a", "ag-1", "db-a"); !errors.Is(err, ErrConcurrencyLimit) {
		t.Fatalf("expected ErrConcurrencyLimit, got %v", err)
	}
	if err := mgr.CompleteJob(job1.ID, JobSucceeded, ""); err != nil {
		t.Fatalf("complete job1: %v", err)
	}
	// Now a new job can start.
	if _, err := mgr.StartJob(context.Background(), "tenant-a", "ag-1", "db-a"); err != nil {
		t.Fatalf("expected second job after completion: %v", err)
	}
}

func TestAuditLogSecretRedactionAndNotifications(t *testing.T) {
	mgr := NewManager("1.0.0")
	mgr.RecordAudit(AuditEvent{
		Actor:    "alice",
		TenantID: "tenant-a",
		Action:   ActionBackup,
		Resource: "db-a",
		Details:  "PGPASSWORD=supersecret token=ghp_1234567890abcdef",
	})
	events := mgr.AuditEvents("tenant-a")
	if len(events) != 1 {
		t.Fatalf("expected 1 audit event, got %d", len(events))
	}
	if strings.Contains(events[0].Details, "supersecret") || strings.Contains(events[0].Details, "ghp_1234567890abcdef") {
		t.Fatalf("secrets leaked into audit log: %q", events[0].Details)
	}

	var delivered []Notification
	notifier := NewNotifier(func(_ context.Context, ch Channel, n Notification) error {
		delivered = append(delivered, n)
		return nil
	})
	err := notifier.Send(context.Background(), []Channel{ChannelSlack, ChannelDiscord, ChannelEmail, ChannelWebhook}, Notification{
		Severity: "critical",
		Title:    "Backup failed",
		Message:  "Failed with secret=topsecretvalue",
	})
	if err != nil {
		t.Fatalf("notifier failed: %v", err)
	}
	if len(delivered) != 4 {
		t.Fatalf("expected 4 channel deliveries, got %d", len(delivered))
	}
	if strings.Contains(delivered[0].Message, "topsecretvalue") {
		t.Fatalf("secret leaked into notification: %q", delivered[0].Message)
	}
}

func TestFleetHTTPAPIAndSDKTenantIsolation(t *testing.T) {
	mgr := NewManager("1.0.0")
	_ = mgr.RegisterDatabase(DatabaseRecord{ID: "db-a", TenantID: "tenant-a", Name: "Alpha", Engine: "postgres", Environment: "prod"})
	_ = mgr.RegisterDatabase(DatabaseRecord{ID: "db-b", TenantID: "tenant-b", Name: "Beta", Engine: "postgres", Environment: "prod"})
	tokA := strings.Repeat("A", 32)
	tokB := strings.Repeat("B", 32)
	mgr.RegisterAPIToken(tokA, "tenant-a", "alice", RoleAdmin)
	mgr.RegisterAPIToken(tokB, "tenant-b", "bob", RoleAdmin)

	srv := httptest.NewServer(mgr.HTTPHandler())
	defer srv.Close()

	clientA := NewClient(srv.URL, tokA, srv.Client())
	dbsA, err := clientA.ListDatabases(context.Background())
	if err != nil {
		t.Fatalf("clientA ListDatabases: %v", err)
	}
	if len(dbsA) != 1 || dbsA[0].ID != "db-a" {
		t.Fatalf("tenant isolation failed for tenant-a: %+v", dbsA)
	}

	// Unauthenticated request rejected with 401.
	resp, err := http.Get(srv.URL + "/v1/databases")
	if err != nil {
		t.Fatalf("http get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// Heartbeat & offline staleness detection.
	_ = mgr.RegisterAgent(Agent{ID: "ag-hb", TenantID: "tenant-a", Version: "1.0.0", Token: strings.Repeat("z", 32), MaxConcurrency: 1})
	now := time.Now().UTC()
	mgr.Heartbeat("ag-hb", now.Add(-10*time.Minute))
	if mgr.IsAgentHealthy("ag-hb", now, 2*time.Minute) {
		t.Fatal("expected stale agent to be unhealthy")
	}
}
