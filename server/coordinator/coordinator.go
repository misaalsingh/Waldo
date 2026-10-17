package coordinator

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/router"
	"github.com/vecdb/vecdb/server/sharding"
)

// Coordinator implements proto.VecDBServer by routing queries to remote shard nodes.
// It acts as a stateless gRPC proxy — clients connect to it and don't need to know
// about shards, leaders, or followers.
type Coordinator struct {
	proto.UnimplementedVecDBServer

	pool      *Pool
	config    *CoordinatorConfig
	numShards int

	mu        sync.RWMutex
	tableKeys map[string]string // table -> shard key column (learned from leaders)

	// Per-shard routing targets built from config
	shardLeaders    map[int]string     // shardID -> leader address
	shardReplicas   map[int][]string   // shardID -> all replica addresses (leader + followers)
	replicaCounters map[int]*atomic.Uint64 // shardID -> round-robin counter

	health *HealthMonitor // background health monitor
}

// NewCoordinator creates a Coordinator from config. It connects to all nodes
// and learns the schema from shard 0's leader.
func NewCoordinator(cfg *CoordinatorConfig) (*Coordinator, error) {
	pool, err := NewPool(cfg.Nodes)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}

	c := &Coordinator{
		pool:            pool,
		config:          cfg,
		numShards:       cfg.NumShards,
		tableKeys:       make(map[string]string),
		shardLeaders:    make(map[int]string),
		shardReplicas:   make(map[int][]string),
		replicaCounters: make(map[int]*atomic.Uint64),
	}

	c.buildTopology()

	// Apply config shard key overrides
	for table, col := range cfg.ShardKeys {
		c.tableKeys[table] = col
	}

	// Learn existing table schemas from shard 0 leader
	c.learnSchema()

	// Start health monitor
	c.health = NewHealthMonitor(pool, cfg, c.shardLeaders)
	c.health.Start(context.Background())

	return c, nil
}

// buildTopology populates shardLeaders and shardReplicas from the node config.
func (c *Coordinator) buildTopology() {
	for _, node := range c.config.Nodes {
		for _, sid := range node.ShardIDs {
			if node.Role == "leader" {
				c.shardLeaders[sid] = node.Address
			}
			c.shardReplicas[sid] = append(c.shardReplicas[sid], node.Address)
		}
	}

	// Initialize round-robin counters
	for sid := range c.shardReplicas {
		c.replicaCounters[sid] = &atomic.Uint64{}
	}
}

// learnSchema queries shard 0's leader for existing tables and their PK columns.
func (c *Coordinator) learnSchema() {
	leader, ok := c.shardLeaders[0]
	if !ok {
		return
	}
	client := c.pool.Client(leader)
	if client == nil {
		return
	}

	// Get table list
	resp, err := client.Execute(context.Background(), &proto.QueryRequest{Sql: "SHOW TABLES;"})
	if err != nil || resp.IsError {
		return
	}

	tables := parseTableNames(resp.Result)
	for _, table := range tables {
		// Skip if config override exists
		if _, ok := c.config.ShardKeys[table]; ok {
			continue
		}

		descResp, err := client.Execute(context.Background(), &proto.QueryRequest{
			Sql: fmt.Sprintf("DESCRIBE %s;", table),
		})
		if err != nil || descResp.IsError {
			continue
		}

		pk := parsePKFromDescribe(descResp.Result)
		if pk != "" {
			c.tableKeys[table] = pk
		}
	}
}

// Execute handles a client query by routing it to the appropriate shard node(s).
func (c *Coordinator) Execute(ctx context.Context, req *proto.QueryRequest) (*proto.QueryResponse, error) {
	sql := req.Sql
	upper := strings.TrimRight(strings.ToUpper(strings.TrimSpace(sql)), ";")

	// Metadata queries -> shard 0 replica
	if strings.HasPrefix(upper, "SHOW") || strings.HasPrefix(upper, "DESCRIBE") ||
		strings.Contains(upper, "INFORMATION_SCHEMA") {
		return c.forwardToReplica(ctx, 0, sql)
	}

	meta, err := router.Extract(sql)
	if err != nil {
		// Fallback: route to shard 0 replica
		return c.forwardToReplica(ctx, 0, sql)
	}

	switch meta.Op {
	case router.CONTROL:
		return &proto.QueryResponse{
			Result:  "Error: transactions not supported in distributed mode",
			IsError: true,
		}, nil

	case router.DDL:
		return c.executeDDL(ctx, sql, meta)

	case router.WRITE:
		return c.executeWrite(ctx, sql, meta)

	case router.READ:
		return c.executeRead(ctx, sql, meta)

	default:
		return c.forwardToReplica(ctx, 0, sql)
	}
}

// executeDDL broadcasts a DDL statement to all shard leaders.
func (c *Coordinator) executeDDL(ctx context.Context, sql string, meta router.QueryMetadata) (*proto.QueryResponse, error) {
	// Send to all shard leaders sequentially — all must succeed
	var firstResp *proto.QueryResponse
	for sid := 0; sid < c.numShards; sid++ {
		leader, ok := c.shardLeaders[sid]
		if !ok {
			return &proto.QueryResponse{
				Result:  fmt.Sprintf("Error: no leader for shard %d", sid),
				IsError: true,
			}, nil
		}

		client := c.pool.Client(leader)
		if client == nil {
			return &proto.QueryResponse{
				Result:  fmt.Sprintf("Error: no connection to leader %s for shard %d", leader, sid),
				IsError: true,
			}, nil
		}

		resp, err := client.Execute(ctx, &proto.QueryRequest{Sql: sql})
		if err != nil {
			return &proto.QueryResponse{
				Result:  fmt.Sprintf("Error: shard %d leader %s: %v", sid, leader, err),
				IsError: true,
			}, nil
		}
		if resp.IsError {
			return &proto.QueryResponse{
				Result:  fmt.Sprintf("Error: shard %d: %s", sid, resp.Result),
				IsError: true,
			}, nil
		}

		if sid == 0 {
			firstResp = resp
		}
	}

	// Learn PK from CREATE TABLE
	upperSQL := strings.ToUpper(strings.TrimSpace(sql))
	if strings.HasPrefix(upperSQL, "CREATE TABLE") && len(meta.Tables) > 0 {
		table := meta.Tables[0]
		if _, hasOverride := c.config.ShardKeys[table]; !hasOverride {
			// Query shard 0 leader to learn PK
			leader := c.shardLeaders[0]
			client := c.pool.Client(leader)
			if client != nil {
				descResp, err := client.Execute(ctx, &proto.QueryRequest{
					Sql: fmt.Sprintf("DESCRIBE %s;", table),
				})
				if err == nil && !descResp.IsError {
					pk := parsePKFromDescribe(descResp.Result)
					if pk != "" {
						c.mu.Lock()
						c.tableKeys[table] = pk
						c.mu.Unlock()
					}
				}
			}
		}
	}

	// Clean up tableKeys on DROP TABLE
	if strings.HasPrefix(upperSQL, "DROP TABLE") && len(meta.Tables) > 0 {
		c.mu.Lock()
		delete(c.tableKeys, meta.Tables[0])
		c.mu.Unlock()
	}

	return firstResp, nil
}

// executeWrite routes a write to the correct shard's leader.
func (c *Coordinator) executeWrite(ctx context.Context, sql string, meta router.QueryMetadata) (*proto.QueryResponse, error) {
	if len(meta.Tables) == 0 {
		return &proto.QueryResponse{
			Result:  "Error: cannot determine target table for write",
			IsError: true,
		}, nil
	}

	table := meta.Tables[0]
	shardKey := c.shardKeyFor(table)
	if shardKey == "" {
		return &proto.QueryResponse{
			Result:  fmt.Sprintf("Error: no shard key known for table '%s' (table may not exist)", table),
			IsError: true,
		}, nil
	}

	keyValue, found := meta.EqualityBindings[shardKey]
	if !found {
		return &proto.QueryResponse{
			Result:  fmt.Sprintf("Error: write requires shard key '%s' in WHERE/VALUES for table '%s'", shardKey, table),
			IsError: true,
		}, nil
	}

	idx := sharding.ShardFor(keyValue, c.numShards)
	return c.forwardToLeader(ctx, idx, sql)
}

// executeRead routes a read to a single shard or scatter-gathers across all shards.
func (c *Coordinator) executeRead(ctx context.Context, sql string, meta router.QueryMetadata) (*proto.QueryResponse, error) {
	// Try single-shard routing via shard key
	if len(meta.Tables) > 0 {
		table := meta.Tables[0]
		shardKey := c.shardKeyFor(table)
		if shardKey != "" {
			if keyValue, found := meta.EqualityBindings[shardKey]; found {
				idx := sharding.ShardFor(keyValue, c.numShards)
				return c.forwardToReplica(ctx, idx, sql)
			}
		}
	}

	// Cross-shard JOIN detection: if scatter-gathering with multiple tables, reject
	if len(meta.Tables) > 1 {
		return &proto.QueryResponse{
			Result:  "Error: cross-shard JOIN not supported. Filter both tables by the same shard key, or query a single shard.",
			IsError: true,
		}, nil
	}

	// Scatter-gather: query one replica per shard in parallel, merge results
	return c.scatterGather(ctx, sql, meta)
}

// scatterGather executes a query on one replica per shard and merges the results.
func (c *Coordinator) scatterGather(ctx context.Context, sql string, meta router.QueryMetadata) (*proto.QueryResponse, error) {
	// AVG rewrite: replace AVG(col) with SUM(col), COUNT(col) for correct cross-shard aggregation
	avgRewrite := sharding.RewriteAVGQuery(sql, meta)
	execSQL := sql
	if avgRewrite != nil {
		execSQL = avgRewrite.RewrittenSQL
	}

	results := make([]string, c.numShards)
	errors := make([]error, c.numShards)
	isErrors := make([]bool, c.numShards)

	var wg sync.WaitGroup
	for sid := 0; sid < c.numShards; sid++ {
		wg.Add(1)
		go func(shardID int) {
			defer wg.Done()
			addr := c.nextReplica(shardID)
			client := c.pool.Client(addr)
			if client == nil {
				errors[shardID] = fmt.Errorf("no connection to %s", addr)
				return
			}

			resp, err := client.Execute(ctx, &proto.QueryRequest{Sql: execSQL})
			if err != nil {
				errors[shardID] = err
				return
			}
			results[shardID] = resp.Result
			isErrors[shardID] = resp.IsError
		}(sid)
	}
	wg.Wait()

	// Check for errors
	for i := 0; i < c.numShards; i++ {
		if errors[i] != nil {
			return &proto.QueryResponse{
				Result:  fmt.Sprintf("Error: shard %d: %v", i, errors[i]),
				IsError: true,
			}, nil
		}
		if isErrors[i] {
			return &proto.QueryResponse{
				Result:  fmt.Sprintf("Error: shard %d: %s", i, results[i]),
				IsError: true,
			}, nil
		}
	}

	// If AVG was rewritten, use specialized merge
	if avgRewrite != nil {
		merged := sharding.MergeAVGResults(results, avgRewrite, meta)
		return &proto.QueryResponse{Result: merged}, nil
	}

	merged := sharding.MergeResultsWithMeta(results, meta)
	return &proto.QueryResponse{Result: merged}, nil
}

// forwardToLeader sends a query to the leader of the given shard.
func (c *Coordinator) forwardToLeader(ctx context.Context, shardID int, sql string) (*proto.QueryResponse, error) {
	leader, ok := c.shardLeaders[shardID]
	if !ok {
		return &proto.QueryResponse{
			Result:  fmt.Sprintf("Error: no leader for shard %d", shardID),
			IsError: true,
		}, nil
	}

	client := c.pool.Client(leader)
	if client == nil {
		return &proto.QueryResponse{
			Result:  fmt.Sprintf("Error: no connection to leader %s", leader),
			IsError: true,
		}, nil
	}

	return client.Execute(ctx, &proto.QueryRequest{Sql: sql})
}

// forwardToReplica sends a query to the next replica (round-robin) for the given shard.
func (c *Coordinator) forwardToReplica(ctx context.Context, shardID int, sql string) (*proto.QueryResponse, error) {
	addr := c.nextReplica(shardID)
	if addr == "" {
		return &proto.QueryResponse{
			Result:  fmt.Sprintf("Error: no replicas for shard %d", shardID),
			IsError: true,
		}, nil
	}

	client := c.pool.Client(addr)
	if client == nil {
		return &proto.QueryResponse{
			Result:  fmt.Sprintf("Error: no connection to %s", addr),
			IsError: true,
		}, nil
	}

	return client.Execute(ctx, &proto.QueryRequest{Sql: sql})
}

// nextReplica returns the next replica address for a shard using round-robin.
// Prefers health-aware routing when the health monitor has data; falls back to
// the static replica list otherwise.
func (c *Coordinator) nextReplica(shardID int) string {
	// Try health-aware routing first
	if c.health != nil && c.health.HasData() {
		healthy := c.health.GetHealthyReplicas(shardID)
		if len(healthy) > 0 {
			counter := c.replicaCounters[shardID]
			idx := counter.Add(1) - 1
			return healthy[idx%uint64(len(healthy))]
		}
	}

	// Fall back to static list
	replicas := c.shardReplicas[shardID]
	if len(replicas) == 0 {
		return ""
	}

	counter := c.replicaCounters[shardID]
	idx := counter.Add(1) - 1
	return replicas[idx%uint64(len(replicas))]
}

// shardKeyFor returns the shard key column for a table.
// Config overrides take priority over learned PKs.
func (c *Coordinator) shardKeyFor(table string) string {
	if col, ok := c.config.ShardKeys[table]; ok {
		return col
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.tableKeys[table]
}

// GetClusterHealth returns the combined health view from the monitor.
func (c *Coordinator) GetClusterHealth() []NodeHealthState {
	if c.health == nil {
		return nil
	}
	return c.health.GetAllNodeHealth()
}

// Close shuts down the coordinator and closes all connections.
func (c *Coordinator) Close() {
	c.pool.Close()
}

// parseTableNames extracts table names from SHOW TABLES output.
// Duplicated from sharding package (unexported there).
func parseTableNames(output string) []string {
	var tables []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, "(table)") {
			name := strings.TrimSpace(strings.TrimSuffix(line, "(table)"))
			tables = append(tables, name)
		}
	}
	return tables
}

// parsePKFromDescribe extracts the PRIMARY KEY column name from DESCRIBE output.
// Duplicated from sharding package (unexported there).
func parsePKFromDescribe(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Table ") {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.Contains(upper, "PRIMARY KEY") {
			parts := strings.Fields(line)
			if len(parts) >= 1 {
				return parts[0]
			}
		}
	}
	return ""
}
