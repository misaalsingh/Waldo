package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseShowTablesForSnapshot(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		expect []tableEntry
	}{
		{
			name:   "empty",
			input:  "(0 tables)",
			expect: nil,
		},
		{
			name: "tables only",
			input: `Tables:
  users (table)
  orders (table)`,
			expect: []tableEntry{
				{Name: "users", Kind: "table"},
				{Name: "orders", Kind: "table"},
			},
		},
		{
			name: "tables and views",
			input: `Tables:
  users (table)
  orders (table)
  active_users (view)`,
			expect: []tableEntry{
				{Name: "users", Kind: "table"},
				{Name: "orders", Kind: "table"},
				{Name: "active_users", Kind: "view"},
			},
		},
		{
			name:   "empty string",
			input:  "",
			expect: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseShowTablesForSnapshot(tt.input)
			if len(result) != len(tt.expect) {
				t.Fatalf("got %d entries, want %d", len(result), len(tt.expect))
			}
			for i, entry := range result {
				if entry.Name != tt.expect[i].Name || entry.Kind != tt.expect[i].Kind {
					t.Errorf("entry %d: got %+v, want %+v", i, entry, tt.expect[i])
				}
			}
		})
	}
}

func TestReconstructCreateTable(t *testing.T) {
	tests := []struct {
		name     string
		table    string
		describe string
		expect   string
	}{
		{
			name:  "simple table",
			table: "users",
			describe: `Table 'users':
  id INT PRIMARY KEY
  name TEXT NOT NULL
  age INT`,
			expect: "CREATE TABLE users (id INT PRIMARY KEY, name TEXT NOT NULL, age INT);",
		},
		{
			name:  "with auto increment and default",
			table: "orders",
			describe: `Table 'orders':
  id INT AUTO_INCREMENT PRIMARY KEY
  total FLOAT DEFAULT 0
  status TEXT DEFAULT pending`,
			expect: "CREATE TABLE orders (id INT AUTO_INCREMENT PRIMARY KEY, total FLOAT DEFAULT 0, status TEXT DEFAULT pending);",
		},
		{
			name:  "with foreign key",
			table: "orders",
			describe: `Table 'orders':
  id INT PRIMARY KEY
  user_id INT REFERENCES users(id)`,
			expect: "CREATE TABLE orders (id INT PRIMARY KEY, user_id INT REFERENCES users(id));",
		},
		{
			name:  "with varchar and vector",
			table: "items",
			describe: `Table 'items':
  id INT PRIMARY KEY
  name VARCHAR(100)
  embedding VECTOR(1536)`,
			expect: "CREATE TABLE items (id INT PRIMARY KEY, name VARCHAR(100), embedding VECTOR(1536));",
		},
		{
			name:  "with unique",
			table: "accounts",
			describe: `Table 'accounts':
  id INT PRIMARY KEY
  email TEXT UNIQUE`,
			expect: "CREATE TABLE accounts (id INT PRIMARY KEY, email TEXT UNIQUE);",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := reconstructCreateTable(tt.table, tt.describe)
			if result != tt.expect {
				t.Errorf("got:\n  %s\nwant:\n  %s", result, tt.expect)
			}
		})
	}
}

func TestGenerateInserts(t *testing.T) {
	tests := []struct {
		name   string
		table  string
		input  string
		expect []string
	}{
		{
			name:   "zero rows",
			table:  "users",
			input:  "(0 rows)",
			expect: nil,
		},
		{
			name:  "simple data",
			table: "users",
			input: `id | name  | age
---+-------+----
1  | Alice | 30
2  | Bob   | 25
(2 rows)`,
			expect: []string{
				"INSERT INTO users (id, name, age) VALUES (1, 'Alice', 30);",
				"INSERT INTO users (id, name, age) VALUES (2, 'Bob', 25);",
			},
		},
		{
			name:  "with NULL",
			table: "items",
			input: `id | name  | price
---+-------+------
1  | Chair | NULL
(1 rows)`,
			expect: []string{
				"INSERT INTO items (id, name, price) VALUES (1, 'Chair', NULL);",
			},
		},
		{
			name:  "with float",
			table: "orders",
			input: `id | total
---+------
1  | 99.50
(1 rows)`,
			expect: []string{
				"INSERT INTO orders (id, total) VALUES (1, 99.50);",
			},
		},
		{
			name:  "string with single quote",
			table: "notes",
			input: `id | text
---+-----
1  | it's a test
(1 rows)`,
			expect: []string{
				"INSERT INTO notes (id, text) VALUES (1, 'it''s a test');",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := generateInserts(tt.table, tt.input)
			if len(result) != len(tt.expect) {
				t.Fatalf("got %d inserts, want %d", len(result), len(tt.expect))
			}
			for i, ins := range result {
				if ins != tt.expect[i] {
					t.Errorf("insert %d:\n  got:  %s\n  want: %s", i, ins, tt.expect[i])
				}
			}
		})
	}
}

func TestIsNumeric(t *testing.T) {
	tests := []struct {
		input  string
		expect bool
	}{
		{"123", true},
		{"-5", true},
		{"3.14", true},
		{"-0.5", true},
		{"", false},
		{"abc", false},
		{"12.34.56", false},
		{"NULL", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := isNumeric(tt.input); got != tt.expect {
				t.Errorf("isNumeric(%q) = %v, want %v", tt.input, got, tt.expect)
			}
		})
	}
}

func TestIsSeparatorLine(t *testing.T) {
	tests := []struct {
		input  string
		expect bool
	}{
		{"---+-------+----", true},
		{"------", true},
		{"-+-+-", true},
		{"abc", false},
		{"---a---", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := isSeparatorLine(tt.input); got != tt.expect {
				t.Errorf("isSeparatorLine(%q) = %v, want %v", tt.input, got, tt.expect)
			}
		})
	}
}

func TestIsValidWALLine(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		expect bool
	}{
		{"valid SQL", "INSERT INTO users VALUES (1, 'test');", true},
		{"null byte", "INSERT INTO\x00users", false},
		{"empty", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isValidWALLine(tt.input); got != tt.expect {
				t.Errorf("isValidWALLine(%q) = %v, want %v", tt.input, got, tt.expect)
			}
		})
	}
}

func TestFindLatestSnapshot(t *testing.T) {
	dir := t.TempDir()

	// No snapshots
	if got := findLatestSnapshot(dir); got != "" {
		t.Errorf("expected empty, got %q", got)
	}

	// Create some snapshot files
	for _, name := range []string{"snapshot-1000.sql", "snapshot-3000.sql", "snapshot-2000.sql"} {
		os.WriteFile(filepath.Join(dir, name), []byte("-- test"), 0600)
	}

	got := findLatestSnapshot(dir)
	expect := filepath.Join(dir, "snapshot-3000.sql")
	if got != expect {
		t.Errorf("got %q, want %q", got, expect)
	}
}

func TestCleanupSnapshots(t *testing.T) {
	dir := t.TempDir()

	// Create 7 snapshot files
	for _, ts := range []string{"1000", "2000", "3000", "4000", "5000", "6000", "7000"} {
		os.WriteFile(filepath.Join(dir, "snapshot-"+ts+".sql"), []byte("-- test"), 0600)
	}

	cleanupSnapshots(dir, 5)

	entries, _ := os.ReadDir(dir)
	if len(entries) != 5 {
		t.Fatalf("expected 5 snapshots, got %d", len(entries))
	}

	// Oldest two should be gone
	for _, name := range []string{"snapshot-1000.sql", "snapshot-2000.sql"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted", name)
		}
	}
}

func TestReconstructColumnDef(t *testing.T) {
	tests := []struct {
		input  string
		expect string
	}{
		{"id INT PRIMARY KEY", "id INT PRIMARY KEY"},
		{"name TEXT NOT NULL", "name TEXT NOT NULL"},
		{"age INT DEFAULT 0", "age INT DEFAULT 0"},
		{"id INT AUTO_INCREMENT PRIMARY KEY", "id INT AUTO_INCREMENT PRIMARY KEY"},
		{"email VARCHAR(100)", "email VARCHAR(100)"},
		{"user_id INT REFERENCES users(id)", "user_id INT REFERENCES users(id)"},
		{"code TEXT UNIQUE", "code TEXT UNIQUE"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := reconstructColumnDef(tt.input); got != tt.expect {
				t.Errorf("got %q, want %q", got, tt.expect)
			}
		})
	}
}
