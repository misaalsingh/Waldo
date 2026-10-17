package replication

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/sharding"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const reconnectDelay = 2 * time.Second

const heartbeatInterval = 2 * time.Second

// Follower connects to a leader and replicates WAL entries for each shard.
type Follower struct {
	leaderAddr string
	executor   sharding.Executor
	numShards  int
	lastSeqs   map[int]uint64 // per-shard last replayed sequence
	nodeID     string
	address    string // self-reported listen address

	mu     sync.Mutex
	cancel context.CancelFunc
}

// NewFollower creates a Follower that will stream from the given leader address.
// lastSeqs maps shard ID → last replayed sequence (from local WAL files).
// nodeID and address identify this follower in heartbeats to the leader.
func NewFollower(leaderAddr string, executor sharding.Executor, numShards int, lastSeqs map[int]uint64, nodeID, address string) *Follower {
	return &Follower{
		leaderAddr: leaderAddr,
		executor:   executor,
		numShards:  numShards,
		lastSeqs:   lastSeqs,
		nodeID:     nodeID,
		address:    address,
	}
}

// Start connects to the leader and begins streaming WAL entries for each shard.
// It launches one goroutine per shard. Call Stop() to shut down.
func (f *Follower) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	f.cancel = cancel

	conn, err := grpc.NewClient(
		f.leaderAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		cancel()
		return fmt.Errorf("dial leader %s: %w", f.leaderAddr, err)
	}

	client := proto.NewReplicationClient(conn)

	for shardID := 0; shardID < f.numShards; shardID++ {
		lastSeq := f.lastSeqs[shardID]
		go f.streamShard(ctx, client, shardID, lastSeq)
	}

	// Start heartbeat sender
	go f.sendHeartbeats(ctx, client)

	fmt.Printf("replication: follower started, streaming from %s (%d shards)\n", f.leaderAddr, f.numShards)
	return nil
}

// Stop cancels all streaming goroutines.
func (f *Follower) Stop() {
	if f.cancel != nil {
		f.cancel()
	}
}

// streamShard runs a retry loop for a single shard, reconnecting on errors.
func (f *Follower) streamShard(ctx context.Context, client proto.ReplicationClient, shardID int, lastSeq uint64) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		newLastSeq, err := f.streamOnce(ctx, client, shardID, lastSeq)
		if err != nil {
			if ctx.Err() != nil {
				return // Context cancelled — clean shutdown
			}
			fmt.Printf("replication: shard %d stream error: %v (reconnecting in %s)\n", shardID, err, reconnectDelay)
		}
		if newLastSeq > lastSeq {
			lastSeq = newLastSeq
			// Update shared lastSeqs for heartbeat reporting
			f.mu.Lock()
			f.lastSeqs[shardID] = lastSeq
			f.mu.Unlock()
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(reconnectDelay):
		}
	}
}

// streamOnce opens a single StreamWAL connection and replays entries.
// Returns the last successfully replayed sequence number.
func (f *Follower) streamOnce(ctx context.Context, client proto.ReplicationClient, shardID int, lastSeq uint64) (uint64, error) {
	stream, err := client.StreamWAL(ctx, &proto.StreamWALRequest{
		FromSequence: lastSeq,
		ShardId:      int32(shardID),
	})
	if err != nil {
		return lastSeq, fmt.Errorf("open stream: %w", err)
	}

	for {
		entry, err := stream.Recv()
		if err == io.EOF {
			return lastSeq, fmt.Errorf("leader closed stream")
		}
		if err != nil {
			return lastSeq, err
		}

		// Skip entries we've already seen (defensive)
		if entry.Sequence <= lastSeq {
			continue
		}

		// Execute the SQL locally
		result, isError := f.executor.Execute(entry.Sql)
		if isError {
			fmt.Printf("replication: shard %d seq %d replay error: %s\n  sql: %s\n", shardID, entry.Sequence, result, entry.Sql)
			// Continue despite error — the leader's state is authoritative
		}

		// Write the sequenced line to local WAL
		formattedLine := FormatWALLine(entry.Sequence, entry.Sql)
		if err := f.executor.AppendWALRaw(formattedLine); err != nil {
			fmt.Printf("replication: shard %d seq %d WAL write error: %v\n", shardID, entry.Sequence, err)
		}

		lastSeq = entry.Sequence
	}
}

// LastSequences returns a copy of the per-shard last replayed sequences.
func (f *Follower) LastSequences() map[int]uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := make(map[int]uint64, len(f.lastSeqs))
	for k, v := range f.lastSeqs {
		cp[k] = v
	}
	return cp
}

// sendHeartbeats periodically sends heartbeat RPCs to the leader.
func (f *Follower) sendHeartbeats(ctx context.Context, client proto.ReplicationClient) {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			seqs := f.LastSequences()
			protoSeqs := make(map[int32]uint64, len(seqs))
			for sid, seq := range seqs {
				protoSeqs[int32(sid)] = seq
			}

			_, err := client.Heartbeat(ctx, &proto.HeartbeatRequest{
				NodeId:         f.nodeID,
				Address:        f.address,
				ShardSequences: protoSeqs,
			})
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				fmt.Printf("replication: heartbeat error: %v\n", err)
			}
		}
	}
}
