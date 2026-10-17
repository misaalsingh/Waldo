package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/vecdb/vecdb/server/sharding"
)

func runCluster(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: waldo cluster <init|status> [args...]")
		os.Exit(1)
	}

	switch args[0] {
	case "init":
		runClusterInit(args[1:])
	case "status":
		runClusterStatus()
	default:
		fmt.Fprintf(os.Stderr, "Unknown cluster command: %s\nUsage: waldo cluster <init|status>\n", args[0])
		os.Exit(1)
	}
}

func runClusterInit(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo cluster init <num_shards>")
		os.Exit(1)
	}

	numShards, err := strconv.Atoi(args[0])
	if err != nil || numShards < 1 {
		fmt.Fprintln(os.Stderr, "Error: num_shards must be a positive integer")
		os.Exit(1)
	}

	configPath := clusterConfigPath()

	// Check if config already exists
	if _, err := os.Stat(configPath); err == nil {
		fmt.Fprintf(os.Stderr, "Error: cluster already initialized (%s exists)\n", configPath)
		fmt.Fprintln(os.Stderr, "Delete the file to reinitialize.")
		os.Exit(1)
	}

	cfg := &sharding.ClusterConfig{
		NumShards: numShards,
		ShardKeys: make(map[string]string),
	}

	if err := sharding.SaveClusterConfig(configPath, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Create shard data directories
	dataDir := filepath.Join(waldoDir(), "data")
	for i := 0; i < numShards; i++ {
		shardDir := filepath.Join(dataDir, fmt.Sprintf("shard%d", i))
		if err := os.MkdirAll(shardDir, 0700); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating shard directory: %v\n", err)
			os.Exit(1)
		}
	}

	fmt.Printf("Cluster initialized with %d shard(s)\n", numShards)
	fmt.Printf("Config: %s\n", configPath)
	fmt.Printf("Data:   %s/shard{0..%d}/\n", dataDir, numShards-1)
}

func runClusterStatus() {
	configPath := clusterConfigPath()

	cfg, err := sharding.LoadClusterConfig(configPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Println("No cluster configured. Run 'waldo cluster init <num_shards>' to set up.")
		} else {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}

	dataDir := filepath.Join(waldoDir(), "data")

	fmt.Printf("Cluster: %d shard(s)\n", cfg.NumShards)
	if len(cfg.ShardKeys) > 0 {
		fmt.Println("Shard key overrides:")
		for table, col := range cfg.ShardKeys {
			fmt.Printf("  %s → %s\n", table, col)
		}
	}
	fmt.Println()

	fmt.Printf("%-8s %-10s %-12s %s\n", "SHARD", "STATUS", "WAL SIZE", "SNAPSHOTS")
	fmt.Printf("%-8s %-10s %-12s %s\n", "-----", "------", "--------", "---------")

	for i := 0; i < cfg.NumShards; i++ {
		shardDir := filepath.Join(dataDir, fmt.Sprintf("shard%d", i))
		status := "ready"
		walSize := "-"
		snapCount := 0

		if _, err := os.Stat(shardDir); os.IsNotExist(err) {
			status = "missing"
		} else {
			// Check WAL size
			walPath := filepath.Join(shardDir, "wal.log")
			if info, err := os.Stat(walPath); err == nil {
				walSize = formatBytes(info.Size())
			}

			// Count snapshots
			snapDir := filepath.Join(shardDir, "snapshots")
			if entries, err := os.ReadDir(snapDir); err == nil {
				for _, e := range entries {
					if !e.IsDir() && filepath.Ext(e.Name()) == ".sql" {
						snapCount++
					}
				}
			}
		}

		fmt.Printf("%-8d %-10s %-12s %d\n", i, status, walSize, snapCount)
	}
}

func clusterConfigPath() string {
	return filepath.Join(waldoDir(), "cluster.yaml")
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
