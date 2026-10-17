package coordinator

import (
	"fmt"
	"sync"

	"github.com/vecdb/vecdb/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Pool manages persistent gRPC connections to all cluster nodes.
type Pool struct {
	mu                 sync.RWMutex
	conns              map[string]*grpc.ClientConn          // address -> connection
	clients            map[string]proto.VecDBClient         // address -> client
	replicationClients map[string]proto.ReplicationClient   // address -> replication client
}

// NewPool dials all nodes and returns a connection pool.
func NewPool(nodes []NodeConfig) (*Pool, error) {
	p := &Pool{
		conns:              make(map[string]*grpc.ClientConn, len(nodes)),
		clients:            make(map[string]proto.VecDBClient, len(nodes)),
		replicationClients: make(map[string]proto.ReplicationClient, len(nodes)),
	}

	for _, node := range nodes {
		if _, exists := p.conns[node.Address]; exists {
			continue // already connected (same address appears for multiple shards)
		}

		conn, err := grpc.NewClient(
			node.Address,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		if err != nil {
			p.Close()
			return nil, fmt.Errorf("dial %s: %w", node.Address, err)
		}

		p.conns[node.Address] = conn
		p.clients[node.Address] = proto.NewVecDBClient(conn)
		p.replicationClients[node.Address] = proto.NewReplicationClient(conn)
	}

	return p, nil
}

// Client returns the VecDBClient for the given address.
func (p *Pool) Client(address string) proto.VecDBClient {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.clients[address]
}

// ReplicationClient returns the ReplicationClient for the given address.
func (p *Pool) ReplicationClient(address string) proto.ReplicationClient {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.replicationClients[address]
}

// Close closes all connections.
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for addr, conn := range p.conns {
		conn.Close()
		delete(p.conns, addr)
		delete(p.clients, addr)
	}
}
