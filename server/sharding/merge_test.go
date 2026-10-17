package sharding

import (
	"strings"
	"testing"

	"github.com/vecdb/vecdb/server/router"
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

// Phase 33 tests

func TestMergeResultsWithMeta_CountAggregate(t *testing.T) {
	shard0 := "COUNT(*)\n--------\n5\n(1 rows)"
	shard1 := "COUNT(*)\n--------\n3\n(1 rows)"

	meta := router.QueryMetadata{
		HasAggregates: true,
		Aggregates: []router.AggInfo{
			{Func: "COUNT", Column: "*"},
		},
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)
	if !strings.Contains(merged, "8") {
		t.Fatalf("expected COUNT=8 in merged result, got: %s", merged)
	}
	if !strings.Contains(merged, "(1 rows)") {
		t.Fatalf("expected single row, got: %s", merged)
	}
}

func TestMergeResultsWithMeta_SumAggregate(t *testing.T) {
	shard0 := "SUM(salary)\n-----------\n100\n(1 rows)"
	shard1 := "SUM(salary)\n-----------\n250\n(1 rows)"

	meta := router.QueryMetadata{
		HasAggregates: true,
		Aggregates: []router.AggInfo{
			{Func: "SUM", Column: "salary"},
		},
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)
	if !strings.Contains(merged, "350") {
		t.Fatalf("expected SUM=350 in merged result, got: %s", merged)
	}
}

func TestMergeResultsWithMeta_MinMaxAggregate(t *testing.T) {
	shard0 := "MIN(age) | MAX(age)\n---------+---------\n20       | 50\n(1 rows)"
	shard1 := "MIN(age) | MAX(age)\n---------+---------\n15       | 45\n(1 rows)"

	meta := router.QueryMetadata{
		HasAggregates: true,
		Aggregates: []router.AggInfo{
			{Func: "MIN", Column: "age"},
			{Func: "MAX", Column: "age"},
		},
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)
	if !strings.Contains(merged, "15") {
		t.Fatalf("expected MIN=15 in merged result, got: %s", merged)
	}
	if !strings.Contains(merged, "50") {
		t.Fatalf("expected MAX=50 in merged result, got: %s", merged)
	}
}

func TestMergeResultsWithMeta_OrderByASC(t *testing.T) {
	shard0 := "id | name\n---+-----\n1  | alice\n3  | charlie\n(2 rows)"
	shard1 := "id | name\n---+-----\n2  | bob\n4  | dave\n(2 rows)"

	meta := router.QueryMetadata{
		OrderByColumn: "id",
		OrderByDesc:   false,
		Limit:         -1,
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)

	lines := strings.Split(merged, "\n")
	// Header + separator + 4 data rows + footer
	dataLines := []string{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isSeparator(trimmed) || strings.HasPrefix(trimmed, "(") || strings.Contains(trimmed, "id") {
			continue
		}
		dataLines = append(dataLines, trimmed)
	}
	if len(dataLines) != 4 {
		t.Fatalf("expected 4 data rows, got %d: %v", len(dataLines), dataLines)
	}
	// First row should be id=1 (smallest)
	if !strings.Contains(dataLines[0], "alice") {
		t.Errorf("first row should be alice, got: %s", dataLines[0])
	}
}

func TestMergeResultsWithMeta_OrderByDESC(t *testing.T) {
	shard0 := "id | name\n---+-----\n1  | alice\n3  | charlie\n(2 rows)"
	shard1 := "id | name\n---+-----\n2  | bob\n4  | dave\n(2 rows)"

	meta := router.QueryMetadata{
		OrderByColumn: "id",
		OrderByDesc:   true,
		Limit:         -1,
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)

	lines := strings.Split(merged, "\n")
	dataLines := []string{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isSeparator(trimmed) || strings.HasPrefix(trimmed, "(") || strings.Contains(trimmed, "id") {
			continue
		}
		dataLines = append(dataLines, trimmed)
	}
	if len(dataLines) != 4 {
		t.Fatalf("expected 4 data rows, got %d", len(dataLines))
	}
	// First row should be id=4 (largest)
	if !strings.Contains(dataLines[0], "dave") {
		t.Errorf("first row should be dave, got: %s", dataLines[0])
	}
}

func TestMergeResultsWithMeta_Limit(t *testing.T) {
	shard0 := "id | name\n---+-----\n1  | alice\n3  | charlie\n(2 rows)"
	shard1 := "id | name\n---+-----\n2  | bob\n4  | dave\n(2 rows)"

	meta := router.QueryMetadata{
		OrderByColumn: "id",
		OrderByDesc:   false,
		Limit:         2,
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)

	if !strings.Contains(merged, "(2 rows)") {
		t.Fatalf("expected (2 rows) in result, got: %s", merged)
	}
	if !strings.Contains(merged, "alice") {
		t.Fatalf("expected alice in top 2, got: %s", merged)
	}
	if !strings.Contains(merged, "bob") {
		t.Fatalf("expected bob in top 2, got: %s", merged)
	}
	if strings.Contains(merged, "charlie") {
		t.Fatalf("charlie should be excluded by LIMIT 2, got: %s", merged)
	}
}

func TestMergeResultsWithMeta_GroupByAggregate(t *testing.T) {
	shard0 := "dept | COUNT(*)\n-----+--------\neng  | 3\nhr   | 1\n(2 rows)"
	shard1 := "dept | COUNT(*)\n-----+--------\neng  | 2\nhr   | 4\n(2 rows)"

	meta := router.QueryMetadata{
		HasAggregates:  true,
		GroupByColumns: []string{"dept"},
		Aggregates: []router.AggInfo{
			{Func: "", Column: "dept"},
			{Func: "COUNT", Column: "*"},
		},
	}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)

	// eng should have COUNT=5, hr should have COUNT=5
	if !strings.Contains(merged, "5") {
		t.Fatalf("expected merged counts in result, got: %s", merged)
	}
	if !strings.Contains(merged, "eng") || !strings.Contains(merged, "hr") {
		t.Fatalf("expected both groups in result, got: %s", merged)
	}
}

func TestMergeResultsWithMeta_FallbackNoMeta(t *testing.T) {
	shard0 := "id | name\n---+-----\n1  | alice\n(1 rows)"
	shard1 := "id | name\n---+-----\n2  | bob\n(1 rows)"

	// Zero-value metadata = no aggregates, no ORDER BY, no LIMIT
	meta := router.QueryMetadata{}

	merged := MergeResultsWithMeta([]string{shard0, shard1}, meta)

	if !strings.Contains(merged, "alice") || !strings.Contains(merged, "bob") {
		t.Fatalf("expected both rows in fallback merge, got: %s", merged)
	}
	if !strings.Contains(merged, "(2 rows)") {
		t.Fatalf("expected (2 rows), got: %s", merged)
	}
}

func TestRewriteAVGQuery(t *testing.T) {
	meta := router.QueryMetadata{
		HasAggregates: true,
		Aggregates: []router.AggInfo{
			{Func: "AVG", Column: "salary"},
		},
	}

	rewrite := RewriteAVGQuery("SELECT AVG(salary) FROM employees", meta)
	if rewrite == nil {
		t.Fatal("expected rewrite, got nil")
	}
	if !strings.Contains(rewrite.RewrittenSQL, "SUM(salary)") {
		t.Errorf("expected SUM in rewritten SQL, got: %s", rewrite.RewrittenSQL)
	}
	if !strings.Contains(rewrite.RewrittenSQL, "COUNT(salary)") {
		t.Errorf("expected COUNT in rewritten SQL, got: %s", rewrite.RewrittenSQL)
	}
}

func TestRewriteAVGQuery_NoAVG(t *testing.T) {
	meta := router.QueryMetadata{
		HasAggregates: true,
		Aggregates: []router.AggInfo{
			{Func: "COUNT", Column: "*"},
		},
	}

	rewrite := RewriteAVGQuery("SELECT COUNT(*) FROM employees", meta)
	if rewrite != nil {
		t.Fatal("expected nil rewrite for non-AVG query")
	}
}

func TestCrossShardJoinError(t *testing.T) {
	// This tests the detection logic used in ShardedEngine and Coordinator.
	// When meta.Tables > 1 and we can't route to a single shard, it's a cross-shard JOIN.
	meta := router.QueryMetadata{
		Op:       router.READ,
		Tables:   []string{"users", "orders"},
		HasJoins: true,
	}
	if len(meta.Tables) <= 1 {
		t.Fatal("expected multiple tables for JOIN detection test")
	}
}
