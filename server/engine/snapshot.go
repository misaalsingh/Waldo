package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// SnapshotInfo holds metadata about a completed snapshot.
type SnapshotInfo struct {
	Path       string
	TableCount int
	RowCount   int
	Timestamp  time.Time
}

// tableEntry represents a table or view from SHOW TABLES output.
type tableEntry struct {
	Name string
	Kind string // "table" or "view"
}

// parseShowTablesForSnapshot parses the output of SHOW TABLES into entries.
// Expected format:
//
//	Tables:
//	  name1 (table)
//	  name2 (view)
//
// Or "(0 tables)" for empty.
func parseShowTablesForSnapshot(output string) []tableEntry {
	output = strings.TrimSpace(output)
	if output == "(0 tables)" || output == "" {
		return nil
	}

	var entries []tableEntry
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line == "Tables:" {
			continue
		}
		// Parse "name (table)" or "name (view)"
		if strings.HasSuffix(line, "(table)") {
			name := strings.TrimSpace(strings.TrimSuffix(line, "(table)"))
			entries = append(entries, tableEntry{Name: name, Kind: "table"})
		} else if strings.HasSuffix(line, "(view)") {
			name := strings.TrimSpace(strings.TrimSuffix(line, "(view)"))
			entries = append(entries, tableEntry{Name: name, Kind: "view"})
		}
	}
	return entries
}

// reconstructCreateTable builds a CREATE TABLE statement from DESCRIBE output.
// Expected format:
//
//	Table 'name':
//	  id INT PRIMARY KEY
//	  name TEXT NOT NULL
//	  age INT DEFAULT 0
func reconstructCreateTable(tableName, describeOutput string) string {
	lines := strings.Split(strings.TrimSpace(describeOutput), "\n")
	if len(lines) < 2 {
		return ""
	}

	var columns []string
	for _, line := range lines[1:] { // skip header "Table 'name':"
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		columns = append(columns, line)
	}

	if len(columns) == 0 {
		return ""
	}

	var colDefs []string
	for _, col := range columns {
		colDefs = append(colDefs, reconstructColumnDef(col))
	}

	return fmt.Sprintf("CREATE TABLE %s (%s);", tableName, strings.Join(colDefs, ", "))
}

// reconstructColumnDef parses a single DESCRIBE column line into a SQL column definition.
// Input format: "name TYPE [AUTO_INCREMENT] [PRIMARY KEY] [NOT NULL] [UNIQUE] [DEFAULT val] [REFERENCES ref_table(ref_col)]"
func reconstructColumnDef(line string) string {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return line
	}

	name := parts[0]
	colType := parts[1]

	// Handle types with parenthetical size: VARCHAR(n), VECTOR(n)
	// The DESCRIBE output includes the size in the type itself
	if len(parts) > 2 && strings.HasPrefix(parts[2], "(") && !strings.Contains(colType, "(") {
		// Some types might have the parens as a separate token — merge them
		colType += parts[2]
		parts = append(parts[:2], parts[3:]...)
	}

	var clauses []string
	clauses = append(clauses, name, colType)

	// Walk remaining tokens
	i := 2
	for i < len(parts) {
		token := strings.ToUpper(parts[i])
		switch token {
		case "AUTO_INCREMENT":
			clauses = append(clauses, "AUTO_INCREMENT")
			i++
		case "PRIMARY":
			if i+1 < len(parts) && strings.ToUpper(parts[i+1]) == "KEY" {
				clauses = append(clauses, "PRIMARY KEY")
				i += 2
			} else {
				clauses = append(clauses, parts[i])
				i++
			}
		case "NOT":
			if i+1 < len(parts) && strings.ToUpper(parts[i+1]) == "NULL" {
				clauses = append(clauses, "NOT NULL")
				i += 2
			} else {
				clauses = append(clauses, parts[i])
				i++
			}
		case "UNIQUE":
			clauses = append(clauses, "UNIQUE")
			i++
		case "DEFAULT":
			if i+1 < len(parts) {
				clauses = append(clauses, "DEFAULT", parts[i+1])
				i += 2
			} else {
				clauses = append(clauses, "DEFAULT")
				i++
			}
		case "REFERENCES":
			if i+1 < len(parts) {
				clauses = append(clauses, "REFERENCES", parts[i+1])
				i += 2
			} else {
				clauses = append(clauses, "REFERENCES")
				i++
			}
		default:
			clauses = append(clauses, parts[i])
			i++
		}
	}

	return strings.Join(clauses, " ")
}

// generateInserts parses SELECT * output into INSERT INTO statements.
// Expected format:
//
//	col1 | col2 | col3
//	-----+------+-----
//	val1 | val2 | val3
//	(N rows)
//
// Returns nil for "(0 rows)".
func generateInserts(tableName, selectOutput string) []string {
	selectOutput = strings.TrimSpace(selectOutput)
	if selectOutput == "" || selectOutput == "(0 rows)" {
		return nil
	}

	lines := strings.Split(selectOutput, "\n")
	if len(lines) < 3 {
		// Need at least header, separator, one data row
		return nil
	}

	// Parse header line for column names
	headerLine := lines[0]
	colNames := parseRow(headerLine)

	// Find separator line (dashes+plus signs), data starts after it
	dataStart := -1
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if len(trimmed) > 0 && isSeparatorLine(trimmed) {
			dataStart = i + 1
			break
		}
	}
	if dataStart < 0 || dataStart >= len(lines) {
		return nil
	}

	var inserts []string
	for _, line := range lines[dataStart:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "(") {
			continue // skip empty lines and "(N rows)" footer
		}

		values := parseRow(line)
		if len(values) != len(colNames) {
			continue // skip malformed rows
		}

		var quotedVals []string
		for _, v := range values {
			quotedVals = append(quotedVals, quoteValue(v))
		}

		stmt := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);",
			tableName,
			strings.Join(colNames, ", "),
			strings.Join(quotedVals, ", "))
		inserts = append(inserts, stmt)
	}
	return inserts
}

// parseRow splits a pipe-separated row into trimmed values.
func parseRow(line string) []string {
	parts := strings.Split(line, "|")
	var result []string
	for _, p := range parts {
		result = append(result, strings.TrimSpace(p))
	}
	return result
}

// isSeparatorLine checks if a line is a header/data separator (e.g., "----+-----+----").
func isSeparatorLine(line string) bool {
	for _, c := range line {
		if c != '-' && c != '+' && c != ' ' {
			return false
		}
	}
	return true
}

// quoteValue wraps a value for a SQL INSERT. Numbers stay unquoted, strings get single-quoted.
func quoteValue(v string) string {
	if v == "NULL" || v == "null" {
		return "NULL"
	}

	// Check if it looks numeric (int or float)
	if isNumeric(v) {
		return v
	}

	// String: escape single quotes
	escaped := strings.ReplaceAll(v, "'", "''")
	return "'" + escaped + "'"
}

// isNumeric returns true if the string looks like a number (int or float, possibly negative).
func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	start := 0
	if s[0] == '-' || s[0] == '+' {
		start = 1
		if len(s) == 1 {
			return false
		}
	}
	hasDot := false
	for i := start; i < len(s); i++ {
		if s[i] == '.' {
			if hasDot {
				return false
			}
			hasDot = true
		} else if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// GenerateSnapshot creates a snapshot SQL file of the current database state.
// It queries the engine for all tables and views, generates DDL and INSERT statements,
// and writes them to a timestamped file in snapshotDir.
func (e *Engine) GenerateSnapshot(snapshotDir string) (SnapshotInfo, error) {
	if err := os.MkdirAll(snapshotDir, 0700); err != nil {
		return SnapshotInfo{}, fmt.Errorf("create snapshot dir: %w", err)
	}

	now := time.Now()
	info := SnapshotInfo{Timestamp: now}

	// Acquire write lock for consistency
	e.mu.Lock()
	defer e.mu.Unlock()

	// 1. Get table/view list
	showResult := e.executeUnlocked("SHOW TABLES;")
	entries := parseShowTablesForSnapshot(showResult)

	// Separate tables and views — tables first, views after (views depend on tables)
	var tables, views []tableEntry
	for _, entry := range entries {
		if entry.Kind == "view" {
			views = append(views, entry)
		} else {
			tables = append(tables, entry)
		}
	}

	var lines []string
	lines = append(lines, "-- WALDO SNAPSHOT v1")
	lines = append(lines, fmt.Sprintf("-- timestamp: %s", now.UTC().Format(time.RFC3339)))

	totalRows := 0

	// 2. Generate DDL + data for each table
	for _, t := range tables {
		descResult := e.executeUnlocked(fmt.Sprintf("DESCRIBE %s;", t.Name))
		ddl := reconstructCreateTable(t.Name, descResult)
		if ddl == "" {
			continue
		}
		lines = append(lines, ddl)
		info.TableCount++

		selectResult := e.executeUnlocked(fmt.Sprintf("SELECT * FROM %s;", t.Name))
		inserts := generateInserts(t.Name, selectResult)
		for _, ins := range inserts {
			lines = append(lines, ins)
			totalRows++
		}
	}

	// 3. Add view DDLs from tracked view definitions
	for _, v := range views {
		if ddl, ok := e.viewDDLs[v.Name]; ok {
			lines = append(lines, ddl)
		}
	}

	info.RowCount = totalRows

	// Update the header with final counts
	lines[2] = fmt.Sprintf("-- tables: %d, rows: %d", info.TableCount, totalRows)

	lines = append(lines, "-- END SNAPSHOT")

	// Write to temp file, then rename for atomicity
	content := strings.Join(lines, "\n") + "\n"
	filename := fmt.Sprintf("snapshot-%d.sql", now.UnixMilli())
	finalPath := filepath.Join(snapshotDir, filename)
	tmpPath := finalPath + ".tmp"

	if err := os.WriteFile(tmpPath, []byte(content), 0600); err != nil {
		return SnapshotInfo{}, fmt.Errorf("write snapshot: %w", err)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		os.Remove(tmpPath)
		return SnapshotInfo{}, fmt.Errorf("rename snapshot: %w", err)
	}

	info.Path = finalPath
	return info, nil
}

// executeUnlocked runs a SQL statement without locking (caller must hold lock).
func (e *Engine) executeUnlocked(sql string) string {
	csql := cString(sql)
	defer freeString(csql)
	cresult := cExecute(e.handle, csql)
	defer freeResult(cresult)
	return goString(cresult)
}

// CompactWAL truncates the WAL file after a successful snapshot.
func (e *Engine) CompactWAL() error {
	if e.walFile == nil {
		return nil
	}

	// Close current WAL
	e.walFile.Sync()
	e.walFile.Close()

	// Truncate
	if err := os.Truncate(e.walPath, 0); err != nil {
		// Try to reopen even if truncate failed
		f, openErr := os.OpenFile(e.walPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if openErr != nil {
			e.walFile = nil
			return fmt.Errorf("truncate WAL: %w; reopen WAL: %v", err, openErr)
		}
		e.walFile = f
		return fmt.Errorf("truncate WAL: %w", err)
	}

	// Reopen in append mode
	f, err := os.OpenFile(e.walPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		e.walFile = nil
		return fmt.Errorf("reopen WAL after compaction: %w", err)
	}
	e.walFile = f
	return nil
}

// findLatestSnapshot returns the path to the most recent snapshot file, or "" if none exist.
func findLatestSnapshot(snapshotDir string) string {
	entries, err := os.ReadDir(snapshotDir)
	if err != nil {
		return ""
	}

	var snapshots []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "snapshot-") && strings.HasSuffix(e.Name(), ".sql") {
			snapshots = append(snapshots, e.Name())
		}
	}
	if len(snapshots) == 0 {
		return ""
	}

	// Lexicographic sort — highest timestamp last
	sort.Strings(snapshots)
	return filepath.Join(snapshotDir, snapshots[len(snapshots)-1])
}

// cleanupSnapshots keeps only the most recent maxKeep snapshots, deleting older ones.
func cleanupSnapshots(snapshotDir string, maxKeep int) {
	entries, err := os.ReadDir(snapshotDir)
	if err != nil {
		return
	}

	var snapshots []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), "snapshot-") && strings.HasSuffix(e.Name(), ".sql") {
			snapshots = append(snapshots, e.Name())
		}
	}

	if len(snapshots) <= maxKeep {
		return
	}

	sort.Strings(snapshots)
	// Delete oldest (all except the last maxKeep)
	for _, name := range snapshots[:len(snapshots)-maxKeep] {
		os.Remove(filepath.Join(snapshotDir, name))
	}
}

// isValidWALLine checks if a WAL line is valid UTF-8 and doesn't contain null bytes.
func isValidWALLine(line string) bool {
	if strings.ContainsRune(line, '\x00') {
		return false
	}
	return utf8.ValidString(line)
}
