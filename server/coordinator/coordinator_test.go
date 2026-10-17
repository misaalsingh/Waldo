package coordinator

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestConfigLoadSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "coordinator.yaml")

	cfg := &CoordinatorConfig{
		NumShards: 2,
		ShardKeys: map[string]string{"users": "id"},
		Nodes: []NodeConfig{
			{Address: "node1:50051", Role: "leader", ShardIDs: []int{0}},
			{Address: "node2:50052", Role: "leader", ShardIDs: []int{1}},
			{Address: "node3:50053", Role: "follower", ShardIDs: []int{0, 1}},
		},
	}

	if err := SaveCoordinatorConfig(path, cfg); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := LoadCoordinatorConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if loaded.NumShards != 2 {
		t.Errorf("NumShards = %d, want 2", loaded.NumShards)
	}
	if len(loaded.Nodes) != 3 {
		t.Errorf("len(Nodes) = %d, want 3", len(loaded.Nodes))
	}
	if loaded.ShardKeys["users"] != "id" {
		t.Errorf("ShardKeys[users] = %q, want 'id'", loaded.ShardKeys["users"])
	}
}

func TestConfigLoadNotFound(t *testing.T) {
	_, err := LoadCoordinatorConfig("/nonexistent/coordinator.yaml")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		cfg     CoordinatorConfig
		wantErr bool
	}{
		{
			name:    "zero shards",
			cfg:     CoordinatorConfig{NumShards: 0, Nodes: []NodeConfig{{Address: "a:1", Role: "leader", ShardIDs: []int{0}}}},
			wantErr: true,
		},
		{
			name:    "no nodes",
			cfg:     CoordinatorConfig{NumShards: 1},
			wantErr: true,
		},
		{
			name:    "empty address",
			cfg:     CoordinatorConfig{NumShards: 1, Nodes: []NodeConfig{{Address: "", Role: "leader", ShardIDs: []int{0}}}},
			wantErr: true,
		},
		{
			name:    "invalid role",
			cfg:     CoordinatorConfig{NumShards: 1, Nodes: []NodeConfig{{Address: "a:1", Role: "primary", ShardIDs: []int{0}}}},
			wantErr: true,
		},
		{
			name:    "shard out of range",
			cfg:     CoordinatorConfig{NumShards: 1, Nodes: []NodeConfig{{Address: "a:1", Role: "leader", ShardIDs: []int{5}}}},
			wantErr: true,
		},
		{
			name:    "shard without leader",
			cfg:     CoordinatorConfig{NumShards: 2, Nodes: []NodeConfig{{Address: "a:1", Role: "leader", ShardIDs: []int{0}}, {Address: "b:1", Role: "follower", ShardIDs: []int{1}}}},
			wantErr: true,
		},
		{
			name: "valid config",
			cfg: CoordinatorConfig{
				NumShards: 2,
				Nodes: []NodeConfig{
					{Address: "a:1", Role: "leader", ShardIDs: []int{0, 1}},
					{Address: "b:1", Role: "follower", ShardIDs: []int{0, 1}},
				},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestConfigSaveCreatesDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "subdir", "coordinator.yaml")

	cfg := &CoordinatorConfig{
		NumShards: 1,
		Nodes: []NodeConfig{
			{Address: "a:1", Role: "leader", ShardIDs: []int{0}},
		},
	}

	if err := SaveCoordinatorConfig(path, cfg); err != nil {
		t.Fatalf("save: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not created: %v", err)
	}
}

func TestBuildTopology(t *testing.T) {
	cfg := &CoordinatorConfig{
		NumShards: 2,
		ShardKeys: make(map[string]string),
		Nodes: []NodeConfig{
			{Address: "leader1:50051", Role: "leader", ShardIDs: []int{0}},
			{Address: "leader2:50052", Role: "leader", ShardIDs: []int{1}},
			{Address: "follower1:50053", Role: "follower", ShardIDs: []int{0, 1}},
		},
	}

	c := &Coordinator{
		config:          cfg,
		numShards:       cfg.NumShards,
		tableKeys:       make(map[string]string),
		shardLeaders:    make(map[int]string),
		shardReplicas:   make(map[int][]string),
		replicaCounters: make(map[int]*atomic.Uint64),
	}
	c.buildTopology()

	// Check leaders
	if c.shardLeaders[0] != "leader1:50051" {
		t.Errorf("shard 0 leader = %q, want 'leader1:50051'", c.shardLeaders[0])
	}
	if c.shardLeaders[1] != "leader2:50052" {
		t.Errorf("shard 1 leader = %q, want 'leader2:50052'", c.shardLeaders[1])
	}

	// Check replicas — shard 0 should have leader + follower
	if len(c.shardReplicas[0]) != 2 {
		t.Errorf("shard 0 replicas = %d, want 2", len(c.shardReplicas[0]))
	}
	if len(c.shardReplicas[1]) != 2 {
		t.Errorf("shard 1 replicas = %d, want 2", len(c.shardReplicas[1]))
	}
}

func TestRoundRobin(t *testing.T) {
	cfg := &CoordinatorConfig{
		NumShards: 1,
		ShardKeys: make(map[string]string),
		Nodes: []NodeConfig{
			{Address: "a:1", Role: "leader", ShardIDs: []int{0}},
			{Address: "b:1", Role: "follower", ShardIDs: []int{0}},
			{Address: "c:1", Role: "follower", ShardIDs: []int{0}},
		},
	}

	c := &Coordinator{
		config:          cfg,
		numShards:       1,
		tableKeys:       make(map[string]string),
		shardLeaders:    make(map[int]string),
		shardReplicas:   make(map[int][]string),
		replicaCounters: make(map[int]*atomic.Uint64),
	}
	c.buildTopology()

	// Call nextReplica 6 times — should cycle through all 3 replicas twice
	expected := []string{"a:1", "b:1", "c:1", "a:1", "b:1", "c:1"}
	for i, want := range expected {
		got := c.nextReplica(0)
		if got != want {
			t.Errorf("call %d: nextReplica(0) = %q, want %q", i, got, want)
		}
	}
}

func TestParseTableNames(t *testing.T) {
	output := `Tables:
  users (table)
  my_view (view)
  orders (table)`

	tables := parseTableNames(output)
	if len(tables) != 2 {
		t.Fatalf("len = %d, want 2", len(tables))
	}
	if tables[0] != "users" {
		t.Errorf("tables[0] = %q, want 'users'", tables[0])
	}
	if tables[1] != "orders" {
		t.Errorf("tables[1] = %q, want 'orders'", tables[1])
	}
}

func TestParsePKFromDescribe(t *testing.T) {
	output := `Table 'users':
  id INT PRIMARY KEY
  name TEXT NOT NULL
  email TEXT`

	pk := parsePKFromDescribe(output)
	if pk != "id" {
		t.Errorf("pk = %q, want 'id'", pk)
	}
}

func TestParsePKFromDescribeNoPK(t *testing.T) {
	output := `Table 'logs':
  ts TIMESTAMP
  msg TEXT`

	pk := parsePKFromDescribe(output)
	if pk != "" {
		t.Errorf("pk = %q, want empty", pk)
	}
}
