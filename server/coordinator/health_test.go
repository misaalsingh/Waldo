package coordinator

import (
	"testing"
)

func TestGetHealthyReplicas(t *testing.T) {
	hm := &HealthMonitor{
		nodes: map[string]*NodeHealthState{
			"localhost:50051": {
				Address:  "localhost:50051",
				Role:     "leader",
				Status:   "healthy",
				ShardIDs: []int{0, 1},
			},
			"localhost:50052": {
				Address:  "localhost:50052",
				Role:     "follower",
				Status:   "healthy",
				ShardIDs: []int{0, 1},
			},
			"localhost:50053": {
				Address:  "localhost:50053",
				Role:     "follower",
				Status:   "lagging",
				ShardIDs: []int{0, 1},
			},
		},
	}

	healthy := hm.GetHealthyReplicas(0)
	if len(healthy) != 3 {
		t.Errorf("expected 3 healthy replicas (leader + follower + lagging), got %d", len(healthy))
	}
}

func TestDeadNodeExcludedFromRouting(t *testing.T) {
	hm := &HealthMonitor{
		nodes: map[string]*NodeHealthState{
			"localhost:50051": {
				Address:  "localhost:50051",
				Role:     "leader",
				Status:   "healthy",
				ShardIDs: []int{0},
			},
			"localhost:50052": {
				Address:  "localhost:50052",
				Role:     "follower",
				Status:   "dead",
				ShardIDs: []int{0},
			},
		},
	}

	healthy := hm.GetHealthyReplicas(0)
	if len(healthy) != 1 {
		t.Fatalf("expected 1 healthy replica, got %d", len(healthy))
	}
	if healthy[0] != "localhost:50051" {
		t.Errorf("expected leader address, got %s", healthy[0])
	}
}

func TestFallbackToStaticList(t *testing.T) {
	// Empty monitor (no data yet) should return nothing
	hm := &HealthMonitor{
		nodes: make(map[string]*NodeHealthState),
	}

	if hm.HasData() {
		t.Error("expected HasData() to be false for empty monitor")
	}

	healthy := hm.GetHealthyReplicas(0)
	if len(healthy) != 0 {
		t.Errorf("expected 0 replicas from empty monitor, got %d", len(healthy))
	}
}

func TestGetAllNodeHealth(t *testing.T) {
	hm := &HealthMonitor{
		nodes: map[string]*NodeHealthState{
			"localhost:50051": {
				Address: "localhost:50051",
				Role:    "leader",
				Status:  "healthy",
			},
			"localhost:50052": {
				Address: "localhost:50052",
				Role:    "follower",
				Status:  "dead",
			},
		},
	}

	all := hm.GetAllNodeHealth()
	if len(all) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(all))
	}
}

func TestShardFiltering(t *testing.T) {
	hm := &HealthMonitor{
		nodes: map[string]*NodeHealthState{
			"localhost:50051": {
				Address:  "localhost:50051",
				Status:   "healthy",
				ShardIDs: []int{0},
			},
			"localhost:50052": {
				Address:  "localhost:50052",
				Status:   "healthy",
				ShardIDs: []int{1},
			},
		},
	}

	// Shard 0 should only have node 50051
	healthy := hm.GetHealthyReplicas(0)
	if len(healthy) != 1 {
		t.Fatalf("expected 1 replica for shard 0, got %d", len(healthy))
	}
	if healthy[0] != "localhost:50051" {
		t.Errorf("expected localhost:50051, got %s", healthy[0])
	}

	// Shard 1 should only have node 50052
	healthy = hm.GetHealthyReplicas(1)
	if len(healthy) != 1 {
		t.Fatalf("expected 1 replica for shard 1, got %d", len(healthy))
	}
	if healthy[0] != "localhost:50052" {
		t.Errorf("expected localhost:50052, got %s", healthy[0])
	}
}
