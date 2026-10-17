package sharding

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ClusterConfig holds sharding configuration loaded from cluster.yaml.
type ClusterConfig struct {
	NumShards     int               `yaml:"num_shards"`
	ShardKeys     map[string]string `yaml:"shard_keys"`      // table → shard key column override
	Role          string            `yaml:"role"`             // "leader" (default) or "follower"
	LeaderAddress string            `yaml:"leader_address"`   // gRPC address of leader (follower only)
	NodeID        string            `yaml:"node_id"`          // unique node identifier
}

// IsFollower returns true if this node is configured as a follower.
func (c *ClusterConfig) IsFollower() bool {
	return c.Role == "follower"
}

// IsLeader returns true if this node is configured as a leader (or has no role set).
func (c *ClusterConfig) IsLeader() bool {
	return c.Role == "" || c.Role == "leader"
}

// LoadClusterConfig reads and parses a cluster.yaml file.
func LoadClusterConfig(path string) (*ClusterConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cluster config: %w", err)
	}

	var cfg ClusterConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse cluster config: %w", err)
	}

	if cfg.NumShards < 1 {
		return nil, fmt.Errorf("num_shards must be >= 1, got %d", cfg.NumShards)
	}

	if cfg.ShardKeys == nil {
		cfg.ShardKeys = make(map[string]string)
	}

	return &cfg, nil
}

// DefaultClusterConfigPath returns ~/.waldo/cluster.yaml.
func DefaultClusterConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".waldo", "cluster.yaml")
}

// SaveClusterConfig writes a ClusterConfig to disk.
func SaveClusterConfig(path string, cfg *ClusterConfig) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal cluster config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	return os.WriteFile(path, data, 0600)
}
