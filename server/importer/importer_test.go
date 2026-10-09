package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mockExecutor records all SQL statements executed.
type mockExecutor struct {
	statements []string
	failAt     int // -1 = never fail
}

func newMockExecutor() *mockExecutor {
	return &mockExecutor{failAt: -1}
}

func (m *mockExecutor) exec(sql string) (string, bool, error) {
	m.statements = append(m.statements, sql)
	if m.failAt >= 0 && len(m.statements)-1 >= m.failAt {
		return "Error: simulated failure", true, nil
	}
	return "OK", false, nil
}

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCSVAutoCreate(t *testing.T) {
	path := writeTempFile(t, "users.csv", "id,name,age\n1,Alice,30\n2,Bob,25\n3,Charlie,35\n")
	m := newMockExecutor()

	result, err := Import(Config{
		FilePath:  path,
		Format:    CSV,
		HasHeader: true,
		BatchSize: 100,
	}, m.exec)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.TableName != "users" {
		t.Errorf("table name = %q, want %q", result.TableName, "users")
	}
	if result.RowsImported != 3 {
		t.Errorf("rows imported = %d, want 3", result.RowsImported)
	}
	if len(m.statements) != 2 {
		t.Fatalf("expected 2 statements (CREATE + INSERT), got %d", len(m.statements))
	}

	// Check CREATE TABLE has inferred types
	create := m.statements[0]
	if !strings.Contains(create, "CREATE TABLE users") {
		t.Errorf("CREATE TABLE missing: %s", create)
	}
	if !strings.Contains(create, "id INT") {
		t.Errorf("expected id INT in CREATE: %s", create)
	}
	if !strings.Contains(create, "name TEXT") {
		t.Errorf("expected name TEXT in CREATE: %s", create)
	}
	if !strings.Contains(create, "age INT") {
		t.Errorf("expected age INT in CREATE: %s", create)
	}

	// Check INSERT
	insert := m.statements[1]
	if !strings.Contains(insert, "INSERT INTO users") {
		t.Errorf("INSERT missing table name: %s", insert)
	}
	if !strings.Contains(insert, "'Alice'") {
		t.Errorf("INSERT missing Alice: %s", insert)
	}
	// INT values should be unquoted
	if !strings.Contains(insert, "(1, 'Alice', 30)") {
		t.Errorf("INSERT row 1 malformed: %s", insert)
	}
}

func TestCSVIntoExistingTable(t *testing.T) {
	path := writeTempFile(t, "data.csv", "id,name\n1,Alice\n2,Bob\n")
	m := newMockExecutor()

	result, err := Import(Config{
		FilePath:  path,
		TableName: "existing_table",
		Format:    CSV,
		HasHeader: true,
		BatchSize: 100,
	}, m.exec)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.RowsImported != 2 {
		t.Errorf("rows imported = %d, want 2", result.RowsImported)
	}
	// Should NOT have a CREATE TABLE statement
	if len(m.statements) != 1 {
		t.Fatalf("expected 1 statement (INSERT only), got %d", len(m.statements))
	}
	if strings.Contains(m.statements[0], "CREATE TABLE") {
		t.Error("should not CREATE TABLE when importing into existing table")
	}
}

func TestCSVNoHeader(t *testing.T) {
	path := writeTempFile(t, "data.csv", "1,Alice,30\n2,Bob,25\n")
	m := newMockExecutor()

	result, err := Import(Config{
		FilePath:  path,
		Format:    CSV,
		HasHeader: false,
		BatchSize: 100,
	}, m.exec)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.RowsImported != 2 {
		t.Errorf("rows imported = %d, want 2", result.RowsImported)
	}

	// Check column names are auto-generated
	create := m.statements[0]
	if !strings.Contains(create, "col1") {
		t.Errorf("expected col1 in CREATE: %s", create)
	}
	if !strings.Contains(create, "col2") {
		t.Errorf("expected col2 in CREATE: %s", create)
	}
	if !strings.Contains(create, "col3") {
		t.Errorf("expected col3 in CREATE: %s", create)
	}
}

func TestJSONImport(t *testing.T) {
	path := writeTempFile(t, "scores.json", `[{"name":"Alice","score":9.5},{"name":"Bob","score":7.2}]`)
	m := newMockExecutor()

	result, err := Import(Config{
		FilePath:  path,
		Format:    JSON,
		BatchSize: 100,
	}, m.exec)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.TableName != "scores" {
		t.Errorf("table name = %q, want %q", result.TableName, "scores")
	}
	if result.RowsImported != 2 {
		t.Errorf("rows imported = %d, want 2", result.RowsImported)
	}

	// Should have CREATE + INSERT
	if len(m.statements) != 2 {
		t.Fatalf("expected 2 statements, got %d", len(m.statements))
	}

	create := m.statements[0]
	if !strings.Contains(create, "name TEXT") {
		t.Errorf("expected name TEXT: %s", create)
	}
	if !strings.Contains(create, "score FLOAT") {
		t.Errorf("expected score FLOAT: %s", create)
	}

	insert := m.statements[1]
	if !strings.Contains(insert, "'Alice'") || !strings.Contains(insert, "'Bob'") {
		t.Errorf("INSERT missing values: %s", insert)
	}
}

func TestTypeSniffing(t *testing.T) {
	tests := []struct {
		value    string
		expected string
	}{
		{"42", "INT"},
		{"-7", "INT"},
		{"3.14", "FLOAT"},
		{"2024-01-15", "DATE"},
		{"2024-01-15 10:30:00", "TIMESTAMP"},
		{"hello", "TEXT"},
		{"", ""},
	}
	for _, tt := range tests {
		got := sniffType(tt.value)
		if got != tt.expected {
			t.Errorf("sniffType(%q) = %q, want %q", tt.value, got, tt.expected)
		}
	}
}

func TestTypeWidening(t *testing.T) {
	// INT + FLOAT → FLOAT
	if got := widenType("INT", "FLOAT"); got != "FLOAT" {
		t.Errorf("widenType(INT, FLOAT) = %q, want FLOAT", got)
	}
	// INT + TEXT → TEXT
	if got := widenType("INT", "TEXT"); got != "TEXT" {
		t.Errorf("widenType(INT, TEXT) = %q, want TEXT", got)
	}
	// DATE + TIMESTAMP → TEXT
	if got := widenType("DATE", "TIMESTAMP"); got != "TEXT" {
		t.Errorf("widenType(DATE, TIMESTAMP) = %q, want TEXT", got)
	}
}

func TestBatching(t *testing.T) {
	// Generate 250 rows
	var sb strings.Builder
	sb.WriteString("id,value\n")
	for i := 1; i <= 250; i++ {
		sb.WriteString(strings.Join([]string{
			strings.Repeat("", 0) + string(rune('0'+i%10)),
			"val",
		}, ","))
		sb.WriteString("\n")
	}
	path := writeTempFile(t, "big.csv", sb.String())
	m := newMockExecutor()

	result, err := Import(Config{
		FilePath:  path,
		Format:    CSV,
		HasHeader: true,
		BatchSize: 100,
	}, m.exec)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.RowsImported != 250 {
		t.Errorf("rows imported = %d, want 250", result.RowsImported)
	}
	// 1 CREATE + 3 INSERT batches (100, 100, 50)
	if len(m.statements) != 4 {
		t.Errorf("expected 4 statements (1 CREATE + 3 INSERT), got %d", len(m.statements))
	}
}

func TestSQLEscaping(t *testing.T) {
	// Single quotes should be escaped
	if got := escapeSQL("it's", "TEXT"); got != "'it''s'" {
		t.Errorf("escapeSQL single quote = %q, want %q", got, "'it''s'")
	}
	// Empty string → NULL
	if got := escapeSQL("", "TEXT"); got != "NULL" {
		t.Errorf("escapeSQL empty = %q, want NULL", got)
	}
	// INT unquoted
	if got := escapeSQL("42", "INT"); got != "42" {
		t.Errorf("escapeSQL int = %q, want 42", got)
	}
	// Invalid INT → NULL
	if got := escapeSQL("abc", "INT"); got != "NULL" {
		t.Errorf("escapeSQL invalid int = %q, want NULL", got)
	}
	// FLOAT unquoted
	if got := escapeSQL("3.14", "FLOAT"); got != "3.14" {
		t.Errorf("escapeSQL float = %q, want 3.14", got)
	}
	// DATE quoted
	if got := escapeSQL("2024-01-15", "DATE"); got != "'2024-01-15'" {
		t.Errorf("escapeSQL date = %q, want '2024-01-15'", got)
	}
}

func TestFileNotFound(t *testing.T) {
	m := newMockExecutor()
	_, err := Import(Config{
		FilePath:  "/nonexistent/file.csv",
		Format:    CSV,
		HasHeader: true,
	}, m.exec)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	if !strings.Contains(err.Error(), "cannot read file") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestMalformedCSV(t *testing.T) {
	// Unbalanced quotes
	path := writeTempFile(t, "bad.csv", "a,b\n\"unclosed,value\n")
	m := newMockExecutor()
	_, err := Import(Config{
		FilePath:  path,
		Format:    CSV,
		HasHeader: true,
	}, m.exec)
	if err == nil {
		t.Fatal("expected error for malformed CSV")
	}
}

func TestEmptyFile(t *testing.T) {
	path := writeTempFile(t, "empty.csv", "")
	m := newMockExecutor()
	_, err := Import(Config{
		FilePath:  path,
		Format:    CSV,
		HasHeader: true,
	}, m.exec)
	if err == nil {
		t.Fatal("expected error for empty file")
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestDetectFormat(t *testing.T) {
	tests := []struct {
		path   string
		expect Format
		err    bool
	}{
		{"data.csv", CSV, false},
		{"data.CSV", CSV, false},
		{"data.json", JSON, false},
		{"data.JSON", JSON, false},
		{"data.txt", "", true},
	}
	for _, tt := range tests {
		got, err := DetectFormat(tt.path)
		if tt.err && err == nil {
			t.Errorf("DetectFormat(%q): expected error", tt.path)
		}
		if !tt.err && err != nil {
			t.Errorf("DetectFormat(%q): unexpected error: %v", tt.path, err)
		}
		if got != tt.expect {
			t.Errorf("DetectFormat(%q) = %q, want %q", tt.path, got, tt.expect)
		}
	}
}

func TestParseCopyInto(t *testing.T) {
	tests := []struct {
		sql       string
		table     string
		path      string
		format    Format
		hasHeader bool
		err       bool
	}{
		{
			sql:       "COPY INTO users FROM '/tmp/data.csv' FORMAT CSV HEADER;",
			table:     "users",
			path:      "/tmp/data.csv",
			format:    CSV,
			hasHeader: true,
		},
		{
			sql:       "COPY INTO scores FROM '/tmp/s.json' FORMAT JSON",
			table:     "scores",
			path:      "/tmp/s.json",
			format:    JSON,
			hasHeader: true,
		},
		{
			sql:       "COPY INTO raw FROM '/tmp/r.csv' FORMAT CSV NO HEADER",
			table:     "raw",
			path:      "/tmp/r.csv",
			format:    CSV,
			hasHeader: false,
		},
		{
			sql: "COPY INTO",
			err: true,
		},
	}
	for _, tt := range tests {
		cfg, err := ParseCopyInto(tt.sql)
		if tt.err {
			if err == nil {
				t.Errorf("ParseCopyInto(%q): expected error", tt.sql)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseCopyInto(%q): unexpected error: %v", tt.sql, err)
			continue
		}
		if cfg.TableName != tt.table {
			t.Errorf("table = %q, want %q", cfg.TableName, tt.table)
		}
		if cfg.FilePath != tt.path {
			t.Errorf("path = %q, want %q", cfg.FilePath, tt.path)
		}
		if cfg.Format != tt.format {
			t.Errorf("format = %q, want %q", cfg.Format, tt.format)
		}
		if cfg.HasHeader != tt.hasHeader {
			t.Errorf("hasHeader = %v, want %v", cfg.HasHeader, tt.hasHeader)
		}
	}
}

func TestTableNameFromFile(t *testing.T) {
	tests := []struct {
		path   string
		expect string
	}{
		{"/tmp/users.csv", "users"},
		{"/tmp/my-data.json", "my_data"},
		{"/tmp/test_file.csv", "test_file"},
		{"/tmp/.csv", "imported"},
	}
	for _, tt := range tests {
		got := tableNameFromFile(tt.path)
		if got != tt.expect {
			t.Errorf("tableNameFromFile(%q) = %q, want %q", tt.path, got, tt.expect)
		}
	}
}
