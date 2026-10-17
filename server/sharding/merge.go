package sharding

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/vecdb/vecdb/server/router"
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

// splitRowCells splits a pipe-delimited row into trimmed cell values.
func splitRowCells(row string) []string {
	parts := strings.Split(row, "|")
	cells := make([]string, len(parts))
	for i, p := range parts {
		cells[i] = strings.TrimSpace(p)
	}
	return cells
}

// joinRowCells joins cell values into a pipe-delimited row matching header alignment.
func joinRowCells(cells []string) string {
	padded := make([]string, len(cells))
	for i, c := range cells {
		padded[i] = " " + c + " "
	}
	// First cell has no leading space
	if len(padded) > 0 {
		padded[0] = cells[0] + " "
	}
	return strings.Join(padded, "|")
}

// buildResult constructs a table result string from header, separator, and rows.
func buildResult(header, separator string, rows []string) string {
	var b strings.Builder
	b.WriteString(header)
	b.WriteByte('\n')
	b.WriteString(separator)
	b.WriteByte('\n')
	for _, row := range rows {
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteString(fmt.Sprintf("(%d rows)", len(rows)))
	return b.String()
}

// parseNumeric tries to parse a cell value as float64.
func parseNumeric(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// formatNumeric formats a float, using integer representation when possible.
func formatNumeric(v float64) string {
	if v == math.Trunc(v) && !math.IsInf(v, 0) && !math.IsNaN(v) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// MergeResultsWithMeta combines results from multiple shards with awareness of
// aggregates, ORDER BY, LIMIT, and GROUP BY from the query metadata.
func MergeResultsWithMeta(results []string, meta router.QueryMetadata) string {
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

	if !hasTable {
		for _, r := range results {
			if strings.TrimSpace(r) != "" {
				return r
			}
		}
		return results[0]
	}

	// Find template
	var template ParsedResult
	for _, p := range parsed {
		if p.IsTable {
			template = p
			break
		}
	}

	// Collect all rows
	var allRows []string
	for _, p := range parsed {
		if p.IsTable {
			allRows = append(allRows, p.Rows...)
		}
	}

	headerCells := splitRowCells(template.Header)

	// Case 1: Aggregate without GROUP BY — merge into single row
	if meta.HasAggregates && len(meta.GroupByColumns) == 0 && len(allRows) > 0 {
		return mergeAggregateRows(allRows, headerCells, meta, template)
	}

	// Case 2: GROUP BY + aggregates — re-group and re-aggregate
	if meta.HasAggregates && len(meta.GroupByColumns) > 0 && len(allRows) > 0 {
		return mergeGroupByRows(allRows, headerCells, meta, template)
	}

	// Case 3: ORDER BY and/or LIMIT (no aggregates)
	if meta.OrderByColumn != "" || meta.Limit > 0 {
		allRows = applySortAndLimit(allRows, headerCells, meta)
		return buildResult(template.Header, template.Separator, allRows)
	}

	// Fallback: naive merge
	return buildResult(template.Header, template.Separator, allRows)
}

// mergeAggregateRows merges aggregate results (no GROUP BY) across shards into a single row.
func mergeAggregateRows(rows []string, headerCells []string, meta router.QueryMetadata, tmpl ParsedResult) string {
	numCols := len(headerCells)
	merged := make([]float64, numCols)
	counts := make([]float64, numCols) // for tracking MIN/MAX init
	inited := make([]bool, numCols)

	for _, row := range rows {
		cells := splitRowCells(row)
		for col := 0; col < numCols && col < len(cells) && col < len(meta.Aggregates); col++ {
			val, ok := parseNumeric(cells[col])
			if !ok {
				continue
			}
			agg := meta.Aggregates[col]
			switch agg.Func {
			case "COUNT", "SUM":
				merged[col] += val
				inited[col] = true
			case "MIN":
				if !inited[col] || val < merged[col] {
					merged[col] = val
					inited[col] = true
				}
			case "MAX":
				if !inited[col] || val > merged[col] {
					merged[col] = val
					inited[col] = true
				}
			case "AVG":
				// AVG-of-AVGs is approximate — true AVG requires SUM+COUNT rewrite
				// which is handled at the scatter layer. If we get here, do weighted average.
				merged[col] += val
				counts[col]++
				inited[col] = true
			default:
				// Non-aggregate column — take last value
				merged[col] = val
				inited[col] = true
			}
		}
	}

	// Finalize AVGs
	for col := 0; col < numCols && col < len(meta.Aggregates); col++ {
		if meta.Aggregates[col].Func == "AVG" && counts[col] > 0 {
			merged[col] = merged[col] / counts[col]
		}
	}

	// Build result row
	resultCells := make([]string, numCols)
	for col := 0; col < numCols; col++ {
		resultCells[col] = formatNumeric(merged[col])
	}

	return buildResult(tmpl.Header, tmpl.Separator, []string{joinRowCells(resultCells)})
}

// mergeGroupByRows re-groups and re-aggregates rows across shards by GROUP BY columns.
func mergeGroupByRows(rows []string, headerCells []string, meta router.QueryMetadata, tmpl ParsedResult) string {
	numCols := len(headerCells)

	// Find GROUP BY column indices
	groupIndices := make([]int, 0, len(meta.GroupByColumns))
	for _, gcol := range meta.GroupByColumns {
		for i, hc := range headerCells {
			if strings.EqualFold(hc, gcol) {
				groupIndices = append(groupIndices, i)
				break
			}
		}
	}

	type groupEntry struct {
		key       string
		vals      []float64
		counts    []float64
		inited    []bool
		groupCols []string // original string values for group key columns
	}

	groups := make(map[string]*groupEntry)
	var groupOrder []string // maintain insertion order

	for _, row := range rows {
		cells := splitRowCells(row)

		// Build group key
		keyParts := make([]string, len(groupIndices))
		for i, gi := range groupIndices {
			if gi < len(cells) {
				keyParts[i] = cells[gi]
			}
		}
		key := strings.Join(keyParts, "\x00")

		entry, exists := groups[key]
		if !exists {
			entry = &groupEntry{
				key:       key,
				vals:      make([]float64, numCols),
				counts:    make([]float64, numCols),
				inited:    make([]bool, numCols),
				groupCols: keyParts,
			}
			groups[key] = entry
			groupOrder = append(groupOrder, key)
		}

		for col := 0; col < numCols && col < len(cells) && col < len(meta.Aggregates); col++ {
			agg := meta.Aggregates[col]
			if agg.Func == "" {
				// Group key column — keep string value
				continue
			}
			val, ok := parseNumeric(cells[col])
			if !ok {
				continue
			}
			switch agg.Func {
			case "COUNT", "SUM":
				entry.vals[col] += val
				entry.inited[col] = true
			case "MIN":
				if !entry.inited[col] || val < entry.vals[col] {
					entry.vals[col] = val
					entry.inited[col] = true
				}
			case "MAX":
				if !entry.inited[col] || val > entry.vals[col] {
					entry.vals[col] = val
					entry.inited[col] = true
				}
			case "AVG":
				entry.vals[col] += val
				entry.counts[col]++
				entry.inited[col] = true
			}
		}
	}

	// Build result rows
	var resultRows []string
	for _, key := range groupOrder {
		entry := groups[key]
		resultCells := make([]string, numCols)

		groupIdx := 0
		for col := 0; col < numCols; col++ {
			isGroupCol := false
			for _, gi := range groupIndices {
				if gi == col {
					isGroupCol = true
					break
				}
			}
			if isGroupCol {
				if groupIdx < len(entry.groupCols) {
					resultCells[col] = entry.groupCols[groupIdx]
				}
				groupIdx++
			} else if col < len(meta.Aggregates) {
				agg := meta.Aggregates[col]
				if agg.Func == "AVG" && entry.counts[col] > 0 {
					resultCells[col] = formatNumeric(entry.vals[col] / entry.counts[col])
				} else {
					resultCells[col] = formatNumeric(entry.vals[col])
				}
			}
		}
		resultRows = append(resultRows, joinRowCells(resultCells))
	}

	// Apply ORDER BY + LIMIT if present
	if meta.OrderByColumn != "" || meta.Limit > 0 {
		resultRows = applySortAndLimit(resultRows, headerCells, meta)
	}

	return buildResult(tmpl.Header, tmpl.Separator, resultRows)
}

// applySortAndLimit sorts rows by the ORDER BY column and applies LIMIT.
func applySortAndLimit(rows []string, headerCells []string, meta router.QueryMetadata) []string {
	if meta.OrderByColumn != "" {
		// Find column index
		orderIdx := -1
		for i, hc := range headerCells {
			if strings.EqualFold(hc, meta.OrderByColumn) {
				orderIdx = i
				break
			}
		}

		if orderIdx >= 0 {
			sort.SliceStable(rows, func(a, b int) bool {
				cellsA := splitRowCells(rows[a])
				cellsB := splitRowCells(rows[b])

				var valA, valB string
				if orderIdx < len(cellsA) {
					valA = cellsA[orderIdx]
				}
				if orderIdx < len(cellsB) {
					valB = cellsB[orderIdx]
				}

				// Try numeric comparison first
				numA, okA := parseNumeric(valA)
				numB, okB := parseNumeric(valB)
				if okA && okB {
					if meta.OrderByDesc {
						return numA > numB
					}
					return numA < numB
				}

				// Fall back to string comparison
				if meta.OrderByDesc {
					return valA > valB
				}
				return valA < valB
			})
		}
	}

	if meta.Limit > 0 && len(rows) > meta.Limit {
		rows = rows[:meta.Limit]
	}

	return rows
}

// RewriteAVGToSumCount rewrites AVG(col) in a SQL query to SUM(col) and COUNT(col)
// for correct cross-shard aggregation. Returns the rewritten SQL and info needed
// to reconstruct AVG in the merge layer.
type AVGRewrite struct {
	OriginalSQL string
	RewrittenSQL string
	AVGPositions []int // indices in meta.Aggregates that were AVG
}

func RewriteAVGQuery(sql string, meta router.QueryMetadata) *AVGRewrite {
	if !meta.HasAggregates {
		return nil
	}

	// Check if there are any AVG aggregates
	var avgPositions []int
	for i, agg := range meta.Aggregates {
		if agg.Func == "AVG" {
			avgPositions = append(avgPositions, i)
		}
	}
	if len(avgPositions) == 0 {
		return nil
	}

	// Rewrite AVG(col) -> SUM(col), COUNT(col) using string replacement
	rewritten := sql
	for _, pos := range avgPositions {
		col := meta.Aggregates[pos].Column
		oldExpr := "AVG(" + col + ")"
		newExpr := "SUM(" + col + "), COUNT(" + col + ")"
		// Case-insensitive replacement
		idx := strings.Index(strings.ToUpper(rewritten), strings.ToUpper(oldExpr))
		if idx >= 0 {
			rewritten = rewritten[:idx] + newExpr + rewritten[idx+len(oldExpr):]
		}
	}

	return &AVGRewrite{
		OriginalSQL:  sql,
		RewrittenSQL: rewritten,
		AVGPositions: avgPositions,
	}
}

// MergeAVGResults merges SUM+COUNT pairs back into AVG values.
// The rewritten query has SUM(col), COUNT(col) where AVG(col) was.
// We sum the SUMs, sum the COUNTs, then compute AVG = totalSum / totalCount.
func MergeAVGResults(results []string, rewrite *AVGRewrite, meta router.QueryMetadata) string {
	if len(results) == 0 {
		return ""
	}

	parsed := make([]ParsedResult, len(results))
	var tmpl ParsedResult
	for i, r := range results {
		parsed[i] = ParseResult(r)
		if parsed[i].IsTable && tmpl.Header == "" {
			tmpl = parsed[i]
		}
	}

	// Collect all rows
	var allRows []string
	for _, p := range parsed {
		if p.IsTable {
			allRows = append(allRows, p.Rows...)
		}
	}
	if len(allRows) == 0 {
		return results[0]
	}

	headerCells := splitRowCells(tmpl.Header)
	numRewrittenCols := len(headerCells)

	// Each AVG was expanded to SUM + COUNT (2 columns), so the rewritten result
	// has extra columns. We need to accumulate SUM and COUNT per AVG position,
	// then produce the original column layout.
	numAVGs := len(rewrite.AVGPositions)
	numOrigCols := numRewrittenCols - numAVGs // each AVG added 1 extra column

	// Accumulate values
	sums := make([]float64, numRewrittenCols)
	for _, row := range allRows {
		cells := splitRowCells(row)
		for col := 0; col < numRewrittenCols && col < len(cells); col++ {
			val, ok := parseNumeric(cells[col])
			if ok {
				sums[col] += val
			}
		}
	}

	// Build result with original column count
	resultCells := make([]string, 0, numOrigCols)
	rewrittenCol := 0
	origAggIdx := 0
	avgIdx := 0

	for origAggIdx < len(meta.Aggregates) {
		if avgIdx < numAVGs && origAggIdx == rewrite.AVGPositions[avgIdx] {
			// This was an AVG — next two rewritten cols are SUM and COUNT
			if rewrittenCol+1 < numRewrittenCols {
				totalSum := sums[rewrittenCol]
				totalCount := sums[rewrittenCol+1]
				if totalCount > 0 {
					resultCells = append(resultCells, formatNumeric(totalSum/totalCount))
				} else {
					resultCells = append(resultCells, "0")
				}
				rewrittenCol += 2
			}
			avgIdx++
		} else {
			// Non-AVG aggregate or plain column — take accumulated value
			if rewrittenCol < numRewrittenCols {
				resultCells = append(resultCells, formatNumeric(sums[rewrittenCol]))
				rewrittenCol++
			}
		}
		origAggIdx++
	}

	// Reconstruct original header
	origHeaderCells := make([]string, 0, numOrigCols)
	rewrittenCol = 0
	avgIdx = 0
	for origAggIdx := 0; origAggIdx < len(meta.Aggregates); origAggIdx++ {
		if avgIdx < numAVGs && origAggIdx == rewrite.AVGPositions[avgIdx] {
			// Replace SUM(col) header with AVG(col)
			col := meta.Aggregates[origAggIdx].Column
			origHeaderCells = append(origHeaderCells, "AVG("+col+")")
			rewrittenCol += 2 // skip SUM and COUNT headers
			avgIdx++
		} else {
			if rewrittenCol < numRewrittenCols {
				origHeaderCells = append(origHeaderCells, headerCells[rewrittenCol])
				rewrittenCol++
			}
		}
	}

	header := joinRowCells(origHeaderCells)
	// Build separator
	sepParts := make([]string, len(origHeaderCells))
	for i, h := range origHeaderCells {
		sepParts[i] = strings.Repeat("-", len(h)+2)
	}
	separator := strings.Join(sepParts, "+")

	return buildResult(header, separator, []string{joinRowCells(resultCells)})
}
