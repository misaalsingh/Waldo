package sdk_test

import (
	"strings"
	"testing"

	"github.com/vecdb/vecdb/sdk"
)

const serverAddr = "localhost:50051"

func TestCreateAndInsert(t *testing.T) {
	c, err := sdk.Connect(serverAddr)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	// CREATE TABLE
	result, err := c.Execute("CREATE TABLE test_users (id INT, name TEXT, age INT)")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.Contains(result, "Created table") {
		t.Fatalf("unexpected create result: %s", result)
	}

	// INSERT
	result, err = c.Execute("INSERT INTO test_users VALUES (1, 'Alice', 30)")
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if !strings.Contains(result, "Inserted 1 row") {
		t.Fatalf("unexpected insert result: %s", result)
	}

	result, err = c.Execute("INSERT INTO test_users VALUES (2, 'Bob', 25)")
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	// SELECT *
	result, err = c.Execute("SELECT * FROM test_users")
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if !strings.Contains(result, "Alice") || !strings.Contains(result, "Bob") {
		t.Fatalf("select missing data: %s", result)
	}
	if !strings.Contains(result, "2 rows") {
		t.Fatalf("expected 2 rows: %s", result)
	}

	// SELECT with WHERE
	result, err = c.Execute("SELECT name FROM test_users WHERE age > 27")
	if err != nil {
		t.Fatalf("select where: %v", err)
	}
	if !strings.Contains(result, "Alice") {
		t.Fatalf("expected Alice: %s", result)
	}
}

func TestErrorHandling(t *testing.T) {
	c, err := sdk.Connect(serverAddr)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	// Query non-existent table
	_, err = c.Execute("SELECT * FROM no_such_table")
	if err == nil {
		t.Fatal("expected error for non-existent table")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateAndDelete(t *testing.T) {
	c, err := sdk.Connect(serverAddr)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer c.Close()

	c.Execute("CREATE TABLE test_crud (id INT, name TEXT, score INT)")
	c.Execute("INSERT INTO test_crud VALUES (1, 'Carol', 80)")
	c.Execute("INSERT INTO test_crud VALUES (2, 'Dave', 90)")

	// UPDATE
	result, err := c.Execute("UPDATE test_crud SET score = 85 WHERE name = 'Carol'")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !strings.Contains(result, "Updated 1 row") {
		t.Fatalf("unexpected update result: %s", result)
	}

	// DELETE
	result, err = c.Execute("DELETE FROM test_crud WHERE id = 2")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !strings.Contains(result, "Deleted 1 row") {
		t.Fatalf("unexpected delete result: %s", result)
	}

	// Verify only Carol remains
	result, err = c.Execute("SELECT * FROM test_crud")
	if err != nil {
		t.Fatalf("select after delete: %v", err)
	}
	if strings.Contains(result, "Dave") {
		t.Fatalf("Dave should be deleted: %s", result)
	}
	if !strings.Contains(result, "1 rows") {
		t.Fatalf("expected 1 row: %s", result)
	}
}
