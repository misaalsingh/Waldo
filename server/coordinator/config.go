package coordinator

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// NodeConfig describes a single node in the coordinator topology.
type NodeConfig struct {
	Address  string `yaml:"address"`   // gRPC host:port
	Role     string `yaml:"role"`      // "leader" or "follower"
	ShardIDs []int  `yaml:"shard_ids"` // which shards this node holds
}

// CoordinatorConfig holds the full coordinator topology.
type CoordinatorConfig struct {
	NumShards int               `yaml:"num_shards"`
	ShardKeys map[string]string `yaml:"shard_keys"` // table -> shard key column overrides
	Nodes     []NodeConfig      `yaml:"nodes"`
}

// LoadCoordinatorConfig reads and parses a coordinator.yaml file.
func LoadCoordinatorConfig(path string) (*CoordinatorConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read coordinator config: %w", err)
	}

	var cfg CoordinatorConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse coordinator config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	if cfg.ShardKeys == nil {
		cfg.ShardKeys = make(map[string]string)
	}

	return &cfg, nil
}

// SaveCoordinatorConfig writes a CoordinatorConfig to disk.
func SaveCoordinatorConfig(path string, cfg *CoordinatorConfig) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal coordinator config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	return os.WriteFile(path, data, 0600)
}

// DefaultCoordinatorConfigPath returns ~/.waldo/coordinator.yaml.
func DefaultCoordinatorConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".waldo", "coordinator.yaml")
}

// Validate checks that the config is well-formed.
func (c *CoordinatorConfig) Validate() error {
	if c.NumShards < 1 {
		return fmt.Errorf("num_shards must be >= 1, got %d", c.NumShards)
	}
	if len(c.Nodes) == 0 {
		return fmt.Errorf("coordinator config must have at least one node")
	}

	// Check every shard has at least one leader
	leadersByShard := make(map[int]bool)
	for _, node := range c.Nodes {
		if node.Address == "" {
			return fmt.Errorf("node has empty address")
		}
		if node.Role != "leader" && node.Role != "follower" {
			return fmt.Errorf("node %s has invalid role %q (must be 'leader' or 'follower')", node.Address, node.Role)
		}
		for _, sid := range node.ShardIDs {
			if sid < 0 || sid >= c.NumShards {
				return fmt.Errorf("node %s references shard %d, but num_shards is %d", node.Address, sid, c.NumShards)
			}
			if node.Role == "leader" {
				leadersByShard[sid] = true
			}
		}
	}

	for i := 0; i < c.NumShards; i++ {
		if !leadersByShard[i] {
			return fmt.Errorf("shard %d has no leader node", i)
		}
	}

	return nil
}
