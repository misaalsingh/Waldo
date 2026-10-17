package sharding

import "github.com/vecdb/vecdb/server/engine"

// Executor is the interface that both *engine.Engine and *ShardedEngine implement.
// This lets the gRPC server work with either a single engine or a sharded cluster.
type Executor interface {
	Execute(sql string) (string, bool)
	IsInTransaction() bool
	BufferWAL(sql string)
	AppendWAL(sql string) error
	AppendWALRaw(line string) error // write pre-formatted WAL line (for replication)
	Close()

	// Snapshot support
	SetSnapshotInterval(n int64)
	IncrementMutations() bool
	SnapshotAndCompact() (engine.SnapshotInfo, error)

	// View tracking
	TrackViewDDL(name, sql string)
	RemoveViewDDL(name string)
}
