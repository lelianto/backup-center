-- Prints a deterministic snapshot of the dbraft_live fixture. Run with
-- sqlite3 -batch -noheader against source and restored target, then compare.
SELECT 'rows=' || COUNT(*) FROM dbraft_live_records;

SELECT 'record=' || id || '|' || label || '|' || active || '|' ||
    printf('%.2f', amount) || '|' || created_at || '|' || payload || '|' ||
    hex(raw) || '|' || COALESCE(note, '<null>')
FROM dbraft_live_records ORDER BY id;

SELECT 'events=' || COUNT(*) FROM dbraft_live_events;
SELECT 'event=' || id || '|' || body FROM dbraft_live_events ORDER BY id;
SELECT 'sequence=' || seq FROM sqlite_sequence WHERE name = 'dbraft_live_events';

SELECT 'view=' || COUNT(*) FROM dbraft_live_active_records;
SELECT 'index=' || COUNT(*) FROM sqlite_master
    WHERE type = 'index' AND tbl_name = 'dbraft_live_records'
    AND name = 'dbraft_live_records_label_idx';
SELECT 'trigger=' || COUNT(*) FROM sqlite_master
    WHERE type = 'trigger' AND name = 'dbraft_live_events_trim';
SELECT 'integrity=' || integrity_check FROM pragma_integrity_check;

SELECT 'ledger=' || CASE WHEN balance + reserved = 1000 AND writes >= 0
    THEN 'ok' ELSE 'invalid' END
FROM dbraft_live_ledger WHERE id = 1;
