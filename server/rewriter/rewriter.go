package rewriter

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/vecdb/vecdb/server/embedding"
)

// Rewriter intercepts SQL statements and rewrites them to support
// TEXT EMBED columns and SIMILAR TO 'text' queries.
type Rewriter struct {
	registry *embedding.Registry
	schema   *SchemaTracker
}

// NewRewriter creates a rewriter backed by the given model registry.
func NewRewriter(registry *embedding.Registry, schema *SchemaTracker) *Rewriter {
	return &Rewriter{
		registry: registry,
		schema:   schema,
	}
}

// Rewrite dispatches by statement type and rewrites if needed.
// Returns the (possibly rewritten) SQL and any error.
func (r *Rewriter) Rewrite(sql string) (string, error) {
	trimmed := strings.TrimSpace(sql)
	upper := strings.ToUpper(trimmed)

	switch {
	case strings.HasPrefix(upper, "CREATE"):
		return r.RewriteCreate(trimmed)
	case strings.HasPrefix(upper, "INSERT"):
		return r.RewriteInsert(trimmed)
	case strings.HasPrefix(upper, "SELECT"):
		return r.RewriteSelect(trimmed)
	case strings.HasPrefix(upper, "DROP"):
		return r.RewriteDrop(trimmed)
	default:
		return sql, nil
	}
}

// RewriteCreate detects TEXT EMBED columns, strips EMBED, appends a
// __vec_<col> VECTOR(dims) column, and registers the table in the schema tracker.
func (r *Rewriter) RewriteCreate(sql string) (string, error) {
	upperSQL := strings.ToUpper(sql)
	if !strings.Contains(upperSQL, "EMBED") {
		return sql, nil
	}

	// Extract table name: CREATE TABLE <name> (...)
	tableRe := regexp.MustCompile(`(?i)CREATE\s+TABLE\s+(\w+)\s*\(`)
	tableMatch := tableRe.FindStringSubmatch(sql)
	if tableMatch == nil {
		return sql, nil
	}
	tableName := tableMatch[1]

	// Extract the content between the outer parens
	openIdx := strings.Index(sql, "(")
	closeIdx := strings.LastIndex(sql, ")")
	if openIdx < 0 || closeIdx < 0 || closeIdx <= openIdx {
		return sql, nil
	}

	colDefs := sql[openIdx+1 : closeIdx]
	cols := splitColumns(colDefs)

	// Regex to extract model name from TEXT EMBED(model_name)
	embedModelRe := regexp.MustCompile(`(?i)TEXT\s+EMBED\((\w+)\)`)

	var embedColName string
	var embedColIndex int
	var modelName string
	var newCols []string

	for i, col := range cols {
		trimCol := strings.TrimSpace(col)
		upperCol := strings.ToUpper(trimCol)

		if strings.Contains(upperCol, "TEXT EMBED") || strings.Contains(upperCol, "TEXT  EMBED") {
			if embedColName != "" {
				return "", fmt.Errorf("only one TEXT EMBED column per table is supported")
			}
			// Extract column name — it's the first word
			parts := strings.Fields(trimCol)
			embedColName = parts[0]
			embedColIndex = i

			// Check for explicit model name: TEXT EMBED(model_name)
			if m := embedModelRe.FindStringSubmatch(trimCol); m != nil {
				modelName = m[1]
			} else {
				modelName = r.registry.DefaultName()
			}

			// Rewrite to just "name TEXT"
			newCols = append(newCols, embedColName+" TEXT")
		} else {
			newCols = append(newCols, trimCol)
		}
	}

	if embedColName == "" {
		return sql, nil
	}

	// Look up dimensions from the registry
	dims, err := r.registry.DimensionsFor(modelName)
	if err != nil {
		return "", fmt.Errorf("model lookup: %w", err)
	}

	vecColName := "__vec_" + embedColName
	newCols = append(newCols, vecColName+" VECTOR("+strconv.Itoa(dims)+")")

	// Register in schema tracker
	r.schema.Register(&TableSchema{
		TableName: tableName,
		EmbedColumn: &EmbedColumnInfo{
			ColumnName:    embedColName,
			VecColumnName: vecColName,
			ColumnIndex:   embedColIndex,
			Dims:          dims,
			ModelName:     modelName,
		},
		TotalColumns: len(newCols),
	})

	// Rebuild the SQL
	prefix := sql[:openIdx+1]
	suffix := sql[closeIdx:]
	return prefix + strings.Join(newCols, ", ") + suffix, nil
}

// RewriteInsert detects tables with embed columns, extracts the text value,
// embeds it, and appends the vector literal to each VALUES row.
// Supports multi-row INSERT: VALUES (...), (...), ...
func (r *Rewriter) RewriteInsert(sql string) (string, error) {
	// Extract table name: INSERT INTO <name> [(cols)] VALUES (...)
	tableRe := regexp.MustCompile(`(?i)INSERT\s+INTO\s+(\w+)\s+`)
	tableMatch := tableRe.FindStringSubmatch(sql)
	if tableMatch == nil {
		return sql, nil
	}
	tableName := tableMatch[1]

	schema := r.schema.Get(tableName)
	if schema == nil || schema.EmbedColumn == nil {
		return sql, nil
	}

	// Find the VALUES keyword
	upperSQL := strings.ToUpper(sql)
	valuesIdx := strings.Index(upperSQL, "VALUES")
	if valuesIdx < 0 {
		return sql, nil
	}

	prefix := sql[:valuesIdx+6]
	afterValues := sql[valuesIdx+6:]

	// Process each value row: (...), (...), ...
	var rewrittenRows []string
	remaining := afterValues

	for {
		remaining = strings.TrimSpace(remaining)
		if len(remaining) == 0 || remaining[0] != '(' {
			break
		}

		openIdx := 0
		closeIdx := findMatchingParen(remaining, openIdx)
		if closeIdx < 0 {
			return sql, nil
		}

		valuesPart := remaining[openIdx+1 : closeIdx]
		values := splitValues(valuesPart)

		if schema.EmbedColumn.ColumnIndex >= len(values) {
			return "", fmt.Errorf("INSERT has %d values but embed column is at index %d", len(values), schema.EmbedColumn.ColumnIndex)
		}

		// Extract the text value at the embed column index
		textVal := strings.TrimSpace(values[schema.EmbedColumn.ColumnIndex])
		text := stripQuotes(textVal)

		// Look up the correct embedder for this table's model
		emb, err := r.registry.Get(schema.EmbedColumn.ModelName)
		if err != nil {
			return "", fmt.Errorf("model lookup: %w", err)
		}

		// Embed the text
		vec, err := emb.Embed(text)
		if err != nil {
			return "", fmt.Errorf("embedding failed: %w", err)
		}

		vecLit := formatVector(vec)
		values = append(values, vecLit)

		rewrittenRows = append(rewrittenRows, "("+strings.Join(values, ", ")+")")

		// Move past this row
		remaining = remaining[closeIdx+1:]
		remaining = strings.TrimSpace(remaining)
		if len(remaining) > 0 && remaining[0] == ',' {
			remaining = remaining[1:]
		}
	}

	if len(rewrittenRows) == 0 {
		return sql, nil
	}

	// Rebuild: prefix + rewritten rows + any trailing content (like ;)
	result := prefix + " " + strings.Join(rewrittenRows, ", ")
	remaining = strings.TrimSpace(remaining)
	if len(remaining) > 0 {
		result += remaining
	}

	return result, nil
}

// RewriteSelect detects `<col> SIMILAR TO '<text>'` and rewrites it to `SIMILAR([...])`.
func (r *Rewriter) RewriteSelect(sql string) (string, error) {
	// Match: <column> SIMILAR TO '<text>'
	similarToRe := regexp.MustCompile(`(?i)(\w+)\s+SIMILAR\s+TO\s+'([^']*)'`)
	match := similarToRe.FindStringSubmatchIndex(sql)
	if match == nil {
		return sql, nil
	}

	colName := sql[match[2]:match[3]]
	text := sql[match[4]:match[5]]

	// Try to find the table for this column by extracting FROM clause
	var modelName string
	tableRe := regexp.MustCompile(`(?i)FROM\s+(\w+)`)
	tableMatch := tableRe.FindStringSubmatch(sql)
	if tableMatch != nil {
		if schema := r.schema.Get(tableMatch[1]); schema != nil && schema.EmbedColumn != nil {
			modelName = schema.EmbedColumn.ModelName
		}
	}

	// Fall back to scanning all tracked tables for a matching column
	if modelName == "" {
		modelName = r.schema.FindModelByColumn(colName)
	}

	// Fall back to default model
	if modelName == "" {
		modelName = r.registry.DefaultName()
	}

	emb, err := r.registry.Get(modelName)
	if err != nil {
		return "", fmt.Errorf("model lookup: %w", err)
	}

	vec, err := emb.Embed(text)
	if err != nil {
		return "", fmt.Errorf("embedding failed: %w", err)
	}

	vecLit := formatVector(vec)

	// Replace `<col> SIMILAR TO '<text>'` with `SIMILAR([...])`
	rewritten := sql[:match[0]] + "SIMILAR(" + vecLit + ")" + sql[match[1]:]
	return rewritten, nil
}

// RewriteDrop removes the table from the schema tracker and passes through.
func (r *Rewriter) RewriteDrop(sql string) (string, error) {
	tableRe := regexp.MustCompile(`(?i)DROP\s+TABLE\s+(\w+)`)
	tableMatch := tableRe.FindStringSubmatch(sql)
	if tableMatch != nil {
		r.schema.Remove(tableMatch[1])
	}
	return sql, nil
}

// splitColumns splits column definitions by comma, but not commas inside VECTOR(n).
func splitColumns(s string) []string {
	var result []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				result = append(result, s[start:i])
				start = i + 1
			}
		}
	}
	result = append(result, s[start:])
	return result
}

// splitValues splits VALUES list by comma, respecting quoted strings and brackets.
func splitValues(s string) []string {
	var result []string
	depth := 0
	inQuote := false
	start := 0

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inQuote {
			inQuote = true
		} else if ch == '\'' && inQuote {
			inQuote = false
		} else if !inQuote {
			switch ch {
			case '(', '[':
				depth++
			case ')', ']':
				depth--
			case ',':
				if depth == 0 {
					result = append(result, s[start:i])
					start = i + 1
				}
			}
		}
	}
	result = append(result, s[start:])
	return result
}

// findMatchingParen finds the closing ')' for the '(' at position openIdx.
func findMatchingParen(s string, openIdx int) int {
	depth := 0
	inQuote := false
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' {
			inQuote = !inQuote
		} else if !inQuote {
			switch ch {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return i
				}
			}
		}
	}
	return -1
}

// stripQuotes removes surrounding single quotes from a string.
func stripQuotes(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	return s
}

// formatVector converts a float32 slice to a bracket-delimited string like [0.1,-0.2,0.3].
func formatVector(vec []float32) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}
