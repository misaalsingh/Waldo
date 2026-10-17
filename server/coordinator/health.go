package coordinator

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/vecdb/vecdb/proto"
)

const (
	defaultPollInterval = 5 * time.Second
	pollTimeout         = 3 * time.Second
)

// NodeHealthState holds the coordinator's view of a single node's health.
type NodeHealthState struct {
	NodeID         string
	Address        string
	Role           string
	Status         string // "healthy", "lagging", "dead"
	ShardIDs       []int
	ShardSequences map[int]uint64
	LastSeen       time.Time
}

// HealthMonitor polls shard leaders for cluster health and maintains
// a coordinator-level view of which nodes are healthy.
type HealthMonitor struct {
	mu           sync.RWMutex
	nodes        map[string]*NodeHealthState // keyed by address
	pool         *Pool
	config       *CoordinatorConfig
	shardLeaders map[int]string // shardID -> leader address
	pollInterval time.Duration
}

// NewHealthMonitor creates a HealthMonitor.
func NewHealthMonitor(pool *Pool, config *CoordinatorConfig, shardLeaders map[int]string) *HealthMonitor {
	return &HealthMonitor{
		nodes:        make(map[string]*NodeHealthState),
		pool:         pool,
		config:       config,
		shardLeaders: shardLeaders,
		pollInterval: defaultPollInterval,
	}
}

// Start launches the background polling goroutine.
func (hm *HealthMonitor) Start(ctx context.Context) {
	go hm.pollLoop(ctx)
}

func (hm *HealthMonitor) pollLoop(ctx context.Context) {
	// Do an initial poll immediately
	hm.poll(ctx)

	ticker := time.NewTicker(hm.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hm.poll(ctx)
		}
	}
}

func (hm *HealthMonitor) poll(ctx context.Context) {
	// Deduplicate leader addresses
	polled := make(map[string]bool)
	merged := make(map[string]*NodeHealthState)

	for _, leaderAddr := range hm.shardLeaders {
		if polled[leaderAddr] {
			continue
		}
		polled[leaderAddr] = true

		client := hm.pool.ReplicationClient(leaderAddr)
		if client == nil {
			continue
		}

		pollCtx, cancel := context.WithTimeout(ctx, pollTimeout)
		resp, err := client.GetClusterHealth(pollCtx, &proto.ClusterHealthRequest{})
		cancel()

		if err != nil {
			fmt.Printf("health: poll %s error: %v\n", leaderAddr, err)
			continue
		}

		for _, node := range resp.Nodes {
			shardIDs := make([]int, 0, len(node.ShardIds))
			for _, sid := range node.ShardIds {
				shardIDs = append(shardIDs, int(sid))
			}
			shardSeqs := make(map[int]uint64, len(node.ShardSequences))
			for sid, seq := range node.ShardSequences {
				shardSeqs[int(sid)] = seq
			}

			addr := node.Address
			if addr == "" {
				// Leader reports itself with empty address — fill from config
				addr = leaderAddr
			}

			merged[addr] = &NodeHealthState{
				NodeID:         node.NodeId,
				Address:        addr,
				Role:           node.Role,
				Status:         node.Status,
				ShardIDs:       shardIDs,
				ShardSequences: shardSeqs,
				LastSeen:       time.Now(),
			}
		}
	}

	if len(merged) > 0 {
		hm.mu.Lock()
		hm.nodes = merged
		hm.mu.Unlock()
	}
}

// GetHealthyReplicas returns addresses of healthy (non-dead) nodes for a shard.
func (hm *HealthMonitor) GetHealthyReplicas(shardID int) []string {
	hm.mu.RLock()
	defer hm.mu.RUnlock()

	var healthy []string
	for _, node := range hm.nodes {
		if node.Status == "dead" {
			continue
		}
		for _, sid := range node.ShardIDs {
			if sid == shardID {
				healthy = append(healthy, node.Address)
				break
			}
		}
	}
	return healthy
}

// GetAllNodeHealth returns the current health state for all tracked nodes.
func (hm *HealthMonitor) GetAllNodeHealth() []NodeHealthState {
	hm.mu.RLock()
	defer hm.mu.RUnlock()

	result := make([]NodeHealthState, 0, len(hm.nodes))
	for _, node := range hm.nodes {
		result = append(result, *node)
	}
	return result
}

// HasData returns true if the monitor has received at least one poll response.
func (hm *HealthMonitor) HasData() bool {
	hm.mu.RLock()
	defer hm.mu.RUnlock()
	return len(hm.nodes) > 0
}
