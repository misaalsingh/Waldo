package sharding

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vecdb/vecdb/server/engine"
	"github.com/vecdb/vecdb/server/router"
)

// ShardedEngine wraps N engine.Engine instances and routes queries across them
// using FNV-1a hash routing on shard key values.
type ShardedEngine struct {
	shards    []*engine.Engine
	config    *ClusterConfig
	numShards int

	// Schema tracking: table → shard key column (learned from CREATE TABLE or config overrides)
	mu        sync.RWMutex
	tableKeys map[string]string // table → shard key column
}

// NewShardedEngine creates a ShardedEngine with N local engine instances.
// Each shard gets its own WAL and snapshot directory under dataDir/shard<i>/.
func NewShardedEngine(cfg *ClusterConfig, dataDir string) (*ShardedEngine, error) {
	se := &ShardedEngine{
		shards:    make([]*engine.Engine, cfg.NumShards),
		config:    cfg,
		numShards: cfg.NumShards,
		tableKeys: make(map[string]string),
	}

	for i := 0; i < cfg.NumShards; i++ {
		shardDir := filepath.Join(dataDir, fmt.Sprintf("shard%d", i))
		if err := os.MkdirAll(shardDir, 0700); err != nil {
			// Clean up already-created shards
			for j := 0; j < i; j++ {
				se.shards[j].Close()
			}
			return nil, fmt.Errorf("create shard %d dir: %w", i, err)
		}

		walPath := filepath.Join(shardDir, "wal.log")
		eng, err := engine.NewWithWAL(walPath)
		if err != nil {
			for j := 0; j < i; j++ {
				se.shards[j].Close()
			}
			return nil, fmt.Errorf("init shard %d: %w", i, err)
		}
		se.shards[i] = eng
	}

	// Learn table PKs from shard 0 (schema is identical across shards)
	se.learnExistingTables()

	return se, nil
}

// learnExistingTables queries shard 0 for existing tables and learns their PK columns.
func (se *ShardedEngine) learnExistingTables() {
	result, isError := se.shards[0].Execute("SHOW TABLES;")
	if isError {
		return
	}

	// Parse table names from SHOW TABLES output
	tables := parseTableNames(result)
	for _, table := range tables {
		// Skip if there's already a config override
		if _, ok := se.config.ShardKeys[table]; ok {
			continue
		}
		pk := se.learnPKFromDescribe(table)
		if pk != "" {
			se.tableKeys[table] = pk
		}
	}
}

// parseTableNames extracts table names from SHOW TABLES output.
// Format:
//
//	Tables:
//	  name1 (table)
//	  name2 (view)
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

// learnPKFromDescribe queries DESCRIBE on shard 0 to find the PRIMARY KEY column.
func (se *ShardedEngine) learnPKFromDescribe(table string) string {
	result, isError := se.shards[0].Execute(fmt.Sprintf("DESCRIBE %s;", table))
	if isError {
		return ""
	}
	return parsePKFromDescribe(result)
}

// parsePKFromDescribe extracts the PRIMARY KEY column name from DESCRIBE output.
// Format:
//
//	Table 'name':
//	  id INT PRIMARY KEY
//	  name TEXT NOT NULL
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

// shardKeyFor returns the shard key column for a table.
// Checks config overrides first, then learned PKs.
func (se *ShardedEngine) shardKeyFor(table string) string {
	// Config overrides take priority
	if col, ok := se.config.ShardKeys[table]; ok {
		return col
	}
	se.mu.RLock()
	defer se.mu.RUnlock()
	return se.tableKeys[table]
}

// Execute routes a SQL statement to the appropriate shard(s) and returns the result.
func (se *ShardedEngine) Execute(sql string) (string, bool) {
	meta, err := router.Extract(sql)
	if err != nil {
		// Fallback: if we can't parse it, try shard 0
		return se.shards[0].Execute(sql)
	}

	switch meta.Op {
	case router.CONTROL:
		// Transactions not supported in sharded mode
		return "Error: transactions not supported in sharded mode", true

	case router.DDL:
		return se.executeDDL(sql, meta)

	case router.WRITE:
		return se.executeWrite(sql, meta)

	case router.READ:
		return se.executeRead(sql, meta)

	default:
		return se.shards[0].Execute(sql)
	}
}

// executeDDL broadcasts DDL statements to all shards.
func (se *ShardedEngine) executeDDL(sql string, meta router.QueryMetadata) (string, bool) {
	// Broadcast to all shards — all must succeed
	var firstResult string
	for i, shard := range se.shards {
		result, isError := shard.Execute(sql)
		if i == 0 {
			firstResult = result
		}
		if isError {
			return fmt.Sprintf("Error: shard %d: %s", i, result), true
		}
	}

	// Learn PK from CREATE TABLE
	upper := strings.ToUpper(strings.TrimSpace(sql))
	if strings.HasPrefix(upper, "CREATE TABLE") && len(meta.Tables) > 0 {
		table := meta.Tables[0]
		// Only learn if no config override exists
		if _, hasOverride := se.config.ShardKeys[table]; !hasOverride {
			pk := se.learnPKFromDescribe(table)
			if pk != "" {
				se.mu.Lock()
				se.tableKeys[table] = pk
				se.mu.Unlock()
			}
		}
	}

	// Clean up tableKeys on DROP TABLE
	if strings.HasPrefix(upper, "DROP TABLE") && len(meta.Tables) > 0 {
		se.mu.Lock()
		delete(se.tableKeys, meta.Tables[0])
		se.mu.Unlock()
	}

	return firstResult, false
}

// executeWrite routes a write to a single shard based on the shard key.
func (se *ShardedEngine) executeWrite(sql string, meta router.QueryMetadata) (string, bool) {
	if len(meta.Tables) == 0 {
		return "Error: cannot determine target table for write", true
	}

	table := meta.Tables[0]
	shardKey := se.shardKeyFor(table)
	if shardKey == "" {
		return fmt.Sprintf("Error: no shard key known for table '%s' (table may not exist)", table), true
	}

	keyValue, found := meta.EqualityBindings[shardKey]
	if !found {
		return fmt.Sprintf("Error: write requires shard key '%s' in WHERE/VALUES for table '%s'", shardKey, table), true
	}

	idx := ShardFor(keyValue, se.numShards)
	return se.shards[idx].Execute(sql)
}

// executeRead routes a read to a single shard or scatter-gathers across all shards.
func (se *ShardedEngine) executeRead(sql string, meta router.QueryMetadata) (string, bool) {
	upper := strings.ToUpper(strings.TrimSpace(sql))

	// Metadata queries go to shard 0 (schema is identical)
	if strings.HasPrefix(upper, "SHOW") || strings.HasPrefix(upper, "DESCRIBE") {
		return se.shards[0].Execute(sql)
	}

	// INFORMATION_SCHEMA queries go to shard 0
	if strings.Contains(upper, "INFORMATION_SCHEMA") {
		return se.shards[0].Execute(sql)
	}

	// Try single-shard routing via shard key
	if len(meta.Tables) > 0 {
		table := meta.Tables[0]
		shardKey := se.shardKeyFor(table)
		if shardKey != "" {
			if keyValue, found := meta.EqualityBindings[shardKey]; found {
				idx := ShardFor(keyValue, se.numShards)
				return se.shards[idx].Execute(sql)
			}
		}
	}

	// Cross-shard JOIN detection: if scatter-gathering with multiple tables, reject
	if len(meta.Tables) > 1 {
		return "Error: cross-shard JOIN not supported. Filter both tables by the same shard key, or query a single shard.", true
	}

	// Scatter-gather: execute on all shards, merge results
	return se.scatterGather(sql, meta)
}

// scatterGather executes a query on all shards and merges the results.
func (se *ShardedEngine) scatterGather(sql string, meta router.QueryMetadata) (string, bool) {
	// AVG rewrite: replace AVG(col) with SUM(col), COUNT(col) for correct cross-shard aggregation
	avgRewrite := RewriteAVGQuery(sql, meta)
	execSQL := sql
	if avgRewrite != nil {
		execSQL = avgRewrite.RewrittenSQL
	}

	results := make([]string, se.numShards)
	errors := make([]bool, se.numShards)

	var wg sync.WaitGroup
	for i := range se.shards {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errors[idx] = se.shards[idx].Execute(execSQL)
		}(i)
	}
	wg.Wait()

	// Check for errors
	for i, isError := range errors {
		if isError {
			return fmt.Sprintf("Error: shard %d: %s", i, results[i]), true
		}
	}

	// If AVG was rewritten, use specialized merge
	if avgRewrite != nil {
		return MergeAVGResults(results, avgRewrite, meta), false
	}

	merged := MergeResultsWithMeta(results, meta)
	return merged, false
}

// IsInTransaction always returns false — transactions are not supported in sharded mode.
func (se *ShardedEngine) IsInTransaction() bool {
	return false
}

// BufferWAL is a no-op in sharded mode — WAL is managed per-shard internally.
func (se *ShardedEngine) BufferWAL(sql string) {}

// AppendWAL routes WAL append to the correct shard based on the query.
// In sharded mode, WAL is managed per-shard, so the Execute path handles WAL internally
// via each shard's engine. This method handles explicit WAL appends from the startup handler.
func (se *ShardedEngine) AppendWAL(sql string) error {
	meta, err := router.Extract(sql)
	if err != nil {
		return se.shards[0].AppendWAL(sql)
	}

	switch meta.Op {
	case router.DDL:
		// Broadcast to all shards
		for _, shard := range se.shards {
			if err := shard.AppendWAL(sql); err != nil {
				return err
			}
		}
		return nil

	case router.WRITE:
		if len(meta.Tables) > 0 {
			table := meta.Tables[0]
			shardKey := se.shardKeyFor(table)
			if shardKey != "" {
				if keyValue, found := meta.EqualityBindings[shardKey]; found {
					idx := ShardFor(keyValue, se.numShards)
					return se.shards[idx].AppendWAL(sql)
				}
			}
		}
		// Can't determine shard — append to all as fallback
		for _, shard := range se.shards {
			if err := shard.AppendWAL(sql); err != nil {
				return err
			}
		}
		return nil

	default:
		return nil
	}
}

// AppendWALRaw writes a pre-formatted WAL line to the appropriate shard.
// The line is routed by parsing its SQL portion.
func (se *ShardedEngine) AppendWALRaw(line string) error {
	// Extract the SQL from the sequenced line for routing
	sql := line
	if idx := strings.IndexByte(line, ' '); idx > 0 {
		// Try to parse as sequenced: "<seq> <sql>"
		prefix := line[:idx]
		isSeq := true
		for _, c := range prefix {
			if c < '0' || c > '9' {
				isSeq = false
				break
			}
		}
		if isSeq {
			sql = line[idx+1:]
		}
	}

	meta, err := router.Extract(sql)
	if err != nil {
		return se.shards[0].AppendWALRaw(line)
	}

	switch meta.Op {
	case router.DDL:
		for _, shard := range se.shards {
			if err := shard.AppendWALRaw(line); err != nil {
				return err
			}
		}
		return nil

	case router.WRITE:
		if len(meta.Tables) > 0 {
			table := meta.Tables[0]
			shardKey := se.shardKeyFor(table)
			if shardKey != "" {
				if keyValue, found := meta.EqualityBindings[shardKey]; found {
					idx := ShardFor(keyValue, se.numShards)
					return se.shards[idx].AppendWALRaw(line)
				}
			}
		}
		// Can't determine shard — append to all
		for _, shard := range se.shards {
			if err := shard.AppendWALRaw(line); err != nil {
				return err
			}
		}
		return nil

	default:
		return nil
	}
}

// ShardAppendWALRaw writes a pre-formatted WAL line directly to a specific shard.
func (se *ShardedEngine) ShardAppendWALRaw(shardID int, line string) error {
	if shardID < 0 || shardID >= len(se.shards) {
		return fmt.Errorf("shard %d out of range", shardID)
	}
	return se.shards[shardID].AppendWALRaw(line)
}

// ShardWALPaths returns a map of shard index → WAL file path.
func (se *ShardedEngine) ShardWALPaths() map[int]string {
	paths := make(map[int]string, se.numShards)
	for i, shard := range se.shards {
		paths[i] = shard.WALPath()
	}
	return paths
}

// ShardLastSequence returns the last WAL sequence number for a shard.
func (se *ShardedEngine) ShardLastSequence(shardID int) uint64 {
	if shardID < 0 || shardID >= len(se.shards) {
		return 0
	}
	return se.shards[shardID].LastSequence()
}

// Close shuts down all shard engines.
func (se *ShardedEngine) Close() {
	for _, shard := range se.shards {
		shard.Close()
	}
}

// SetSnapshotInterval sets the auto-snapshot interval on all shards.
func (se *ShardedEngine) SetSnapshotInterval(n int64) {
	for _, shard := range se.shards {
		shard.SetSnapshotInterval(n)
	}
}

// IncrementMutations increments the mutation counter on all shards.
// Returns true if any shard triggered an auto-snapshot.
func (se *ShardedEngine) IncrementMutations() bool {
	triggered := false
	for _, shard := range se.shards {
		if shard.IncrementMutations() {
			triggered = true
		}
	}
	return triggered
}

// SnapshotAndCompact creates snapshots and compacts WAL on all shards.
func (se *ShardedEngine) SnapshotAndCompact() (engine.SnapshotInfo, error) {
	var combined engine.SnapshotInfo
	for i, shard := range se.shards {
		info, err := shard.SnapshotAndCompact()
		if err != nil {
			return combined, fmt.Errorf("shard %d snapshot: %w", i, err)
		}
		if i == 0 {
			combined.Path = info.Path
			combined.Timestamp = info.Timestamp
		}
		combined.TableCount += info.TableCount
		combined.RowCount += info.RowCount
	}
	return combined, nil
}

// TrackViewDDL tracks a view DDL on all shards.
func (se *ShardedEngine) TrackViewDDL(name, sql string) {
	for _, shard := range se.shards {
		shard.TrackViewDDL(name, sql)
	}
}

// RemoveViewDDL removes a tracked view DDL from all shards.
func (se *ShardedEngine) RemoveViewDDL(name string) {
	for _, shard := range se.shards {
		shard.RemoveViewDDL(name)
	}
}

// NumShards returns the number of shards.
func (se *ShardedEngine) NumShards() int {
	return se.numShards
}
