-- Add outcome column to workspace_audit_events for comprehensive audit filtering.
ALTER TABLE workspace_audit_events
  ADD COLUMN IF NOT EXISTS outcome TEXT NOT NULL DEFAULT 'success';

CREATE INDEX IF NOT EXISTS idx_workspace_audit_workspace_outcome
  ON workspace_audit_events (workspace_id, outcome, id DESC);
