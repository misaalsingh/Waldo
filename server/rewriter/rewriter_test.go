package rewriter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/vecdb/vecdb/server/embedding"
)

// mockEmbedder returns a fixed vector for any input.
type mockEmbedder struct {
	dims int
}

func (m *mockEmbedder) Embed(text string) ([]float32, error) {
	vec := make([]float32, m.dims)
	for i := range vec {
		vec[i] = float32(i) * 0.01
	}
	return vec, nil
}

func (m *mockEmbedder) Dimensions() int { return m.dims }

// testRegistry creates a registry with a single mock model for testing.
func testRegistry(dims int) *embedding.Registry {
	return embedding.NewTestRegistry("test-model", &mockEmbedder{dims: dims})
}

func TestRewriteCreate(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	sql := "CREATE TABLE docs (id INT, content TEXT EMBED);"
	result, err := rw.RewriteCreate(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(result, "content TEXT") {
		t.Errorf("expected 'content TEXT', got: %s", result)
	}
	if !strings.Contains(result, "__vec_content VECTOR(3)") {
		t.Errorf("expected '__vec_content VECTOR(3)', got: %s", result)
	}
	if strings.Contains(result, "EMBED") {
		t.Errorf("EMBED keyword should be stripped, got: %s", result)
	}

	// Check schema was registered
	s := schema.Get("docs")
	if s == nil {
		t.Fatal("schema not registered for 'docs'")
	}
	if s.EmbedColumn.ColumnName != "content" {
		t.Errorf("expected embed column 'content', got '%s'", s.EmbedColumn.ColumnName)
	}
	if s.EmbedColumn.VecColumnName != "__vec_content" {
		t.Errorf("expected vec column '__vec_content', got '%s'", s.EmbedColumn.VecColumnName)
	}
	if s.EmbedColumn.ColumnIndex != 1 {
		t.Errorf("expected column index 1, got %d", s.EmbedColumn.ColumnIndex)
	}
}

func TestRewriteCreateWithModel(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	sql := "CREATE TABLE docs (id INT, content TEXT EMBED(test-model));"
	result, err := rw.RewriteCreate(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(result, "__vec_content VECTOR(3)") {
		t.Errorf("expected '__vec_content VECTOR(3)', got: %s", result)
	}

	s := schema.Get("docs")
	if s == nil {
		t.Fatal("schema not registered")
	}
	if s.EmbedColumn.ModelName != "test-model" {
		t.Errorf("expected model 'test-model', got '%s'", s.EmbedColumn.ModelName)
	}
}

func TestRewriteCreateNoEmbed(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	sql := "CREATE TABLE users (id INT, name TEXT);"
	result, err := rw.RewriteCreate(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != sql {
		t.Errorf("expected pass-through, got: %s", result)
	}
}

func TestRewriteCreateMultipleEmbedError(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	sql := "CREATE TABLE docs (id INT, a TEXT EMBED, b TEXT EMBED);"
	_, err := rw.RewriteCreate(sql)
	if err == nil {
		t.Fatal("expected error for multiple TEXT EMBED columns")
	}
}

func TestRewriteInsert(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	// Register schema first
	schema.Register(&TableSchema{
		TableName: "docs",
		EmbedColumn: &EmbedColumnInfo{
			ColumnName:    "content",
			VecColumnName: "__vec_content",
			ColumnIndex:   1,
			Dims:          3,
			ModelName:     "test-model",
		},
		TotalColumns: 3,
	})

	sql := "INSERT INTO docs VALUES (1, 'hello world');"
	result, err := rw.RewriteInsert(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should have the vector appended
	if !strings.Contains(result, "[0,0.01,0.02]") {
		t.Errorf("expected vector literal appended, got: %s", result)
	}
	// Original values should still be there
	if !strings.Contains(result, "'hello world'") {
		t.Errorf("expected original text preserved, got: %s", result)
	}
}

func TestRewriteInsertNoEmbed(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	sql := "INSERT INTO users VALUES (1, 'alice');"
	result, err := rw.RewriteInsert(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != sql {
		t.Errorf("expected pass-through, got: %s", result)
	}
}

func TestRewriteSelect(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	// Register schema so the model can be looked up
	schema.Register(&TableSchema{
		TableName: "docs",
		EmbedColumn: &EmbedColumnInfo{
			ColumnName:    "content",
			VecColumnName: "__vec_content",
			ColumnIndex:   1,
			Dims:          3,
			ModelName:     "test-model",
		},
		TotalColumns: 3,
	})

	sql := "SELECT id, content FROM docs WHERE content SIMILAR TO 'fuzzy animals' LIMIT 5;"
	result, err := rw.RewriteSelect(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should replace `content SIMILAR TO 'fuzzy animals'` with `SIMILAR([...])`
	if strings.Contains(result, "SIMILAR TO") {
		t.Errorf("SIMILAR TO should be rewritten, got: %s", result)
	}
	if !strings.Contains(result, "SIMILAR([0,0.01,0.02])") {
		t.Errorf("expected SIMILAR([...]), got: %s", result)
	}
	if !strings.Contains(result, "LIMIT 5") {
		t.Errorf("expected LIMIT preserved, got: %s", result)
	}
}

func TestRewriteSelectNoSimilarTo(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	sql := "SELECT * FROM users WHERE age > 20;"
	result, err := rw.RewriteSelect(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != sql {
		t.Errorf("expected pass-through, got: %s", result)
	}
}

func TestRewriteDrop(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	schema.Register(&TableSchema{TableName: "docs"})
	if schema.Get("docs") == nil {
		t.Fatal("schema should exist before drop")
	}

	_, err := rw.RewriteDrop("DROP TABLE docs;")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if schema.Get("docs") != nil {
		t.Error("schema should be removed after drop")
	}
}

func TestRewriteDispatch(t *testing.T) {
	schema := NewSchemaTracker()
	rw := NewRewriter(testRegistry(3), schema)

	// UPDATE should pass through unchanged
	sql := "UPDATE users SET name = 'bob' WHERE id = 1;"
	result, err := rw.Rewrite(sql)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != sql {
		t.Errorf("expected pass-through for UPDATE, got: %s", result)
	}
}

func TestFormatVector(t *testing.T) {
	vec := []float32{0.1, -0.2, 0.003}
	result := formatVector(vec)
	fmt.Println("formatVector:", result)
	if !strings.HasPrefix(result, "[") || !strings.HasSuffix(result, "]") {
		t.Errorf("expected brackets, got: %s", result)
	}
	if !strings.Contains(result, "0.1") {
		t.Errorf("expected 0.1 in output, got: %s", result)
	}
}
