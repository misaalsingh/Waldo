package replication

import (
	"testing"
	"time"
)

func TestRecordHeartbeat(t *testing.T) {
	ht := NewHealthTracker()

	if ht.NodeCount() != 0 {
		t.Fatalf("expected 0 nodes, got %d", ht.NodeCount())
	}

	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 10, 1: 20})

	if ht.NodeCount() != 1 {
		t.Fatalf("expected 1 node, got %d", ht.NodeCount())
	}

	snap := ht.GetHealthSnapshot(map[int]uint64{0: 10, 1: 20})
	if len(snap) != 1 {
		t.Fatalf("expected 1 node in snapshot, got %d", len(snap))
	}
	if snap[0].NodeID != "node-1" {
		t.Errorf("expected node-1, got %s", snap[0].NodeID)
	}
	if snap[0].Address != "localhost:50052" {
		t.Errorf("expected localhost:50052, got %s", snap[0].Address)
	}
	if snap[0].Status != StatusHealthy {
		t.Errorf("expected healthy, got %s", snap[0].Status)
	}
}

func TestNodeGoesDeadAfterTimeout(t *testing.T) {
	ht := NewHealthTracker()
	ht.SetHeartbeatTimeout(50 * time.Millisecond)

	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 10})

	// Immediately should be healthy
	snap := ht.GetHealthSnapshot(map[int]uint64{0: 10})
	if snap[0].Status != StatusHealthy {
		t.Errorf("expected healthy, got %s", snap[0].Status)
	}

	// Wait for timeout
	time.Sleep(100 * time.Millisecond)

	snap = ht.GetHealthSnapshot(map[int]uint64{0: 10})
	if snap[0].Status != StatusDead {
		t.Errorf("expected dead, got %s", snap[0].Status)
	}
}

func TestNodeLagging(t *testing.T) {
	ht := NewHealthTracker()
	ht.SetLaggingThreshold(50)

	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 10})

	// Leader is 51 ahead → lagging
	snap := ht.GetHealthSnapshot(map[int]uint64{0: 61})
	if snap[0].Status != StatusLagging {
		t.Errorf("expected lagging, got %s", snap[0].Status)
	}

	// Leader is exactly 50 ahead → healthy (threshold is "more than")
	snap = ht.GetHealthSnapshot(map[int]uint64{0: 60})
	if snap[0].Status != StatusHealthy {
		t.Errorf("expected healthy, got %s", snap[0].Status)
	}
}

func TestNodeRecovery(t *testing.T) {
	ht := NewHealthTracker()
	ht.SetHeartbeatTimeout(50 * time.Millisecond)

	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 10})

	// Wait for it to go dead
	time.Sleep(100 * time.Millisecond)
	snap := ht.GetHealthSnapshot(map[int]uint64{0: 10})
	if snap[0].Status != StatusDead {
		t.Fatalf("expected dead, got %s", snap[0].Status)
	}

	// New heartbeat brings it back
	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 10})
	snap = ht.GetHealthSnapshot(map[int]uint64{0: 10})
	if snap[0].Status != StatusHealthy {
		t.Errorf("expected healthy after recovery, got %s", snap[0].Status)
	}
}

func TestHealthSnapshotMultipleNodes(t *testing.T) {
	ht := NewHealthTracker()
	ht.SetHeartbeatTimeout(50 * time.Millisecond)
	ht.SetLaggingThreshold(50)

	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 100, 1: 100})
	ht.RecordHeartbeat("node-2", "localhost:50053", map[int]uint64{0: 40, 1: 100})

	leaderSeqs := map[int]uint64{0: 100, 1: 100}
	snap := ht.GetHealthSnapshot(leaderSeqs)

	if len(snap) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(snap))
	}

	statusByID := make(map[string]NodeStatus)
	for _, n := range snap {
		statusByID[n.NodeID] = n.Status
	}

	if statusByID["node-1"] != StatusHealthy {
		t.Errorf("node-1: expected healthy, got %s", statusByID["node-1"])
	}
	if statusByID["node-2"] != StatusLagging {
		t.Errorf("node-2: expected lagging (60 behind on shard 0), got %s", statusByID["node-2"])
	}

	// Wait for node-2 to die
	time.Sleep(100 * time.Millisecond)

	// Refresh node-1 so it stays alive
	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 100, 1: 100})

	snap = ht.GetHealthSnapshot(leaderSeqs)
	statusByID = make(map[string]NodeStatus)
	for _, n := range snap {
		statusByID[n.NodeID] = n.Status
	}

	if statusByID["node-1"] != StatusHealthy {
		t.Errorf("node-1: expected healthy, got %s", statusByID["node-1"])
	}
	// Dead takes priority over lagging
	if statusByID["node-2"] != StatusDead {
		t.Errorf("node-2: expected dead, got %s", statusByID["node-2"])
	}
}

func TestRefreshAllUpdatesStatus(t *testing.T) {
	ht := NewHealthTracker()
	ht.SetHeartbeatTimeout(50 * time.Millisecond)

	ht.RecordHeartbeat("node-1", "localhost:50052", map[int]uint64{0: 10})

	time.Sleep(100 * time.Millisecond)

	// RefreshAll should update the status internally
	ht.RefreshAll(map[int]uint64{0: 10})

	ht.mu.RLock()
	status := ht.nodes["node-1"].Status
	ht.mu.RUnlock()

	if status != StatusDead {
		t.Errorf("expected dead after RefreshAll, got %s", status)
	}
}
