package replication

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/router"
	"google.golang.org/grpc"
)

const followerChanBuffer = 1024

// shardFollowers tracks all follower channels for a single shard.
type shardFollowers struct {
	mu        sync.RWMutex
	channels  map[string]chan *proto.WALEntry
	nextID    int
}

func newShardFollowers() *shardFollowers {
	return &shardFollowers{
		channels: make(map[string]chan *proto.WALEntry),
	}
}

func (sf *shardFollowers) add() (string, chan *proto.WALEntry) {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	id := fmt.Sprintf("follower-%d", sf.nextID)
	sf.nextID++
	ch := make(chan *proto.WALEntry, followerChanBuffer)
	sf.channels[id] = ch
	return id, ch
}

func (sf *shardFollowers) remove(id string) {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	if ch, ok := sf.channels[id]; ok {
		close(ch)
		delete(sf.channels, id)
	}
}

func (sf *shardFollowers) broadcast(entry *proto.WALEntry) {
	sf.mu.RLock()
	defer sf.mu.RUnlock()
	for _, ch := range sf.channels {
		select {
		case ch <- entry:
		default:
			// Channel full — follower will detect gap and reconnect
		}
	}
}

func (sf *shardFollowers) count() int {
	sf.mu.RLock()
	defer sf.mu.RUnlock()
	return len(sf.channels)
}

// Leader implements the Replication gRPC service.
// It sequences WAL entries, broadcasts to connected followers,
// and serves historical catch-up from WAL files.
type Leader struct {
	proto.UnimplementedReplicationServer

	mu            sync.RWMutex
	walPaths      map[int]string          // shardID → WAL file path
	sequencers    map[int]*Sequencer      // shardID → sequencer
	shardFollowers map[int]*shardFollowers // shardID → per-shard follower channels
}

// NewLeader creates a new Leader instance.
func NewLeader() *Leader {
	return &Leader{
		walPaths:       make(map[int]string),
		sequencers:     make(map[int]*Sequencer),
		shardFollowers: make(map[int]*shardFollowers),
	}
}

// RegisterShard initializes a sequencer for a shard from its WAL file.
func (l *Leader) RegisterShard(shardID int, walPath string) {
	lastSeq := LastSequenceFromFile(walPath)
	l.walPaths[shardID] = walPath
	l.sequencers[shardID] = NewSequencer(lastSeq)
	l.shardFollowers[shardID] = newShardFollowers()
	fmt.Printf("replication: shard %d registered (last_seq=%d, wal=%s)\n", shardID, lastSeq, walPath)
}

// SequenceAndBroadcast assigns a sequence number to a SQL statement,
// broadcasts it to all connected followers for that shard, and returns the formatted WAL line.
func (l *Leader) SequenceAndBroadcast(shardID int, sql string) (formattedLine string, seq uint64, err error) {
	sequencer, ok := l.sequencers[shardID]
	if !ok {
		return "", 0, fmt.Errorf("no sequencer for shard %d", shardID)
	}

	seq = sequencer.Next()
	formattedLine = FormatWALLine(seq, sql)

	opType := "WRITE"
	table := ""
	meta, metaErr := router.Extract(sql)
	if metaErr == nil {
		opType = meta.Op.String()
		if len(meta.Tables) > 0 {
			table = meta.Tables[0]
		}
	}

	entry := &proto.WALEntry{
		Sequence:      seq,
		Sql:           sql,
		OpType:        opType,
		Table:         table,
		TimestampUnix: time.Now().UnixMilli(),
	}

	if sf, ok := l.shardFollowers[shardID]; ok {
		sf.broadcast(entry)
	}

	return formattedLine, seq, nil
}

// BroadcastToAllShards broadcasts a SQL entry to all shards (used for DDL).
func (l *Leader) BroadcastToAllShards(sql string) error {
	for shardID := range l.sequencers {
		if _, _, err := l.SequenceAndBroadcast(shardID, sql); err != nil {
			return err
		}
	}
	return nil
}

// StreamWAL implements the Replication.StreamWAL gRPC method.
// Sends historical entries from WAL (catch-up), then live-tails via broadcast channel.
func (l *Leader) StreamWAL(req *proto.StreamWALRequest, stream grpc.ServerStreamingServer[proto.WALEntry]) error {
	shardID := int(req.ShardId)
	fromSeq := req.FromSequence

	walPath, ok := l.walPaths[shardID]
	if !ok {
		return fmt.Errorf("unknown shard %d", shardID)
	}

	sf, ok := l.shardFollowers[shardID]
	if !ok {
		return fmt.Errorf("no follower tracking for shard %d", shardID)
	}

	// Register follower channel before reading WAL to avoid missing entries
	followerID, ch := sf.add()
	defer sf.remove(followerID)
	fmt.Printf("replication: shard %d follower %s connected\n", shardID, followerID)

	// Phase 1: Catch-up from WAL file
	lastSent, err := l.sendCatchUp(walPath, fromSeq, stream)
	if err != nil {
		return err
	}

	// Phase 2: Live tail — drain any entries that arrived during catch-up
	for {
		select {
		case entry, ok := <-ch:
			if !ok {
				return nil
			}
			// Skip entries already sent during catch-up
			if entry.Sequence <= lastSent {
				continue
			}
			lastSent = entry.Sequence
			if err := stream.Send(entry); err != nil {
				return err
			}
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
	}
}

// sendCatchUp reads the WAL file and sends entries after fromSeq.
// Returns the sequence number of the last entry sent.
func (l *Leader) sendCatchUp(walPath string, fromSeq uint64, stream grpc.ServerStreamingServer[proto.WALEntry]) (uint64, error) {
	f, err := os.Open(walPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fromSeq, nil
		}
		return fromSeq, fmt.Errorf("open WAL for catch-up: %w", err)
	}
	defer f.Close()

	lastSent := fromSeq
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}

		seq, sql := ParseWALLine(line)
		if seq <= fromSeq {
			continue
		}

		opType := "WRITE"
		table := ""
		meta, metaErr := router.Extract(sql)
		if metaErr == nil {
			opType = meta.Op.String()
			if len(meta.Tables) > 0 {
				table = meta.Tables[0]
			}
		}

		entry := &proto.WALEntry{
			Sequence: seq,
			Sql:      sql,
			OpType:   opType,
			Table:    table,
		}

		if err := stream.Send(entry); err != nil {
			return lastSent, err
		}
		lastSent = seq
	}

	return lastSent, scanner.Err()
}

// GetReplicationStatus implements the Replication.GetReplicationStatus gRPC method.
func (l *Leader) GetReplicationStatus(_ context.Context, req *proto.ReplicationStatusRequest) (*proto.ReplicationStatusResponse, error) {
	shardID := int(req.ShardId)

	var latestSeq uint64
	if seq, ok := l.sequencers[shardID]; ok {
		latestSeq = seq.Current()
	}

	numFollowers := 0
	if sf, ok := l.shardFollowers[shardID]; ok {
		numFollowers = sf.count()
	}

	return &proto.ReplicationStatusResponse{
		LatestSequence: latestSeq,
		NumFollowers:   int32(numFollowers),
	}, nil
}

// LatestSequence returns the latest sequence number for a shard.
func (l *Leader) LatestSequence(shardID int) uint64 {
	if seq, ok := l.sequencers[shardID]; ok {
		return seq.Current()
	}
	return 0
}

// NumFollowers returns the total number of connected followers across all shards.
func (l *Leader) NumFollowers() int {
	total := 0
	for _, sf := range l.shardFollowers {
		total += sf.count()
	}
	return total
}

// RegisterReplicationService registers the Replication gRPC service on a server.
func RegisterReplicationService(srv *grpc.Server, leader *Leader) {
	proto.RegisterReplicationServer(srv, leader)
}
