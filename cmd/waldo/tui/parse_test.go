package tui

import (
	"testing"
)

func TestParseSelectResult(t *testing.T) {
	input := `id | name | age
---+---------+-----
1  | Alice   | 30
2  | Bob     | 25
(2 rows)`

	data, ok := ParseSelectResult(input)
	if !ok {
		t.Fatal("expected ParseSelectResult to return true")
	}
	if len(data.Headers) != 3 {
		t.Fatalf("expected 3 headers, got %d", len(data.Headers))
	}
	if data.Headers[0] != "id" || data.Headers[1] != "name" || data.Headers[2] != "age" {
		t.Fatalf("unexpected headers: %v", data.Headers)
	}
	if data.RowCount != 2 {
		t.Fatalf("expected 2 rows, got %d", data.RowCount)
	}
	if data.Rows[0][1] != "Alice" {
		t.Fatalf("expected Alice, got %s", data.Rows[0][1])
	}
	if data.Rows[1][1] != "Bob" {
		t.Fatalf("expected Bob, got %s", data.Rows[1][1])
	}
}

func TestParseSelectResultEmpty(t *testing.T) {
	input := `id | name
---+------
(0 rows)`

	data, ok := ParseSelectResult(input)
	if !ok {
		t.Fatal("expected ok for empty result set")
	}
	if data.RowCount != 0 {
		t.Fatalf("expected 0 rows, got %d", data.RowCount)
	}
}

func TestParseSelectResultNotTable(t *testing.T) {
	_, ok := ParseSelectResult("Table created: users")
	if ok {
		t.Fatal("expected false for non-table output")
	}
}

func TestParseShowTables(t *testing.T) {
	input := `Tables:
  users (table)
  active_users (view)
  products (table)`

	tables := ParseShowTables(input)
	if len(tables) != 3 {
		t.Fatalf("expected 3 tables, got %d", len(tables))
	}
	if tables[0].Name != "users" || tables[0].Kind != "table" {
		t.Fatalf("unexpected first table: %+v", tables[0])
	}
	if tables[1].Name != "active_users" || tables[1].Kind != "view" {
		t.Fatalf("unexpected second table: %+v", tables[1])
	}
}

func TestParseShowTablesEmpty(t *testing.T) {
	tables := ParseShowTables("(0 tables)")
	if len(tables) != 0 {
		t.Fatalf("expected 0 tables, got %d", len(tables))
	}
}

func TestParseDescribe(t *testing.T) {
	input := `Table 'users':
  id INT PRIMARY KEY AUTO_INCREMENT
  name TEXT
  age INT
  bio TEXT EMBED`

	cols := ParseDescribe(input)
	if len(cols) != 4 {
		t.Fatalf("expected 4 columns, got %d", len(cols))
	}
	if cols[0].Name != "id" || cols[0].Type != "INT" || cols[0].Modifiers != "PRIMARY KEY AUTO_INCREMENT" {
		t.Fatalf("unexpected first column: %+v", cols[0])
	}
	if cols[1].Name != "name" || cols[1].Type != "TEXT" || cols[1].Modifiers != "" {
		t.Fatalf("unexpected second column: %+v", cols[1])
	}
	if cols[3].Name != "bio" || cols[3].Modifiers != "EMBED" {
		t.Fatalf("unexpected fourth column: %+v", cols[3])
	}
}

func TestParseDescribeEmpty(t *testing.T) {
	cols := ParseDescribe("Table 'empty':")
	if len(cols) != 0 {
		t.Fatalf("expected 0 columns, got %d", len(cols))
	}
}
