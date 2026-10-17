package replication

import (
	"context"
	"sync"
	"time"
)

// NodeStatus represents the health state of a cluster node.
type NodeStatus string

const (
	StatusHealthy NodeStatus = "healthy"
	StatusLagging NodeStatus = "lagging"
	StatusDead    NodeStatus = "dead"
)

const (
	DefaultHeartbeatTimeout  = 10 * time.Second
	DefaultLaggingThreshold  = uint64(100)
	DefaultRefreshInterval   = 2 * time.Second
)

// TrackedNode holds the health state for a single follower node.
type TrackedNode struct {
	NodeID         string
	Address        string
	Status         NodeStatus
	ShardSequences map[int]uint64 // last reported per-shard sequence
	LastHeartbeat  time.Time
}

// HealthTracker tracks follower health based on periodic heartbeats.
type HealthTracker struct {
	mu               sync.RWMutex
	nodes            map[string]*TrackedNode // keyed by node ID
	heartbeatTimeout time.Duration
	laggingThreshold uint64
}

// NewHealthTracker creates a HealthTracker with default thresholds.
func NewHealthTracker() *HealthTracker {
	return &HealthTracker{
		nodes:            make(map[string]*TrackedNode),
		heartbeatTimeout: DefaultHeartbeatTimeout,
		laggingThreshold: DefaultLaggingThreshold,
	}
}

// RecordHeartbeat upserts a node's heartbeat data and recomputes its status.
func (ht *HealthTracker) RecordHeartbeat(nodeID, address string, shardSeqs map[int]uint64) {
	ht.mu.Lock()
	defer ht.mu.Unlock()

	node, exists := ht.nodes[nodeID]
	if !exists {
		node = &TrackedNode{
			NodeID:         nodeID,
			Address:        address,
			ShardSequences: make(map[int]uint64),
		}
		ht.nodes[nodeID] = node
	}

	node.Address = address
	node.LastHeartbeat = time.Now()
	for sid, seq := range shardSeqs {
		node.ShardSequences[sid] = seq
	}

	// Status is recomputed in RefreshAll or GetHealthSnapshot.
	// For immediate accuracy after a heartbeat, mark healthy tentatively.
	node.Status = StatusHealthy
}

// ComputeStatus determines a node's status based on heartbeat freshness and lag.
func (ht *HealthTracker) ComputeStatus(node *TrackedNode, leaderSeqs map[int]uint64) NodeStatus {
	if time.Since(node.LastHeartbeat) > ht.heartbeatTimeout {
		return StatusDead
	}

	for sid, leaderSeq := range leaderSeqs {
		followerSeq, ok := node.ShardSequences[sid]
		if !ok {
			followerSeq = 0
		}
		if leaderSeq > followerSeq && leaderSeq-followerSeq > ht.laggingThreshold {
			return StatusLagging
		}
	}

	return StatusHealthy
}

// GetHealthSnapshot returns a copy of all tracked nodes with updated status.
func (ht *HealthTracker) GetHealthSnapshot(leaderSeqs map[int]uint64) []TrackedNode {
	ht.mu.RLock()
	defer ht.mu.RUnlock()

	result := make([]TrackedNode, 0, len(ht.nodes))
	for _, node := range ht.nodes {
		snap := TrackedNode{
			NodeID:         node.NodeID,
			Address:        node.Address,
			Status:         ht.ComputeStatus(node, leaderSeqs),
			ShardSequences: make(map[int]uint64, len(node.ShardSequences)),
			LastHeartbeat:  node.LastHeartbeat,
		}
		for sid, seq := range node.ShardSequences {
			snap.ShardSequences[sid] = seq
		}
		result = append(result, snap)
	}
	return result
}

// RefreshAll recomputes status for all tracked nodes.
// Called periodically to catch nodes that have stopped heartbeating.
func (ht *HealthTracker) RefreshAll(leaderSeqs map[int]uint64) {
	ht.mu.Lock()
	defer ht.mu.Unlock()

	for _, node := range ht.nodes {
		node.Status = ht.ComputeStatus(node, leaderSeqs)
	}
}

// RefreshLoop periodically recomputes node status. Runs until ctx is cancelled.
// leaderSeqsFn provides current leader sequences on each tick.
func (ht *HealthTracker) RefreshLoop(ctx context.Context, interval time.Duration, leaderSeqsFn func() map[int]uint64) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			seqs := leaderSeqsFn()
			ht.RefreshAll(seqs)
		}
	}
}

// NodeCount returns the number of tracked nodes.
func (ht *HealthTracker) NodeCount() int {
	ht.mu.RLock()
	defer ht.mu.RUnlock()
	return len(ht.nodes)
}

// SetHeartbeatTimeout overrides the default timeout (for testing).
func (ht *HealthTracker) SetHeartbeatTimeout(d time.Duration) {
	ht.mu.Lock()
	defer ht.mu.Unlock()
	ht.heartbeatTimeout = d
}

// SetLaggingThreshold overrides the default lag threshold (for testing).
func (ht *HealthTracker) SetLaggingThreshold(threshold uint64) {
	ht.mu.Lock()
	defer ht.mu.Unlock()
	ht.laggingThreshold = threshold
}

