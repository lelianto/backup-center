// Package fleet implements Plan Utama 4: Database Fleet Management, covering
// database inventory, authenticated remote agents, policies, concurrency limits,
// RBAC, secret-redacted audit logs, multi-channel notifications, and HTTP API/SDK.
package fleet

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrIncompatibleAgent = errors.New("agent version is incompatible with control plane")
	ErrConcurrencyLimit  = errors.New("agent concurrency limit reached")
	ErrUnauthorized      = errors.New("unauthorized fleet operation")
)

type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
	RoleAuditor  Role = "auditor"
)

type Action string

const (
	ActionRead            Action = "read"
	ActionBackup          Action = "backup"
	ActionRestore         Action = "restore"
	ActionDeleteRetention Action = "delete_retention"
	ActionManagePolicy    Action = "manage_policy"
	ActionReadAudit       Action = "read_audit"
)

type DatabaseRecord struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenantId"`
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	Environment string `json:"environment"`
	Schedule    string `json:"schedule,omitempty"`
}

type RoleBinding struct {
	UserID     string
	TenantID   string
	DatabaseID string // "*" for all tenant databases
	Role       Role
}

type Agent struct {
	ID             string
	TenantID       string
	Version        string
	Token          string
	MaxConcurrency int
	LastHeartbeat  time.Time
	activeJobs     int
}

type JobStatus string

const (
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
)

type Job struct {
	ID         string    `json:"id"`
	TenantID   string    `json:"tenantId"`
	AgentID    string    `json:"agentId"`
	DatabaseID string    `json:"databaseId"`
	Status     JobStatus `json:"status"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type AuditEvent struct {
	Timestamp time.Time `json:"timestamp"`
	Actor     string    `json:"actor"`
	TenantID  string    `json:"tenantId"`
	Action    Action    `json:"action"`
	Resource  string    `json:"resource"`
	Details   string    `json:"details"`
}

type apiPrincipal struct {
	token    string
	tenantID string
	userID   string
	role     Role
}

type Manager struct {
	mu          sync.RWMutex
	coreVersion string
	databases   map[string]DatabaseRecord
	agents      map[string]*Agent
	bindings    []RoleBinding
	jobs        map[string]*Job
	audits      []AuditEvent
	tokens      []apiPrincipal
	seq         atomic.Int64
}

func NewManager(coreVersion string) *Manager {
	return &Manager{
		coreVersion: coreVersion,
		databases:   make(map[string]DatabaseRecord),
		agents:      make(map[string]*Agent),
		jobs:        make(map[string]*Job),
	}
}

func majorVersion(v string) (int, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	major, _, _ := strings.Cut(v, ".")
	return strconv.Atoi(major)
}

func (m *Manager) RegisterDatabase(db DatabaseRecord) error {
	if db.ID == "" || db.TenantID == "" || db.Engine == "" {
		return errors.New("database id, tenantId, and engine required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.databases[db.ID] = db
	return nil
}

func (m *Manager) GrantRole(binding RoleBinding) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bindings = append(m.bindings, binding)
}

func roleAllows(role Role, action Action) bool {
	switch role {
	case RoleAdmin:
		return true
	case RoleOperator:
		return action == ActionRead || action == ActionBackup || action == ActionRestore
	case RoleViewer:
		return action == ActionRead
	case RoleAuditor:
		return action == ActionRead || action == ActionReadAudit
	default:
		return false
	}
}

func (m *Manager) Authorize(userID, tenantID, databaseID string, action Action) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if db, ok := m.databases[databaseID]; ok && db.TenantID != tenantID {
		return false
	}
	for _, b := range m.bindings {
		if b.UserID == userID && b.TenantID == tenantID && (b.DatabaseID == databaseID || b.DatabaseID == "*") {
			if roleAllows(b.Role, action) {
				return true
			}
		}
	}
	return false
}

func (m *Manager) RegisterAgent(a Agent) error {
	if a.ID == "" || a.TenantID == "" || len(a.Token) < 32 || a.MaxConcurrency < 1 {
		return errors.New("valid agent id, tenantId, 32+ char token, and concurrency >= 1 required")
	}
	coreMaj, err1 := majorVersion(m.coreVersion)
	agMaj, err2 := majorVersion(a.Version)
	if err1 != nil || err2 != nil || coreMaj != agMaj {
		return fmt.Errorf("%w: agent=%s core=%s", ErrIncompatibleAgent, a.Version, m.coreVersion)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := a
	cp.LastHeartbeat = time.Now().UTC()
	m.agents[a.ID] = &cp
	return nil
}

func (m *Manager) Heartbeat(agentID string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ag, ok := m.agents[agentID]; ok {
		ag.LastHeartbeat = at
	}
}

func (m *Manager) IsAgentHealthy(agentID string, now time.Time, maxSkew time.Duration) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ag, ok := m.agents[agentID]
	if !ok || ag.LastHeartbeat.IsZero() {
		return false
	}
	return now.Sub(ag.LastHeartbeat) <= maxSkew
}

func (m *Manager) StartJob(ctx context.Context, tenantID, agentID, databaseID string) (Job, error) {
	if err := ctx.Err(); err != nil {
		return Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ag, ok := m.agents[agentID]
	if !ok || ag.TenantID != tenantID {
		return Job{}, ErrUnauthorized
	}
	if ag.activeJobs >= ag.MaxConcurrency {
		return Job{}, ErrConcurrencyLimit
	}
	ag.activeJobs++
	id := fmt.Sprintf("job-%d", m.seq.Add(1))
	job := &Job{
		ID:         id,
		TenantID:   tenantID,
		AgentID:    agentID,
		DatabaseID: databaseID,
		Status:     JobRunning,
		StartedAt:  time.Now().UTC(),
	}
	m.jobs[id] = job
	return *job, nil
}

func (m *Manager) CompleteJob(jobID string, status JobStatus, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[jobID]
	if !ok {
		return errors.New("unknown job ID")
	}
	if job.Status != JobRunning {
		return errors.New("job already completed")
	}
	job.Status = status
	job.FinishedAt = time.Now().UTC()
	job.Error = ScrubSecrets(errMsg)
	if ag, ok := m.agents[job.AgentID]; ok && ag.activeJobs > 0 {
		ag.activeJobs--
	}
	return nil
}

var secretKVPattern = regexp.MustCompile(`(?i)\b(password|pgpassword|secret|token|apikey|api_key|key|authorization)\s*[:=]\s*\S+`)

// ScrubSecrets redacts credential-like key/value pairs from logs, audits, and alerts.
func ScrubSecrets(input string) string {
	return secretKVPattern.ReplaceAllString(input, "$1=[REDACTED]")
}

func (m *Manager) RecordAudit(ev AuditEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	ev.Details = ScrubSecrets(ev.Details)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audits = append(m.audits, ev)
}

func (m *Manager) AuditEvents(tenantID string) []AuditEvent {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []AuditEvent
	for _, ev := range m.audits {
		if ev.TenantID == tenantID {
			out = append(out, ev)
		}
	}
	return out
}

func (m *Manager) RegisterAPIToken(token, tenantID, userID string, role Role) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens = append(m.tokens, apiPrincipal{token: token, tenantID: tenantID, userID: userID, role: role})
}

func (m *Manager) authenticateHeader(header string) (apiPrincipal, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.tokens {
		if len(p.token) >= 32 && subtle.ConstantTimeCompare([]byte(header), []byte("Bearer "+p.token)) == 1 {
			return p, true
		}
	}
	return apiPrincipal{}, false
}

// HTTPHandler exposes the tenant-isolated Fleet Management HTTP API.
func (m *Manager) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		principal, ok := m.authenticateHeader(r.Header.Get("Authorization"))
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "unauthorized"})
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/databases":
			m.mu.RLock()
			items := make([]DatabaseRecord, 0)
			for _, db := range m.databases {
				if db.TenantID == principal.tenantID {
					items = append(items, db)
				}
			}
			m.mu.RUnlock()
			slices.SortFunc(items, func(a, b DatabaseRecord) int { return strings.Compare(a.ID, b.ID) })
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/audits":
			if !roleAllows(principal.role, ActionReadAudit) {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "forbidden"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": m.AuditEvents(principal.tenantID)})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
		}
	})
}

// Client is the Go SDK client for the Fleet Management API.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewClient(baseURL, token string, client *http.Client) *Client {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, http: client}
}

func (c *Client) ListDatabases(ctx context.Context) ([]DatabaseRecord, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/databases", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fleet API returned status %d", resp.StatusCode)
	}
	var payload struct {
		Items []DatabaseRecord `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

// Multi-channel notifications with secret redaction.
type Channel string

const (
	ChannelSlack   Channel = "slack"
	ChannelDiscord Channel = "discord"
	ChannelEmail   Channel = "email"
	ChannelWebhook Channel = "webhook"
)

type Notification struct {
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Message  string `json:"message"`
}

type SenderFunc func(ctx context.Context, ch Channel, n Notification) error

type Notifier struct {
	sender SenderFunc
}

func NewNotifier(sender SenderFunc) *Notifier {
	return &Notifier{sender: sender}
}

func (n *Notifier) Send(ctx context.Context, channels []Channel, msg Notification) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if n.sender == nil {
		return errors.New("notification sender required")
	}
	sanitized := Notification{
		Severity: msg.Severity,
		Title:    ScrubSecrets(msg.Title),
		Message:  ScrubSecrets(msg.Message),
	}
	var errs []error
	for _, ch := range channels {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := n.sender(ctx, ch, sanitized); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", ch, err))
		}
	}
	return errors.Join(errs...)
}
