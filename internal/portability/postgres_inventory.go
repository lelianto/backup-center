package portability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/lelianto/dbraft/internal/postgres"
)

type queryRows func(string, func(string) error) error

type migrationColumn struct {
	Name        string
	Definition  string
	Text        bool
	Generated   bool
	CascadeRisk bool
}

type migrationTable struct {
	Schema      string
	Name        string
	Kind        string
	Columns     []migrationColumn
	Indexes     []string
	Constraints []string
	Triggers    []string
	Policies    []string
	RLS         bool
	ForceRLS    bool
	Family      bool
	HasRules    bool
}

func (t migrationTable) qualified() string {
	return postgres.QuoteIdentifier(t.Schema) + "." + postgres.QuoteIdentifier(t.Name)
}

const inventorySQL = `
SET search_path TO pg_catalog;
SELECT json_build_object(
  'schema', n.nspname, 'name', c.relname, 'kind', c.relkind,
  'rls', c.relrowsecurity, 'forceRLS', c.relforcerowsecurity,
  'family', EXISTS (SELECT FROM pg_inherits h WHERE h.inhrelid=c.oid OR h.inhparent=c.oid),
  'hasRules', c.relhasrules,
  'columns', (SELECT json_agg(json_build_object(
    'name', a.attname,
    'definition', json_build_array(format_type(a.atttypid,a.atttypmod),
      a.attnotnull,a.attidentity,a.attgenerated,pg_get_expr(d.adbin,d.adrelid),co.collname),
    'text', a.atttypid IN ('text'::regtype, 'varchar'::regtype),
    'generated', a.attgenerated <> '' OR a.attidentity <> '',
    'cascadeRisk', EXISTS (
      SELECT FROM pg_constraint fk
      WHERE fk.contype='f' AND fk.confrelid=c.oid AND fk.confupdtype IN ('c','n','d')
        AND (a.attnum=ANY(fk.confkey) OR EXISTS (
          SELECT FROM pg_attribute generated
          WHERE generated.attrelid=c.oid AND generated.attnum=ANY(fk.confkey)
            AND generated.attgenerated <> ''
        ))
    )) ORDER BY a.attnum)
    FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
    LEFT JOIN pg_collation co ON co.oid=a.attcollation
    WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),
  'indexes', (SELECT json_agg(pg_get_indexdef(i.indexrelid) ORDER BY pg_get_indexdef(i.indexrelid) COLLATE "C")
    FROM pg_index i WHERE i.indrelid=c.oid),
  'constraints', (SELECT json_agg(json_build_array(x.conname,pg_get_constraintdef(x.oid),x.convalidated)
    ORDER BY x.conname COLLATE "C") FROM pg_constraint x WHERE x.conrelid=c.oid),
  'triggers', (SELECT json_agg(json_build_array(pg_get_triggerdef(t.oid),t.tgenabled) ORDER BY t.tgname COLLATE "C")
    FROM pg_trigger t WHERE t.tgrelid=c.oid AND NOT t.tgisinternal),
  'policies', (SELECT json_agg(json_build_array(p.polname,p.polcmd,p.polpermissive,
      (SELECT array_agg(COALESCE(r.rolname::text,'PUBLIC') ORDER BY COALESCE(r.rolname::text,'PUBLIC') COLLATE "C")
       FROM unnest(p.polroles) AS role_oid LEFT JOIN pg_roles r ON r.oid=role_oid),
      pg_get_expr(p.polqual,p.polrelid),pg_get_expr(p.polwithcheck,p.polrelid))
    ORDER BY p.polname COLLATE "C") FROM pg_policy p WHERE p.polrelid=c.oid)
)
FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema' AND c.relkind IN ('r','p','f','m')
ORDER BY n.nspname COLLATE "C", c.relname COLLATE "C"`

// Intermediate catalog fields are JSON arrays. Keep their contents as
// canonical JSON text so they can be compared by the existing diff engine.
func migrationInventory(query queryRows) ([]migrationTable, error) {
	var tables []migrationTable
	err := query(inventorySQL, func(line string) error {
		var item struct {
			Schema, Name, Kind              string
			RLS, ForceRLS, Family, HasRules bool
			Indexes                         []string
			Columns                         []struct {
				Name                         string
				Definition                   json.RawMessage
				Text, Generated, CascadeRisk bool
			}
			Constraints, Triggers, Policies []json.RawMessage
		}
		if json.Unmarshal([]byte(line), &item) != nil || item.Schema == "" || item.Name == "" {
			return errors.New("invalid PostgreSQL catalog result")
		}
		if item.Kind != "r" && item.Kind != "p" {
			return fmt.Errorf("migration does not support foreign tables or materialized views: %s.%s", item.Schema, item.Name)
		}
		table := migrationTable{Schema: item.Schema, Name: item.Name, Kind: item.Kind, Indexes: item.Indexes,
			RLS: item.RLS, ForceRLS: item.ForceRLS, Family: item.Family, HasRules: item.HasRules}
		for _, col := range item.Columns {
			table.Columns = append(table.Columns, migrationColumn{
				Name: col.Name, Definition: string(col.Definition), Text: col.Text,
				Generated: col.Generated, CascadeRisk: col.CascadeRisk,
			})
		}
		for _, entry := range item.Constraints {
			table.Constraints = append(table.Constraints, string(entry))
		}
		for _, entry := range item.Triggers {
			table.Triggers = append(table.Triggers, string(entry))
		}
		for _, entry := range item.Policies {
			table.Policies = append(table.Policies, string(entry))
		}
		tables = append(tables, table)
		return nil
	})
	return tables, err
}

func migrationSnapshot(query queryRows, inventory []migrationTable) (Snapshot, error) {
	views, err := migrationViews(query)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Tables: make(map[string]TableState, len(inventory)), Views: views}
	for _, table := range inventory {
		state := TableState{Indexes: table.Indexes, RLSEnabled: table.RLS, RLSForced: table.ForceRLS,
			Constraints: table.Constraints, Triggers: table.Triggers, Policies: table.Policies, Kind: table.Kind}
		for _, col := range table.Columns {
			state.Columns = append(state.Columns, col.Name+" "+col.Definition)
		}
		hash := sha256.New()
		sql := `SET search_path TO pg_catalog; SET row_security TO off;
SET TIME ZONE 'UTC'; SET DateStyle TO 'ISO, YMD'; SET IntervalStyle TO 'postgres'; SET extra_float_digits TO 3;
SELECT encode(sha256(convert_to(to_jsonb(row_value)::text,'UTF8')), 'hex') COLLATE "C" AS digest
FROM ONLY ` + table.qualified() + ` AS row_value ORDER BY digest`
		if err := query(sql, func(value string) error {
			if len(value) != sha256.Size*2 {
				return errors.New("invalid PostgreSQL row digest")
			}
			state.RowCount++
			_, _ = io.WriteString(hash, value)
			return nil
		}); err != nil {
			return Snapshot{}, fmt.Errorf("fingerprint %s: %w", table.qualified(), err)
		}
		state.Checksum = hex.EncodeToString(hash.Sum(nil))
		snapshot.Tables[table.qualified()] = state
	}
	return snapshot, nil
}

func migrationViews(query queryRows) (map[string]string, error) {
	const sql = `SET search_path TO pg_catalog;
SELECT json_build_object('schema', n.nspname, 'name', c.relname,
    'definition', json_build_array(pg_get_viewdef(c.oid, false),
      (SELECT json_agg(option ORDER BY option COLLATE "C") FROM unnest(c.reloptions) AS opts(option))))
FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE c.relkind='v' AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'`
	views := make(map[string]string)
	err := query(sql, func(line string) error {
		var item struct {
			Schema, Name string
			Definition   json.RawMessage
		}
		if json.Unmarshal([]byte(line), &item) != nil || item.Schema == "" || item.Name == "" || len(item.Definition) == 0 {
			return errors.New("invalid PostgreSQL view catalog result")
		}
		key := postgres.QuoteIdentifier(item.Schema) + "." + postgres.QuoteIdentifier(item.Name)
		views[key] = string(item.Definition)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("fingerprint PostgreSQL views: %w", err)
	}
	return views, nil
}
