-- Prints a deterministic snapshot of the dbraft_live fixture. Run with
-- mysql --batch --skip-column-names against source and restored target.
SELECT CONCAT('rows=', COUNT(*)) FROM dbraft_live_records;

SELECT CONCAT('record=', id, '|', label, '|', IF(active, 1, 0), '|', amount, '|',
    DATE_FORMAT(created_at, '%Y-%m-%dT%H:%i:%s.%f'), '|', payload, '|',
    HEX(raw), '|', COALESCE(note, '<null>'))
FROM dbraft_live_records ORDER BY id;

SELECT CONCAT('events=', COUNT(*)) FROM dbraft_live_events;
SELECT CONCAT('event=', id, '|', body) FROM dbraft_live_events ORDER BY id;

SELECT CONCAT('auto_increment=', AUTO_INCREMENT) FROM information_schema.tables
    WHERE table_schema = DATABASE() AND table_name = 'dbraft_live_records';

SELECT CONCAT('view=', COUNT(*)) FROM dbraft_live_active_records;

SELECT CONCAT('index=', COUNT(*)) FROM information_schema.statistics
    WHERE table_schema = DATABASE() AND table_name = 'dbraft_live_records'
    AND index_name = 'dbraft_live_records_label_idx';

SELECT CONCAT('trigger=', COUNT(*)) FROM information_schema.triggers
    WHERE trigger_schema = DATABASE() AND trigger_name = 'dbraft_live_events_trim';

SELECT CONCAT('procedure=', COUNT(*)) FROM information_schema.routines
    WHERE routine_schema = DATABASE() AND routine_name = 'dbraft_live_count_rows'
    AND routine_type = 'PROCEDURE';

SELECT CONCAT('function=', COUNT(*)) FROM information_schema.routines
    WHERE routine_schema = DATABASE() AND routine_name = 'dbraft_live_double'
    AND routine_type = 'FUNCTION';
SELECT CONCAT('function_check=', dbraft_live_double(21));

SELECT CONCAT('scheduled_event=', COUNT(*)) FROM information_schema.events
    WHERE event_schema = DATABASE() AND event_name = 'dbraft_live_cleanup_event';
