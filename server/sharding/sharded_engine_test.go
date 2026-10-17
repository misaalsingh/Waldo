package sharding

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShardFor_Deterministic(t *testing.T) {
	// Same key always maps to same shard
	shard1 := ShardFor("42", 3)
	shard2 := ShardFor("42", 3)
	if shard1 != shard2 {
		t.Fatalf("same key returned different shards: %d vs %d", shard1, shard2)
	}
}

func TestShardFor_Range(t *testing.T) {
	numShards := 5
	for _, key := range []string{"1", "2", "100", "hello", "world", ""} {
		idx := ShardFor(key, numShards)
		if idx < 0 || idx >= numShards {
			t.Fatalf("ShardFor(%q, %d) = %d, out of range", key, numShards, idx)
		}
	}
}

func TestShardFor_Distribution(t *testing.T) {
	// Check that keys distribute across shards (not all to one)
	numShards := 4
	counts := make(map[int]int)
	for i := 0; i < 100; i++ {
		key := string(rune('0' + i))
		counts[ShardFor(key, numShards)]++
	}
	// With 100 keys and 4 shards, each should get at least 1
	for i := 0; i < numShards; i++ {
		if counts[i] == 0 {
			t.Fatalf("shard %d got 0 keys out of 100 — bad distribution", i)
		}
	}
}

func TestLoadClusterConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cluster.yaml")

	content := `num_shards: 3
shard_keys:
  orders: user_id
  products: category_id
`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadClusterConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.NumShards != 3 {
		t.Fatalf("expected 3 shards, got %d", cfg.NumShards)
	}
	if cfg.ShardKeys["orders"] != "user_id" {
		t.Fatalf("expected orders shard key 'user_id', got %q", cfg.ShardKeys["orders"])
	}
	if cfg.ShardKeys["products"] != "category_id" {
		t.Fatalf("expected products shard key 'category_id', got %q", cfg.ShardKeys["products"])
	}
}

func TestLoadClusterConfig_InvalidShards(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cluster.yaml")

	if err := os.WriteFile(path, []byte("num_shards: 0\n"), 0600); err != nil {
		t.Fatal(err)
	}

	_, err := LoadClusterConfig(path)
	if err == nil {
		t.Fatal("expected error for num_shards: 0")
	}
}

func TestLoadClusterConfig_MissingFile(t *testing.T) {
	_, err := LoadClusterConfig("/nonexistent/cluster.yaml")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestSaveClusterConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cluster.yaml")

	cfg := &ClusterConfig{
		NumShards: 4,
		ShardKeys: map[string]string{"users": "email"},
	}

	if err := SaveClusterConfig(path, cfg); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadClusterConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.NumShards != 4 {
		t.Fatalf("expected 4 shards, got %d", loaded.NumShards)
	}
	if loaded.ShardKeys["users"] != "email" {
		t.Fatalf("expected shard key 'email', got %q", loaded.ShardKeys["users"])
	}
}

func TestParsePKFromDescribe(t *testing.T) {
	output := `Table 'users':
  id INT PRIMARY KEY
  name TEXT NOT NULL
  age INT`

	pk := parsePKFromDescribe(output)
	if pk != "id" {
		t.Fatalf("expected PK 'id', got %q", pk)
	}
}

func TestParsePKFromDescribe_NoPK(t *testing.T) {
	output := `Table 'logs':
  ts TIMESTAMP
  msg TEXT`

	pk := parsePKFromDescribe(output)
	if pk != "" {
		t.Fatalf("expected no PK, got %q", pk)
	}
}

func TestParseTableNames(t *testing.T) {
	output := `Tables:
  users (table)
  orders (table)
  user_summary (view)`

	tables := parseTableNames(output)
	if len(tables) != 2 {
		t.Fatalf("expected 2 tables, got %d: %v", len(tables), tables)
	}
	if tables[0] != "users" || tables[1] != "orders" {
		t.Fatalf("unexpected tables: %v", tables)
	}
}
