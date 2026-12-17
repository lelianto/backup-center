package portability

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/lelianto/dbraft/internal/postgres"
)

var policyIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*$`)

func policyKey(rule MaskRule) string { return rule.Table + "." + rule.Column }

func validateMigrationPolicy(policy MaskingPolicy) error {
	if len(policy.Rules) == 0 {
		return errors.New("migration requires at least one masking rule")
	}
	seen := make(map[string]bool)
	for _, rule := range policy.Rules {
		schema, table, qualified := strings.Cut(rule.Table, ".")
		if !qualified || !policyIdentifier.MatchString(schema) || !policyIdentifier.MatchString(table) ||
			!policyIdentifier.MatchString(rule.Column) {
			return errors.New("masking rules require exact schema.table and column identifiers")
		}
		key := policyKey(rule)
		if seen[key] {
			return fmt.Errorf("duplicate masking rule for %s", key)
		}
		seen[key] = true
		switch rule.Strategy {
		case MaskEmail, MaskRedact, MaskHash, MaskNullify, MaskConstant:
		default:
			return fmt.Errorf("unknown masking strategy for %s", key)
		}
		if strings.ContainsRune(rule.Constant, '\x00') {
			return fmt.Errorf("invalid constant for %s", key)
		}
	}
	if policy.StrictPII && len(policy.RequiredColumns) == 0 {
		return errors.New("strict PII masking requires an explicit list of required columns")
	}
	for _, required := range policy.RequiredColumns {
		if !seen[required] {
			return fmt.Errorf("%w: %s", ErrUnmaskedPII, required)
		}
	}
	return nil
}

func maskSQL(policy MaskingPolicy, inventory []migrationTable, salt string) (string, error) {
	tables := make(map[string]migrationTable, len(inventory))
	for _, table := range inventory {
		tables[table.qualified()] = table
	}
	updates := make(map[string][]string)
	for _, rule := range policy.Rules {
		key := policyKey(rule)
		schema, name, _ := strings.Cut(rule.Table, ".")
		table, exists := tables[postgres.QuoteIdentifier(schema)+"."+postgres.QuoteIdentifier(name)]
		if !exists {
			return "", fmt.Errorf("masking rule references a missing table: %s", key)
		}
		if table.Kind != "r" || table.Family || table.HasRules || table.ForceRLS || len(table.Triggers) != 0 {
			return "", fmt.Errorf("masking requires a standalone table without rewrite rules, user triggers, or forced RLS: %s", rule.Table)
		}
		index := slices.IndexFunc(table.Columns, func(column migrationColumn) bool { return column.Name == rule.Column })
		if index < 0 {
			return "", fmt.Errorf("masking rule references a missing column: %s", key)
		}
		column := table.Columns[index]
		if column.CascadeRisk {
			return "", fmt.Errorf("masking column %s could trigger a foreign-key ON UPDATE action", key)
		}
		if column.Generated || (rule.Strategy != MaskNullify && !column.Text) {
			return "", fmt.Errorf("unsupported column type or generated column for masking: %s", key)
		}
		ident := postgres.QuoteIdentifier(column.Name)
		updates[table.qualified()] = append(updates[table.qualified()], ident+" = "+maskExpression(rule, ident, salt))
	}
	var sql strings.Builder
	sql.WriteString("BEGIN; SET LOCAL search_path TO pg_catalog; SET LOCAL row_security TO off;\n")
	for _, table := range inventory {
		if assignments := updates[table.qualified()]; len(assignments) != 0 {
			fmt.Fprintf(&sql, "UPDATE ONLY %s SET %s;\n", table.qualified(), strings.Join(assignments, ", "))
		}
	}
	sql.WriteString("COMMIT;\n")
	return sql.String(), nil
}

func textLiteral(value string) string {
	return "convert_from(decode('" + hex.EncodeToString([]byte(value)) + "','hex'),'UTF8')"
}

func maskExpression(rule MaskRule, column, salt string) string {
	if rule.Strategy == MaskNullify {
		return "NULL"
	}
	prefix := textLiteral(salt + ":" + policyKey(rule) + ":")
	digest := "left(encode(sha256(convert_to(" + prefix + " || " + column + "::text,'UTF8')),'hex'),16)"
	var masked string
	switch rule.Strategy {
	case MaskEmail:
		masked = "'user-' || " + digest + " || '@masked.invalid'"
	case MaskHash:
		masked = digest
	case MaskRedact:
		masked = "'[REDACTED]'"
	case MaskConstant:
		masked = textLiteral(rule.Constant)
	}
	return "CASE WHEN " + column + " IS NULL THEN NULL ELSE " + masked + " END"
}
