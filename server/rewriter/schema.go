package rewriter

import "sync"

// EmbedColumnInfo describes a TEXT EMBED column and its generated vector column.
type EmbedColumnInfo struct {
	ColumnName    string // original column name (e.g. "content")
	VecColumnName string // generated vector column (e.g. "__vec_content")
	ColumnIndex   int    // position in the original column list
	Dims          int    // embedding dimensions
}

// TableSchema tracks embed column info for a single table.
type TableSchema struct {
	TableName    string
	EmbedColumn  *EmbedColumnInfo // at most one per table
	TotalColumns int              // total columns including the generated vector column
}

// SchemaTracker maintains an in-memory map of tables with embed columns.
type SchemaTracker struct {
	mu     sync.RWMutex
	tables map[string]*TableSchema
}

// NewSchemaTracker creates an empty schema tracker.
func NewSchemaTracker() *SchemaTracker {
	return &SchemaTracker{
		tables: make(map[string]*TableSchema),
	}
}

// Register adds or replaces the schema for a table.
func (s *SchemaTracker) Register(schema *TableSchema) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tables[schema.TableName] = schema
}

// Get returns the schema for a table, or nil if not tracked.
func (s *SchemaTracker) Get(tableName string) *TableSchema {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tables[tableName]
}

// Remove deletes the schema for a table.
func (s *SchemaTracker) Remove(tableName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tables, tableName)
}
