package sharding

import (
	"fmt"
	"strings"
)

// ParsedResult holds the components of a parsed C++ executor result table.
type ParsedResult struct {
	Header    string   // column header line (e.g., "id | name | age")
	Separator string   // separator line (e.g., "---+------+----")
	Rows      []string // data rows
	RowCount  int
	IsTable   bool // true if this is a tabular result (vs. a message like "Created table 'foo'")
}

// ParseResult splits a C++ executor result string into its components.
// The expected format is:
//
//	col1 | col2 | col3
//	-----+------+-----
//	val1 | val2 | val3
//	val4 | val5 | val6
//	(2 rows)
func ParseResult(result string) ParsedResult {
	result = strings.TrimSpace(result)
	if result == "" {
		return ParsedResult{}
	}

	lines := strings.Split(result, "\n")
	if len(lines) < 2 {
		// Not a table result — probably a message like "Created table 'foo'"
		return ParsedResult{IsTable: false}
	}

	// Check if second line is a separator (---+---+---)
	if !isSeparator(lines[1]) {
		return ParsedResult{IsTable: false}
	}

	p := ParsedResult{
		IsTable:   true,
		Header:    lines[0],
		Separator: lines[1],
	}

	// Collect data rows (skip header, separator, and footer)
	for i := 2; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "(") {
			continue // skip empty lines and "(N rows)" footer
		}
		p.Rows = append(p.Rows, lines[i])
		p.RowCount++
	}

	return p
}

// isSeparator checks if a line is a table header/data separator.
func isSeparator(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	for _, c := range trimmed {
		if c != '-' && c != '+' && c != ' ' {
			return false
		}
	}
	return true
}

// MergeResults combines results from multiple shards into a single result.
// For table results, it concatenates rows and recalculates the count.
// For non-table results (DDL confirmations, etc.), it returns the first result.
func MergeResults(results []string) string {
	if len(results) == 0 {
		return ""
	}
	if len(results) == 1 {
		return results[0]
	}

	// Parse all results
	parsed := make([]ParsedResult, len(results))
	hasTable := false
	for i, r := range results {
		parsed[i] = ParseResult(r)
		if parsed[i].IsTable {
			hasTable = true
		}
	}

	// If none are tables, return first non-empty result
	if !hasTable {
		for _, r := range results {
			if strings.TrimSpace(r) != "" {
				return r
			}
		}
		return results[0]
	}

	// Find the first table result to use as template for header/separator
	var template ParsedResult
	for _, p := range parsed {
		if p.IsTable {
			template = p
			break
		}
	}

	// Merge all rows
	var allRows []string
	for _, p := range parsed {
		if p.IsTable {
			allRows = append(allRows, p.Rows...)
		}
	}

	// Reconstruct the result
	var b strings.Builder
	b.WriteString(template.Header)
	b.WriteByte('\n')
	b.WriteString(template.Separator)
	b.WriteByte('\n')
	for _, row := range allRows {
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteString(fmt.Sprintf("(%d rows)", len(allRows)))

	return b.String()
}
