package importer

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Format represents the file format for import.
type Format string

const (
	CSV  Format = "csv"
	JSON Format = "json"
)

// Config holds the configuration for an import operation.
type Config struct {
	FilePath  string // path to the file to import
	TableName string // target table; empty = auto-create from filename
	Format    Format // csv or json
	HasHeader bool   // CSV: first row is column headers (default true)
	BatchSize int    // rows per INSERT statement (default 100)
}

// ImportResult contains the outcome of an import operation.
type ImportResult struct {
	TableName    string
	RowsImported int
	Errors       []string
}

// Executor runs a SQL statement and returns (result, isError, error).
type Executor func(sql string) (string, bool, error)

var (
	dateRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	timestampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$`)
)

// Import reads a file and imports its data into a table via the given executor.
func Import(cfg Config, exec Executor) (ImportResult, error) {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 100
	}

	data, err := os.ReadFile(cfg.FilePath)
	if err != nil {
		return ImportResult{}, fmt.Errorf("cannot read file: %w", err)
	}

	if len(data) == 0 {
		return ImportResult{}, fmt.Errorf("file is empty")
	}

	var columns []string
	var rows [][]string

	switch cfg.Format {
	case CSV:
		columns, rows, err = parseCSV(string(data), cfg.HasHeader)
	case JSON:
		columns, rows, err = parseJSON(data)
	default:
		return ImportResult{}, fmt.Errorf("unsupported format: %s", cfg.Format)
	}
	if err != nil {
		return ImportResult{}, err
	}

	if len(rows) == 0 {
		return ImportResult{}, fmt.Errorf("no data rows found")
	}

	tableName := cfg.TableName
	autoCreate := tableName == ""

	if autoCreate {
		tableName = tableNameFromFile(cfg.FilePath)
		colTypes := sniffTypes(columns, rows)

		var colDefs []string
		for i, col := range columns {
			colDefs = append(colDefs, fmt.Sprintf("%s %s", col, colTypes[i]))
		}
		createSQL := fmt.Sprintf("CREATE TABLE %s (%s);", tableName, strings.Join(colDefs, ", "))
		result, isErr, err := exec(createSQL)
		if err != nil {
			return ImportResult{}, fmt.Errorf("CREATE TABLE failed: %w", err)
		}
		if isErr {
			return ImportResult{}, fmt.Errorf("CREATE TABLE failed: %s", result)
		}
	}

	// Sniff types for value escaping (even for existing tables, we need to know how to format values)
	colTypes := sniffTypes(columns, rows)

	var importErrors []string
	imported := 0

	for i := 0; i < len(rows); i += cfg.BatchSize {
		end := i + cfg.BatchSize
		if end > len(rows) {
			end = len(rows)
		}
		batch := rows[i:end]

		sql := buildInsert(tableName, columns, batch, colTypes)
		result, isErr, err := exec(sql)
		if err != nil {
			importErrors = append(importErrors, fmt.Sprintf("batch %d-%d: %v", i+1, end, err))
			continue
		}
		if isErr {
			importErrors = append(importErrors, fmt.Sprintf("batch %d-%d: %s", i+1, end, result))
			continue
		}
		imported += len(batch)
	}

	return ImportResult{
		TableName:    tableName,
		RowsImported: imported,
		Errors:       importErrors,
	}, nil
}

// parseCSV parses CSV content into columns and rows.
func parseCSV(data string, hasHeader bool) ([]string, [][]string, error) {
	reader := csv.NewReader(strings.NewReader(data))
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("invalid CSV: %w", err)
	}
	if len(records) == 0 {
		return nil, nil, fmt.Errorf("CSV file has no records")
	}

	var columns []string
	var rows [][]string

	if hasHeader {
		if len(records) < 1 {
			return nil, nil, fmt.Errorf("CSV file has no records")
		}
		columns = records[0]
		rows = records[1:]
	} else {
		numCols := len(records[0])
		columns = make([]string, numCols)
		for i := range columns {
			columns[i] = fmt.Sprintf("col%d", i+1)
		}
		rows = records
	}

	// Trim whitespace from column names
	for i, col := range columns {
		columns[i] = strings.TrimSpace(col)
	}

	return columns, rows, nil
}

// parseJSON parses a JSON array of objects into columns and rows.
func parseJSON(data []byte) ([]string, [][]string, error) {
	var objects []map[string]interface{}
	if err := json.Unmarshal(data, &objects); err != nil {
		return nil, nil, fmt.Errorf("invalid JSON: expected array of objects: %w", err)
	}
	if len(objects) == 0 {
		return nil, nil, fmt.Errorf("JSON array is empty")
	}

	// Collect column names from first object (stable order)
	first := objects[0]
	columns := make([]string, 0, len(first))
	for key := range first {
		columns = append(columns, key)
	}
	// Sort for deterministic column order
	sortStrings(columns)

	// Build rows
	rows := make([][]string, 0, len(objects))
	for _, obj := range objects {
		row := make([]string, len(columns))
		for i, col := range columns {
			val, ok := obj[col]
			if !ok || val == nil {
				row[i] = ""
				continue
			}
			switch v := val.(type) {
			case string:
				row[i] = v
			case float64:
				// JSON numbers are float64; render ints without decimal
				if v == float64(int64(v)) {
					row[i] = strconv.FormatInt(int64(v), 10)
				} else {
					row[i] = strconv.FormatFloat(v, 'f', -1, 64)
				}
			case bool:
				row[i] = strconv.FormatBool(v)
			default:
				// Nested objects/arrays → serialize as JSON string
				b, _ := json.Marshal(v)
				row[i] = string(b)
			}
		}
		rows = append(rows, row)
	}

	return columns, rows, nil
}

// sortStrings sorts a string slice in place.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// sniffType determines the SQL type for a single value.
func sniffType(value string) string {
	if value == "" {
		return ""
	}
	if _, err := strconv.Atoi(value); err == nil {
		return "INT"
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return "FLOAT"
	}
	if dateRe.MatchString(value) {
		return "DATE"
	}
	if timestampRe.MatchString(value) {
		return "TIMESTAMP"
	}
	return "TEXT"
}

// sniffTypes determines the SQL type for each column by sampling rows.
func sniffTypes(columns []string, rows [][]string) []string {
	types := make([]string, len(columns))

	sampleSize := len(rows)
	if sampleSize > 100 {
		sampleSize = 100
	}

	for col := range columns {
		colType := ""
		for row := 0; row < sampleSize; row++ {
			if col >= len(rows[row]) {
				continue
			}
			val := rows[row][col]
			t := sniffType(val)
			if t == "" {
				continue // skip empty values
			}
			if colType == "" {
				colType = t
				continue
			}
			if colType != t {
				colType = widenType(colType, t)
			}
		}
		if colType == "" {
			colType = "TEXT"
		}
		types[col] = colType
	}
	return types
}

// widenType returns the wider of two types.
// Widening order: INT → FLOAT → TEXT. DATE/TIMESTAMP widen to TEXT if mixed.
func widenType(a, b string) string {
	if a == b {
		return a
	}
	if a == "TEXT" || b == "TEXT" {
		return "TEXT"
	}
	if (a == "INT" && b == "FLOAT") || (a == "FLOAT" && b == "INT") {
		return "FLOAT"
	}
	// Mixed DATE/TIMESTAMP or other combos → TEXT
	return "TEXT"
}

// tableNameFromFile derives a table name from a file path.
func tableNameFromFile(path string) string {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	// Sanitize: only keep alphanumeric and underscores
	var sb strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('_')
		}
	}
	result := sb.String()
	if result == "" {
		result = "imported"
	}
	return result
}

// escapeSQL formats a value for inclusion in a SQL VALUES clause.
func escapeSQL(value string, colType string) string {
	if value == "" {
		return "NULL"
	}
	switch colType {
	case "INT":
		if _, err := strconv.Atoi(value); err == nil {
			return value
		}
		return "NULL"
	case "FLOAT":
		if _, err := strconv.ParseFloat(value, 64); err == nil {
			return value
		}
		return "NULL"
	default:
		// TEXT, DATE, TIMESTAMP — single-quote escaped
		escaped := strings.ReplaceAll(value, "'", "''")
		return "'" + escaped + "'"
	}
}

// buildInsert creates a multi-row INSERT statement.
func buildInsert(table string, columns []string, rows [][]string, colTypes []string) string {
	var sb strings.Builder
	sb.WriteString("INSERT INTO ")
	sb.WriteString(table)
	sb.WriteString(" (")
	sb.WriteString(strings.Join(columns, ", "))
	sb.WriteString(") VALUES ")

	for i, row := range rows {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString("(")
		for j, val := range row {
			if j > 0 {
				sb.WriteString(", ")
			}
			ct := "TEXT"
			if j < len(colTypes) {
				ct = colTypes[j]
			}
			sb.WriteString(escapeSQL(val, ct))
		}
		// Pad missing columns with NULL
		for j := len(row); j < len(columns); j++ {
			sb.WriteString(", NULL")
		}
		sb.WriteString(")")
	}
	sb.WriteString(";")
	return sb.String()
}

// DetectFormat guesses the file format from the extension.
func DetectFormat(path string) (Format, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".csv":
		return CSV, nil
	case ".json":
		return JSON, nil
	default:
		return "", fmt.Errorf("cannot detect format from extension %q (use --format csv or --format json)", ext)
	}
}

// ParseCopyInto parses a COPY INTO SQL statement.
// Syntax: COPY INTO <table> FROM '<path>' FORMAT CSV|JSON [HEADER|NO HEADER]
func ParseCopyInto(sql string) (Config, error) {
	// Normalize
	trimmed := strings.TrimRight(strings.TrimSpace(sql), ";")

	// Use case-insensitive matching for keywords but preserve case for values
	upper := strings.ToUpper(trimmed)

	if !strings.HasPrefix(upper, "COPY INTO ") {
		return Config{}, fmt.Errorf("expected COPY INTO statement")
	}

	rest := trimmed[len("COPY INTO "):]

	// Extract table name (next token)
	parts := strings.Fields(rest)
	if len(parts) < 4 {
		return Config{}, fmt.Errorf("syntax: COPY INTO <table> FROM '<path>' FORMAT CSV|JSON [HEADER|NO HEADER]")
	}

	tableName := parts[0]

	if strings.ToUpper(parts[1]) != "FROM" {
		return Config{}, fmt.Errorf("expected FROM after table name")
	}

	// Extract file path (may be quoted)
	filePath := strings.Trim(parts[2], "'\"")

	if strings.ToUpper(parts[3]) != "FORMAT" {
		return Config{}, fmt.Errorf("expected FORMAT after file path")
	}

	if len(parts) < 5 {
		return Config{}, fmt.Errorf("expected format type (CSV or JSON) after FORMAT")
	}

	formatStr := strings.ToUpper(parts[4])
	var format Format
	switch formatStr {
	case "CSV":
		format = CSV
	case "JSON":
		format = JSON
	default:
		return Config{}, fmt.Errorf("unsupported format: %s (use CSV or JSON)", parts[4])
	}

	// Default: CSV has header
	hasHeader := true
	if len(parts) >= 6 {
		keyword := strings.ToUpper(parts[5])
		if keyword == "HEADER" {
			hasHeader = true
		} else if keyword == "NO" && len(parts) >= 7 && strings.ToUpper(parts[6]) == "HEADER" {
			hasHeader = false
		}
	}

	return Config{
		FilePath:  filePath,
		TableName: tableName,
		Format:    format,
		HasHeader: hasHeader,
		BatchSize: 100,
	}, nil
}
