-- Versioned schema for DBRaft Google workspace accounts and per-workspace audit events.
-- Run with a direct (non-pooled) owner connection before granting least-privilege runtime access.

CREATE TABLE IF NOT EXISTS workspace_accounts (
  workspace_id TEXT PRIMARY KEY CHECK (workspace_id ~ '^[a-f0-9]{64}$'),
  google_sub TEXT UNIQUE NOT NULL,
  email TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  picture_url TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  sign_in_count BIGINT NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_workspace_accounts_email
  ON workspace_accounts (lower(email));

CREATE INDEX IF NOT EXISTS idx_workspace_accounts_last_seen
  ON workspace_accounts (last_seen_at DESC);

CREATE TABLE IF NOT EXISTS workspace_audit_events (
  id BIGSERIAL PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspace_accounts (workspace_id) ON DELETE CASCADE,
  event_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  resource TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_workspace_audit_workspace_id
  ON workspace_audit_events (workspace_id, id DESC);
