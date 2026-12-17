BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path = pg_catalog;

WITH RECURSIVE
namespaces AS (
    SELECT oid, nspname::text AS name
    FROM pg_namespace
    WHERE nspname !~ '^pg_' AND nspname <> 'information_schema'
),
relations AS (
    SELECT c.oid, n.name AS schema, c.relname::text AS name
    FROM pg_class c JOIN namespaces n ON n.oid = c.relnamespace
    WHERE c.relkind IN ('r', 'p', 'm', 'f', 'v')
),
requested_schemas AS (
    SELECT DISTINCT value AS name
    FROM jsonb_array_elements_text(COALESCE(NULLIF(:'schemas'::jsonb, 'null'), '[]'))
),
requested_tables AS (
    SELECT DISTINCT value AS name
    FROM jsonb_array_elements_text(COALESCE(NULLIF(:'tables'::jsonb, 'null'), '[]'))
),
selected_relations AS (
    SELECT r.oid FROM relations r
    WHERE r.schema IN (SELECT name FROM requested_schemas)
       OR EXISTS (
           SELECT FROM requested_tables t
           WHERE split_part(t.name, '.', 1) = r.schema
             AND split_part(t.name, '.', 2) = r.name
       )
),
missing AS (
    SELECT name FROM requested_schemas WHERE name NOT IN (SELECT name FROM namespaces)
    UNION
    SELECT t.name FROM requested_tables t
    WHERE NOT EXISTS (
        SELECT FROM relations r
        WHERE split_part(t.name, '.', 1) = r.schema AND split_part(t.name, '.', 2) = r.name
    )
),
relation_edges AS (
    SELECT conrelid AS source, confrelid AS target FROM pg_constraint WHERE contype = 'f'
    UNION
    SELECT inhrelid, inhparent FROM pg_inherits
    UNION
    SELECT inhparent, inhrelid FROM pg_inherits
    UNION
    SELECT rule.ev_class, d.refobjid
    FROM pg_rewrite rule
    JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = rule.oid
    WHERE d.refclassid = 'pg_class'::regclass AND d.deptype = 'n' AND rule.rulename = '_RETURN'
),
included_relations(oid) AS (
    SELECT oid FROM selected_relations
    UNION
    SELECT e.target FROM included_relations r JOIN relation_edges e ON e.source = r.oid
),
object_edges AS (
    SELECT DISTINCT classid, objid, refclassid, refobjid
    FROM pg_depend
    WHERE deptype IN ('n', 'a', 'i', 'e') AND refclassid <> 'pg_namespace'::regclass
),
object_schemas AS (
    SELECT a.classid, a.objid, COALESCE(object.schema, parent.schema, extension_schema.name) AS name
    FROM (
        SELECT classid, objid FROM object_edges
        UNION
        SELECT refclassid, refobjid FROM object_edges
    ) a
    CROSS JOIN LATERAL pg_identify_object(a.classid, a.objid, 0) object
    LEFT JOIN pg_rewrite rule ON a.classid = 'pg_rewrite'::regclass AND rule.oid = a.objid
    LEFT JOIN pg_attrdef def ON a.classid = 'pg_attrdef'::regclass AND def.oid = a.objid
    LEFT JOIN pg_trigger trigger ON a.classid = 'pg_trigger'::regclass AND trigger.oid = a.objid
    LEFT JOIN pg_policy policy ON a.classid = 'pg_policy'::regclass AND policy.oid = a.objid
    LEFT JOIN relations parent ON parent.oid = COALESCE(rule.ev_class, def.adrelid, trigger.tgrelid, policy.polrelid)
    LEFT JOIN pg_extension extension ON a.classid = 'pg_extension'::regclass AND extension.oid = a.objid
    LEFT JOIN namespaces extension_schema ON extension_schema.oid = extension.extnamespace
),
schema_edges AS (
    SELECT DISTINCT source.name AS source, target.name AS target
    FROM object_edges e
    JOIN object_schemas source ON source.classid = e.classid AND source.objid = e.objid
    JOIN object_schemas target ON target.classid = e.refclassid AND target.objid = e.refobjid
    JOIN namespaces n ON n.name = target.name
    WHERE source.name <> target.name
    UNION
    SELECT DISTINCT s.schema, t.schema
    FROM relation_edges e JOIN relations s ON s.oid = e.source JOIN relations t ON t.oid = e.target
    WHERE s.schema <> t.schema
),
seed_schemas AS (
    SELECT name FROM requested_schemas
    UNION
    SELECT r.schema FROM relations r JOIN included_relations i ON i.oid = r.oid
),
included_schemas(name) AS (
    SELECT name FROM seed_schemas
    UNION
    SELECT e.target FROM included_schemas s JOIN schema_edges e ON e.source = s.name
)
SELECT json_build_object(
    'snapshot', pg_export_snapshot(),
    'missing', (SELECT json_agg(name ORDER BY name) FROM missing),
    'schemas', (SELECT json_agg(name ORDER BY name) FROM included_schemas),
    'exclude', (
        SELECT json_agg(json_build_object('schema', r.schema, 'name', r.name) ORDER BY r.schema, r.name)
        FROM relations r JOIN included_schemas s ON s.name = r.schema
        WHERE r.oid NOT IN (SELECT oid FROM included_relations)
    )
);
