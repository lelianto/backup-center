-- Prints a deterministic snapshot of schema dbraft_live. Run with psql -At
-- against both the source and the restored target, then compare the output.
SELECT 'rows=' || count(*) FROM dbraft_live.records;

SELECT 'digest=' || md5(coalesce(string_agg(
    id::text || '|' || label || '|' || active::text || '|' || amount::text || '|' ||
    to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"') || '|' ||
    payload::text || '|' || encode(raw, 'hex') || '|' || coalesce(note, '<null>'),
    E'\n' ORDER BY id
), '')) FROM dbraft_live.records;

SELECT 'sequence=' || last_value::text || ':' || is_called::text FROM dbraft_live.records_id_seq;

SELECT 'events=' || count(*) || ':' ||
    md5(coalesce(string_agg(body, E'\n' ORDER BY id), '')) FROM dbraft_live.events;

SELECT 'view=' || count(*) FROM dbraft_live.active_records;

SELECT 'indexes=' || count(*) FROM pg_indexes
    WHERE schemaname = 'dbraft_live' AND tablename = 'records';

SELECT 'triggers=' || count(*) FROM pg_trigger t
    JOIN pg_class c ON c.oid = t.tgrelid
    JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'dbraft_live' AND NOT t.tgisinternal;

SELECT 'rls=' || relrowsecurity::text FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'dbraft_live' AND c.relname = 'secrets';

SELECT 'policies=' || count(*) FROM pg_policies
    WHERE schemaname = 'dbraft_live' AND tablename = 'secrets';
