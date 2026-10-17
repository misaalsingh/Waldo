package sharding

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// ClusterConfig holds sharding configuration loaded from cluster.yaml.
type ClusterConfig struct {
	NumShards int               `yaml:"num_shards"`
	ShardKeys map[string]string `yaml:"shard_keys"` // table → shard key column override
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
