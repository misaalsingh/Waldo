package sharding

import (
	"strings"
	"testing"
)

func TestParseResult_Table(t *testing.T) {
	input := `id | name | age
---+------+----
1  | alice | 30
2  | bob   | 25
(2 rows)`

	p := ParseResult(input)
	if !p.IsTable {
		t.Fatal("expected table result")
	}
	if p.RowCount != 2 {
		t.Fatalf("expected 2 rows, got %d", p.RowCount)
	}
	if !strings.Contains(p.Header, "id") {
		t.Fatalf("header missing 'id': %s", p.Header)
	}
}

func TestParseResult_EmptyTable(t *testing.T) {
	input := `id | name
---+-----
(0 rows)`

	p := ParseResult(input)
	if !p.IsTable {
		t.Fatal("expected table result")
	}
	if p.RowCount != 0 {
		t.Fatalf("expected 0 rows, got %d", p.RowCount)
	}
}

func TestParseResult_NonTable(t *testing.T) {
	input := "Created table 'users'"
	p := ParseResult(input)
	if p.IsTable {
		t.Fatal("expected non-table result")
	}
}

func TestMergeResults_SingleResult(t *testing.T) {
	input := `id | name
---+-----
1  | alice
(1 rows)`

	merged := MergeResults([]string{input})
	if merged != input {
		t.Fatalf("single result should pass through unchanged")
	}
}

func TestMergeResults_MultipleShards(t *testing.T) {
	shard0 := `id | name
---+-----
1  | alice
(1 rows)`

	shard1 := `id | name
---+-----
2  | bob
3  | charlie
(2 rows)`

	shard2 := `id | name
---+-----
(0 rows)`

	merged := MergeResults([]string{shard0, shard1, shard2})

	if !strings.Contains(merged, "alice") {
		t.Fatal("merged result missing 'alice'")
	}
	if !strings.Contains(merged, "bob") {
		t.Fatal("merged result missing 'bob'")
	}
	if !strings.Contains(merged, "charlie") {
		t.Fatal("merged result missing 'charlie'")
	}
	if !strings.Contains(merged, "(3 rows)") {
		t.Fatalf("expected '(3 rows)' in merged result, got: %s", merged)
	}
}

func TestMergeResults_AllEmpty(t *testing.T) {
	shard0 := `id | name
---+-----
(0 rows)`

	shard1 := `id | name
---+-----
(0 rows)`

	merged := MergeResults([]string{shard0, shard1})
	if !strings.Contains(merged, "(0 rows)") {
		t.Fatalf("expected '(0 rows)' in merged result, got: %s", merged)
	}
}

func TestMergeResults_NonTableResults(t *testing.T) {
	results := []string{
		"Created table 'users'",
		"Created table 'users'",
		"Created table 'users'",
	}
	merged := MergeResults(results)
	if merged != "Created table 'users'" {
		t.Fatalf("expected first result, got: %s", merged)
	}
}
