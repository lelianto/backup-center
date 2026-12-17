-- Synthetic fixture for live SQLite tests. Run only against a disposable
-- source database. All objects use the dbraft_live prefix.
DROP VIEW IF EXISTS dbraft_live_active_records;
DROP TABLE IF EXISTS dbraft_live_events;
DROP TABLE IF EXISTS dbraft_live_records;
DROP TABLE IF EXISTS dbraft_live_ledger;

CREATE TABLE dbraft_live_records (
    id INTEGER PRIMARY KEY,
    label TEXT NOT NULL,
    active INTEGER NOT NULL CHECK (active IN (0, 1)),
    amount NUMERIC NOT NULL,
    created_at TEXT NOT NULL,
    payload TEXT NOT NULL,
    raw BLOB NOT NULL,
    note TEXT
);
CREATE INDEX dbraft_live_records_label_idx ON dbraft_live_records (label);

INSERT INTO dbraft_live_records (id, label, active, amount, created_at, payload, raw, note) VALUES
    (1, 'first-fixture', 1, 12.50, '2026-01-02T03:04:05.123456Z', '{"kind":"alpha","n":1}', X'00ff10', NULL),
    (2, 'second-fixture', 0, 0.00, '2026-02-03T04:05:06.000001Z', '{"kind":"beta","items":[1,2,3]}', X'db', ''),
    (3, 'unicode-fixture-éñ', 1, 99.99, '2026-03-04T05:06:07.000000Z', '{"kind":"gamma","text":"a""b"}', X'deadbeef', 'catatan');

CREATE TABLE dbraft_live_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    body TEXT NOT NULL
);
CREATE TRIGGER dbraft_live_events_trim AFTER INSERT ON dbraft_live_events
BEGIN
    UPDATE dbraft_live_events SET body = rtrim(body) WHERE id = NEW.id;
END;
INSERT INTO dbraft_live_events (body) VALUES ('first-event  '), ('second-event  ');

CREATE VIEW dbraft_live_active_records AS
    SELECT id, label FROM dbraft_live_records WHERE active = 1;

CREATE TABLE dbraft_live_ledger (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    balance INTEGER NOT NULL,
    reserved INTEGER NOT NULL,
    writes INTEGER NOT NULL,
    CHECK (balance + reserved = 1000)
);
INSERT INTO dbraft_live_ledger (id, balance, reserved, writes) VALUES (1, 300, 700, 0);
