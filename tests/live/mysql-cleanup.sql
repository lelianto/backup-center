SET FOREIGN_KEY_CHECKS = 0;
DROP EVENT IF EXISTS dbraft_live_cleanup_event;
DROP PROCEDURE IF EXISTS dbraft_live_count_rows;
DROP FUNCTION IF EXISTS dbraft_live_double;
DROP TRIGGER IF EXISTS dbraft_live_events_trim;
DROP VIEW IF EXISTS dbraft_live_active_records;
DROP TABLE IF EXISTS dbraft_live_events;
DROP TABLE IF EXISTS dbraft_live_records;
SET FOREIGN_KEY_CHECKS = 1;
