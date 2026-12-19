package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lelianto/dbraft/internal/config"
)

// Outcome represents the result of an audited operation.
type Outcome string

const (
	OutcomeSuccess Outcome = "success"
	OutcomeDenied  Outcome = "denied"
	OutcomeError   Outcome = "error"
)

// Event is the canonical redacted audit record shared across CLI, worker, and dashboard.
type Event struct {
	Timestamp string  `json:"timestamp"`
	Actor     string  `json:"actor"`
	Workspace string  `json:"workspace,omitempty"`
	Action    string  `json:"action"`
	Resource  string  `json:"resource"`
	Outcome   Outcome `json:"outcome"`
	Detail    string  `json:"detail"`
}

var (
	secretPattern = regexp.MustCompile(`(?i)(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?):\/\/\S+|AGE-SECRET-KEY-\S+|(?:Bearer|Basic)\s+\S+|(?:password|secret|token|api[_-]?key|access[_-]?key|private[_-]?key)=\S+`)
	mu            sync.Mutex
)

// Redact strips secrets and control characters from audit fields before persistence.
func Redact(value string, maxLen int) string {
	clean := secretPattern.ReplaceAllString(value, "[redacted]")
	clean = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, clean)
	clean = strings.TrimSpace(clean)
	if maxLen > 0 && len(clean) > maxLen {
		clean = clean[:maxLen]
	}
	return clean
}

// Record appends a redacted JSONL audit event when DBRAFT_AUDIT_LOG_FILE is configured.
// Audit logging fails safely and never interrupts or leaks secrets into calling workflows.
func Record(actor, action, resource string, outcome Outcome, detail string) {
	path := strings.TrimSpace(config.Env("AUDIT_LOG_FILE"))
	if path == "" {
		return
	}
	_ = RecordToFile(path, Event{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Actor:     actor,
		Action:    action,
		Resource:  resource,
		Outcome:   outcome,
		Detail:    detail,
	})
}

// RecordToFile writes a redacted Event as a single JSON line with 0600 permissions.
func RecordToFile(path string, ev Event) error {
	cleanPath := filepath.Clean(path)
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if ev.Outcome != OutcomeSuccess && ev.Outcome != OutcomeDenied && ev.Outcome != OutcomeError {
		ev.Outcome = OutcomeError
	}
	ev.Actor = Redact(ev.Actor, 120)
	if ev.Actor == "" {
		ev.Actor = "system"
	}
	ev.Workspace = Redact(ev.Workspace, 120)
	ev.Action = Redact(ev.Action, 80)
	ev.Resource = Redact(ev.Resource, 120)
	ev.Detail = Redact(ev.Detail, 240)

	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(cleanPath), 0o700); err != nil {
		return err
	}
	// #nosec G304 G703 -- path is explicitly cleaned and operator-configured via DBRAFT_AUDIT_LOG_FILE.
	f, err := os.OpenFile(cleanPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}
