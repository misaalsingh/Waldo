package tui

import (
	"strings"
)

// TableData holds parsed SELECT result data.
type TableData struct {
	Headers  []string
	Rows     [][]string
	RowCount int
}

// TableInfo holds a table name and kind from SHOW TABLES.
type TableInfo struct {
	Name string
	Kind string // "table" or "view"
}

// ColumnInfo holds column metadata from DESCRIBE.
type ColumnInfo struct {
	Name      string
	Type      string
	Modifiers string
}

// ParseSelectResult parses pipe-delimited table output from the server.
// Format: header row | separator (-+-) | data rows | (N rows) footer.
// Returns parsed data and true if the output was a valid table result.
func ParseSelectResult(output string) (TableData, bool) {
	lines := strings.Split(output, "\n")
	if len(lines) < 2 {
		return TableData{}, false
	}

	// Need at least header + separator
	if !strings.Contains(lines[1], "-+-") {
		return TableData{}, false
	}

	headers := splitRow(lines[0])

	var rows [][]string
	for i := 2; i < len(lines); i++ {
		line := lines[i]
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "(") {
			continue
		}
		rows = append(rows, splitRow(line))
	}

	return TableData{
		Headers:  headers,
		Rows:     rows,
		RowCount: len(rows),
	}, true
}

// ParseShowTables parses SHOW TABLES output.
// Format: "Tables:\n  name (type)\n..." or "(0 tables)".
func ParseShowTables(output string) []TableInfo {
	lines := strings.Split(output, "\n")
	var tables []TableInfo

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line == "Tables:" || strings.HasPrefix(line, "(") {
			continue
		}

		// Format: "name (table)" or "name (view)"
		name := line
		kind := "table"
		if idx := strings.LastIndex(line, "("); idx > 0 {
			name = strings.TrimSpace(line[:idx])
			kindStr := strings.TrimRight(line[idx+1:], ")")
			kindStr = strings.TrimSpace(kindStr)
			if kindStr != "" {
				kind = kindStr
			}
		}

		if name != "" {
			tables = append(tables, TableInfo{Name: name, Kind: kind})
		}
	}

	return tables
}

// ParseDescribe parses DESCRIBE output.
// Format: "Table 'name':\n  col type modifiers\n..."
func ParseDescribe(output string) []ColumnInfo {
	lines := strings.Split(output, "\n")
	var columns []ColumnInfo

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Table ") {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}

		col := ColumnInfo{
			Name: parts[0],
			Type: parts[1],
		}
		if len(parts) > 2 {
			col.Modifiers = strings.Join(parts[2:], " ")
		}
		columns = append(columns, col)
	}

	return columns
}

// splitRow splits a pipe-delimited row into trimmed values.
func splitRow(line string) []string {
	parts := strings.Split(line, " | ")
	result := make([]string, len(parts))
	for i, p := range parts {
		result[i] = strings.TrimSpace(p)
	}
	return result
}
