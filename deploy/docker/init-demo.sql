-- Synthetic fixture schema for the local Docker Compose quickstart.
-- Creates a populated demo_source database and an empty demo_restore target.

CREATE TABLE IF NOT EXISTS demo_customers (
  id SERIAL PRIMARY KEY,
  code TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO demo_customers (code, display_name) VALUES
  ('DEMO-001', 'Synthetic Alpha'),
  ('DEMO-002', 'Synthetic Beta'),
  ('DEMO-003', 'Synthetic Gamma')
ON CONFLICT (code) DO NOTHING;

CREATE DATABASE demo_restore OWNER dbraft_demo;
