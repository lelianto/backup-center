-- Synthetic fixture for live MySQL and MariaDB tests. Run only against a
-- disposable source database. All objects use the dbraft_live prefix.
SET FOREIGN_KEY_CHECKS = 0;
DROP EVENT IF EXISTS dbraft_live_cleanup_event;
DROP PROCEDURE IF EXISTS dbraft_live_count_rows;
DROP FUNCTION IF EXISTS dbraft_live_double;
DROP TRIGGER IF EXISTS dbraft_live_events_trim;
DROP VIEW IF EXISTS dbraft_live_active_records;
DROP TABLE IF EXISTS dbraft_live_events;
DROP TABLE IF EXISTS dbraft_live_records;
SET FOREIGN_KEY_CHECKS = 1;

CREATE TABLE dbraft_live_records (
    id INT NOT NULL AUTO_INCREMENT,
    label VARCHAR(255) NOT NULL,
    active BOOLEAN NOT NULL,
    amount DECIMAL(12,2) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    payload JSON NOT NULL,
    raw VARBINARY(32) NOT NULL,
    note TEXT NULL,
    PRIMARY KEY (id),
    KEY dbraft_live_records_label_idx (label)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO dbraft_live_records (id, label, active, amount, created_at, payload, raw, note) VALUES
    (1, 'first-fixture', 1, 12.50, '2026-01-02 03:04:05.123456', '{"kind":"alpha","n":1}', UNHEX('00ff10'), NULL),
    (2, 'second-fixture', 0, 0.00, '2026-02-03 04:05:06.000001', '{"kind":"beta","items":[1,2,3]}', UNHEX('db'), ''),
    (3, 'unicode-fixture-éñ', 1, 99.99, '2026-03-04 05:06:07.000000', '{"kind":"gamma","text":"a\\"b"}', UNHEX('deadbeef'), 'catatan');

CREATE TABLE dbraft_live_events (
    id INT NOT NULL AUTO_INCREMENT,
    body VARCHAR(255) NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TRIGGER dbraft_live_events_trim BEFORE INSERT ON dbraft_live_events
    FOR EACH ROW SET NEW.body = RTRIM(NEW.body);

INSERT INTO dbraft_live_events (body) VALUES ('first-event  '), ('second-event  ');

CREATE OR REPLACE VIEW dbraft_live_active_records AS
    SELECT id, label FROM dbraft_live_records WHERE active = 1;

CREATE PROCEDURE dbraft_live_count_rows()
    SELECT COUNT(*) FROM dbraft_live_records;

CREATE FUNCTION dbraft_live_double(n INT) RETURNS INT DETERMINISTIC
    RETURN n * 2;

CREATE EVENT dbraft_live_cleanup_event
    ON SCHEDULE EVERY 1 DAY DISABLE
    DO DELETE FROM dbraft_live_events WHERE id < 0;
