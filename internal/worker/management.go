package worker

import (
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lelianto/backup-center/internal/remote"
	"github.com/lelianto/backup-center/internal/retention"
)

type Catalog interface {
	List(context.Context) ([]string, error)
	Verify(context.Context, string) (remote.Manifest, error)
	Quota(context.Context) (any, error)
}

// Management serves private control-plane requests with an independent credential.
func (w *Worker) Management(token string, catalog Catalog) http.Handler {
	expensive := make(chan struct{}, 1)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		rw.Header().Set("Content-Type", "application/json")
		if len(token) < 32 || token == w.token || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			managementJSON(rw, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
			return
		}

		query := r.URL.Query()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		var data any
		var err error
		switch {
		case r.Method == "GET" && r.URL.Path == "/manage/history":
			data, err = w.records(ctx)
		case r.Method == "GET" && r.URL.Path == "/manage/alerts":
			var records []Record
			records, err = w.records(ctx)
			data = map[string]any{"items": backupAlerts(records, time.Now())}
		case r.Method == "GET" && r.URL.Path == "/manage/storage":
			quotaCtx, stop := context.WithTimeout(ctx, 15*time.Second)
			defer stop()
			data, err = catalog.Quota(quotaCtx)
		case r.Method == "GET" && r.URL.Path == "/manage/recovery":
			var ids []string
			ids, err = catalog.List(ctx)
			slices.Sort(ids)
			data = map[string]any{"items": ids}
		case r.Method == "POST" && (r.URL.Path == "/manage/recovery" || r.URL.Path == "/manage/retention"):
			select {
			case expensive <- struct{}{}:
				defer func() { <-expensive }()
			default:
				managementJSON(rw, http.StatusServiceUnavailable, map[string]string{"error": "Verification already running"})
				return
			}
			if r.URL.Path == "/manage/recovery" {
				id := query.Get("id")
				if !idPattern.MatchString(id) {
					managementJSON(rw, http.StatusBadRequest, map[string]string{"error": "Invalid backup ID"})
					return
				}
				var manifest remote.Manifest
				manifest, err = catalog.Verify(ctx, id)
				if errors.Is(err, remote.ErrUnverified) && ctx.Err() == nil {
					managementJSON(rw, http.StatusUnprocessableEntity, map[string]string{"error": "Backup could not be verified"})
					return
				}
				data = map[string]any{"verified": true, "manifest": manifest}
			} else {
				days, _ := strconv.Atoi(query.Get("days"))
				minKeep, _ := strconv.Atoi(query.Get("minKeep"))
				if days < 1 || days > 3650 || minKeep < 2 || minKeep > 1000 {
					managementJSON(rw, http.StatusBadRequest, map[string]string{"error": "Invalid policy"})
					return
				}
				data, err = dryRun(ctx, catalog, days, minKeep)
			}
		default:
			managementJSON(rw, http.StatusNotFound, map[string]string{"error": "Unknown management operation"})
			return
		}
		if err != nil || ctx.Err() != nil {
			managementJSON(rw, http.StatusServiceUnavailable, map[string]string{"error": "Management data unavailable"})
			return
		}
		managementJSON(rw, http.StatusOK, data)
	})
}

func managementJSON(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (w *Worker) records(ctx context.Context) ([]Record, error) {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return nil, err
	}
	records := make([]Record, 0)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !idPattern.MatchString(id) || !entry.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(w.dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var rec Record
		if json.Unmarshal(data, &rec) == nil && rec.ID == id && !rec.Started.IsZero() &&
			(rec.Status == "running" || rec.Status == "failed" || rec.Status == "succeeded") {
			records = append(records, rec)
		}
	}
	return records, nil
}

func dryRun(ctx context.Context, catalog Catalog, days, minKeep int) (any, error) {
	ids, err := catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	slices.Sort(ids)
	entries := make([]retention.Entry, 0, len(ids))
	unverified := make([]string, 0)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		manifest, err := catalog.Verify(ctx, id)
		if errors.Is(err, remote.ErrUnverified) {
			unverified = append(unverified, id)
			continue
		}
		if err != nil {
			return nil, err
		}
		entries = append(entries, retention.Entry{Path: id, Created: manifest.VerifiedAt, Verified: true})
	}
	candidates := retention.Plan(entries, time.Now(), time.Duration(days)*24*time.Hour, minKeep)
	if candidates == nil {
		candidates = []string{}
	}
	return map[string]any{"candidates": candidates, "unverified": unverified, "verifiedCount": len(entries), "dryRun": true}, ctx.Err()
}

type backupAlert struct {
	ID    string    `json:"id"`
	Kind  string    `json:"kind"`
	Since time.Time `json:"since"`
}

func backupAlerts(records []Record, now time.Time) []backupAlert {
	items := make([]backupAlert, 0)
	for _, record := range records {
		switch {
		case record.Status == "failed" && record.Finished.After(now.Add(-24*time.Hour)):
			items = append(items, backupAlert{record.ID, "failed", record.Finished})
		case record.Status == "running" && !record.Started.Add(executionTimeout).After(now):
			items = append(items, backupAlert{record.ID, "stalled", record.Started})
		}
	}
	slices.SortFunc(items, func(a, b backupAlert) int {
		if order := b.Since.Compare(a.Since); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return items[:min(len(items), 50)]
}
