package router

import (
	"testing"
)

func TestOpTypeClassification(t *testing.T) {
	tests := []struct {
		sql    string
		wantOp OpType
	}{
		{"SELECT * FROM users", READ},
		{"INSERT INTO users (id, name) VALUES (1, 'alice')", WRITE},
		{"UPDATE users SET name = 'bob' WHERE id = 1", WRITE},
		{"DELETE FROM users WHERE id = 1", WRITE},
		{"CREATE TABLE foo (id INT)", DDL},
		{"DROP TABLE foo", DDL},
		{"ALTER TABLE foo ADD COLUMN bar INT", DDL},
		{"TRUNCATE TABLE foo", DDL},
		{"BEGIN", CONTROL},
		{"COMMIT", CONTROL},
		{"ROLLBACK", CONTROL},
		{"SHOW TABLES", READ},
		{"DESCRIBE users", READ},
		{"SHOW INDEXES ON users", READ},
	}

	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			meta, err := Extract(tt.sql)
			if err != nil {
				t.Fatalf("Extract(%q) error: %v", tt.sql, err)
			}
			if meta.Op != tt.wantOp {
				t.Errorf("Extract(%q).Op = %v, want %v", tt.sql, meta.Op, tt.wantOp)
			}
		})
	}
}

func TestTableExtraction(t *testing.T) {
	tests := []struct {
		sql        string
		wantTables []string
	}{
		{"SELECT * FROM users", []string{"users"}},
		{"SELECT * FROM users JOIN orders ON users.id = orders.user_id", []string{"users", "orders"}},
		{"SELECT * FROM users LEFT JOIN orders ON users.id = orders.user_id JOIN products ON orders.product_id = products.id", []string{"users", "orders", "products"}},
		{"INSERT INTO users (id, name) VALUES (1, 'alice')", []string{"users"}},
		{"CREATE TABLE products (id INT, name TEXT)", []string{"products"}},
		{"CREATE VIEW v AS SELECT * FROM users", []string{"v"}},
		{"DROP TABLE orders", []string{"orders"}},
		{"DROP VIEW v", []string{"v"}},
		{"CREATE INDEX idx ON users(id)", []string{"users"}},
		{"DROP INDEX idx ON users", []string{"users"}},
		{"ALTER TABLE foo ADD COLUMN bar INT", []string{"foo"}},
		{"TRUNCATE TABLE foo", []string{"foo"}},
		{"DESCRIBE users", []string{"users"}},
		{"SHOW INDEXES ON products", []string{"products"}},
		{"SELECT * FROM INFORMATION_SCHEMA.TABLES", []string{"INFORMATION_SCHEMA.TABLES"}},
	}

	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			meta, err := Extract(tt.sql)
			if err != nil {
				t.Fatalf("Extract(%q) error: %v", tt.sql, err)
			}
			if len(meta.Tables) != len(tt.wantTables) {
				t.Fatalf("Extract(%q).Tables = %v, want %v", tt.sql, meta.Tables, tt.wantTables)
			}
			for i, want := range tt.wantTables {
				if meta.Tables[i] != want {
					t.Errorf("Extract(%q).Tables[%d] = %q, want %q", tt.sql, i, meta.Tables[i], want)
				}
			}
		})
	}
}

func TestEqualityBindings(t *testing.T) {
	tests := []struct {
		sql          string
		wantBindings map[string]string
	}{
		{
			"SELECT * FROM users WHERE id = 5",
			map[string]string{"id": "5"},
		},
		{
			"SELECT * FROM users WHERE id = 5 AND status = 'active'",
			map[string]string{"id": "5", "status": "active"},
		},
		{
			"INSERT INTO users (id, name, age) VALUES (5, 'alice', 30)",
			map[string]string{"id": "5", "name": "alice", "age": "30"},
		},
		{
			"UPDATE users SET name = 'bob' WHERE id = 1",
			map[string]string{"id": "1"},
		},
		{
			"DELETE FROM users WHERE id = 1",
			map[string]string{"id": "1"},
		},
		{
			"SELECT * FROM users WHERE age > 20",
			map[string]string{},
		},
		{
			"SELECT * FROM users",
			map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			meta, err := Extract(tt.sql)
			if err != nil {
				t.Fatalf("Extract(%q) error: %v", tt.sql, err)
			}
			if len(meta.EqualityBindings) != len(tt.wantBindings) {
				t.Fatalf("Extract(%q).EqualityBindings = %v, want %v", tt.sql, meta.EqualityBindings, tt.wantBindings)
			}
			for k, wantV := range tt.wantBindings {
				gotV, ok := meta.EqualityBindings[k]
				if !ok {
					t.Errorf("Extract(%q).EqualityBindings missing key %q", tt.sql, k)
				} else if gotV != wantV {
					t.Errorf("Extract(%q).EqualityBindings[%q] = %q, want %q", tt.sql, k, gotV, wantV)
				}
			}
		})
	}
}

func TestIsMutating(t *testing.T) {
	tests := []struct {
		sql          string
		wantMutating bool
	}{
		{"SELECT * FROM users", false},
		{"SHOW TABLES", false},
		{"DESCRIBE users", false},
		{"INSERT INTO users (id) VALUES (1)", true},
		{"UPDATE users SET name = 'bob' WHERE id = 1", true},
		{"DELETE FROM users WHERE id = 1", true},
		{"CREATE TABLE foo (id INT)", true},
		{"DROP TABLE foo", true},
		{"ALTER TABLE foo ADD COLUMN bar INT", true},
		{"TRUNCATE TABLE foo", true},
		{"BEGIN", false},
		{"COMMIT", false},
		{"ROLLBACK", false},
	}

	for _, tt := range tests {
		t.Run(tt.sql, func(t *testing.T) {
			meta, err := Extract(tt.sql)
			if err != nil {
				t.Fatalf("Extract(%q) error: %v", tt.sql, err)
			}
			if meta.IsMutating != tt.wantMutating {
				t.Errorf("Extract(%q).IsMutating = %v, want %v", tt.sql, meta.IsMutating, tt.wantMutating)
			}
		})
	}
}

func TestErrorHandling(t *testing.T) {
	_, err := Extract("THIS IS NOT SQL AT ALL !!!")
	if err == nil {
		t.Error("Expected error for invalid SQL, got nil")
	}
}

func TestCompoundSelect(t *testing.T) {
	meta, err := Extract("SELECT * FROM users UNION SELECT * FROM admins")
	if err != nil {
		t.Fatalf("Extract compound select error: %v", err)
	}
	if meta.Op != READ {
		t.Errorf("Op = %v, want READ", meta.Op)
	}
	if len(meta.Tables) != 2 {
		t.Fatalf("Tables = %v, want [users, admins]", meta.Tables)
	}
	if meta.Tables[0] != "users" || meta.Tables[1] != "admins" {
		t.Errorf("Tables = %v, want [users, admins]", meta.Tables)
	}
}

func TestShowTablesNoTables(t *testing.T) {
	meta, err := Extract("SHOW TABLES")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if len(meta.Tables) != 0 {
		t.Errorf("SHOW TABLES should have empty tables, got %v", meta.Tables)
	}
}

func TestTransactionNoTables(t *testing.T) {
	for _, sql := range []string{"BEGIN", "COMMIT", "ROLLBACK"} {
		meta, err := Extract(sql)
		if err != nil {
			t.Fatalf("Extract(%q) error: %v", sql, err)
		}
		if len(meta.Tables) != 0 {
			t.Errorf("%s should have empty tables, got %v", sql, meta.Tables)
		}
	}
}

// Phase 33 tests

func TestOrderByMetadata(t *testing.T) {
	meta, err := Extract("SELECT * FROM users ORDER BY name DESC")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if meta.OrderByColumn != "name" {
		t.Errorf("OrderByColumn = %q, want %q", meta.OrderByColumn, "name")
	}
	if !meta.OrderByDesc {
		t.Error("OrderByDesc = false, want true")
	}
}

func TestOrderByASC(t *testing.T) {
	meta, err := Extract("SELECT * FROM users ORDER BY age")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if meta.OrderByColumn != "age" {
		t.Errorf("OrderByColumn = %q, want %q", meta.OrderByColumn, "age")
	}
	if meta.OrderByDesc {
		t.Error("OrderByDesc = true, want false")
	}
}

func TestLimitMetadata(t *testing.T) {
	meta, err := Extract("SELECT * FROM users LIMIT 10")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if meta.Limit != 10 {
		t.Errorf("Limit = %d, want 10", meta.Limit)
	}
}

func TestNoLimitMetadata(t *testing.T) {
	meta, err := Extract("SELECT * FROM users")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if meta.Limit != -1 {
		t.Errorf("Limit = %d, want -1", meta.Limit)
	}
}

func TestGroupByMetadata(t *testing.T) {
	meta, err := Extract("SELECT dept, COUNT(*) FROM employees GROUP BY dept")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if len(meta.GroupByColumns) != 1 || meta.GroupByColumns[0] != "dept" {
		t.Errorf("GroupByColumns = %v, want [dept]", meta.GroupByColumns)
	}
	if !meta.HasAggregates {
		t.Error("HasAggregates = false, want true")
	}
}

func TestAggregateMetadata(t *testing.T) {
	meta, err := Extract("SELECT COUNT(*), SUM(salary) FROM employees")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if !meta.HasAggregates {
		t.Error("HasAggregates = false, want true")
	}
	if len(meta.Aggregates) != 2 {
		t.Fatalf("len(Aggregates) = %d, want 2", len(meta.Aggregates))
	}
	if meta.Aggregates[0].Func != "COUNT" || meta.Aggregates[0].Column != "*" {
		t.Errorf("Aggregates[0] = {%q, %q}, want {COUNT, *}", meta.Aggregates[0].Func, meta.Aggregates[0].Column)
	}
	if meta.Aggregates[1].Func != "SUM" || meta.Aggregates[1].Column != "salary" {
		t.Errorf("Aggregates[1] = {%q, %q}, want {SUM, salary}", meta.Aggregates[1].Func, meta.Aggregates[1].Column)
	}
}

func TestHasJoinsMetadata(t *testing.T) {
	meta, err := Extract("SELECT * FROM users JOIN orders ON users.id = orders.user_id")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if !meta.HasJoins {
		t.Error("HasJoins = false, want true")
	}
}

func TestNoJoinsMetadata(t *testing.T) {
	meta, err := Extract("SELECT * FROM users")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if meta.HasJoins {
		t.Error("HasJoins = true, want false")
	}
}

func TestNoAggregatesMetadata(t *testing.T) {
	meta, err := Extract("SELECT name, age FROM users")
	if err != nil {
		t.Fatalf("Extract error: %v", err)
	}
	if meta.HasAggregates {
		t.Error("HasAggregates = true, want false")
	}
}
