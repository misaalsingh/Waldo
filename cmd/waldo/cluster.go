package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/vecdb/vecdb/server/replication"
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
		fmt.Fprintln(os.Stderr, "Usage: waldo cluster init <num_shards> [--role leader|follower] [--leader <address>] [--node-id <id>]")
		os.Exit(1)
	}

	numShards, err := strconv.Atoi(args[0])
	if err != nil || numShards < 1 {
		fmt.Fprintln(os.Stderr, "Error: num_shards must be a positive integer")
		os.Exit(1)
	}

	// Parse optional flags
	role := ""
	leaderAddr := ""
	nodeID := ""
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--role":
			if i+1 < len(args) {
				i++
				role = args[i]
				if role != "leader" && role != "follower" {
					fmt.Fprintln(os.Stderr, "Error: --role must be 'leader' or 'follower'")
					os.Exit(1)
				}
			}
		case "--leader":
			if i+1 < len(args) {
				i++
				leaderAddr = args[i]
			}
		case "--node-id":
			if i+1 < len(args) {
				i++
				nodeID = args[i]
			}
		}
	}

	// Validate follower requires --leader
	if role == "follower" && leaderAddr == "" {
		fmt.Fprintln(os.Stderr, "Error: follower role requires --leader <address>")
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
		NumShards:     numShards,
		ShardKeys:     make(map[string]string),
		Role:          role,
		LeaderAddress: leaderAddr,
		NodeID:        nodeID,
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

	roleDisplay := "leader"
	if role != "" {
		roleDisplay = role
	}
	fmt.Printf("Cluster initialized with %d shard(s), role=%s\n", numShards, roleDisplay)
	fmt.Printf("Config: %s\n", configPath)
	fmt.Printf("Data:   %s/shard{0..%d}/\n", dataDir, numShards-1)
	if role == "follower" {
		fmt.Printf("Leader: %s\n", leaderAddr)
	}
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

	roleDisplay := "leader"
	if cfg.Role != "" {
		roleDisplay = cfg.Role
	}
	fmt.Printf("Cluster: %d shard(s), role=%s\n", cfg.NumShards, roleDisplay)
	if cfg.NodeID != "" {
		fmt.Printf("Node ID: %s\n", cfg.NodeID)
	}
	if cfg.IsFollower() && cfg.LeaderAddress != "" {
		fmt.Printf("Leader:  %s\n", cfg.LeaderAddress)
	}
	if len(cfg.ShardKeys) > 0 {
		fmt.Println("Shard key overrides:")
		for table, col := range cfg.ShardKeys {
			fmt.Printf("  %s → %s\n", table, col)
		}
	}
	fmt.Println()

	fmt.Printf("%-8s %-10s %-12s %-10s %s\n", "SHARD", "STATUS", "WAL SIZE", "LAST_SEQ", "SNAPSHOTS")
	fmt.Printf("%-8s %-10s %-12s %-10s %s\n", "-----", "------", "--------", "--------", "---------")

	for i := 0; i < cfg.NumShards; i++ {
		shardDir := filepath.Join(dataDir, fmt.Sprintf("shard%d", i))
		status := "ready"
		walSize := "-"
		snapCount := 0
		lastSeq := uint64(0)

		if _, err := os.Stat(shardDir); os.IsNotExist(err) {
			status = "missing"
		} else {
			// Check WAL size and last sequence
			walPath := filepath.Join(shardDir, "wal.log")
			if info, err := os.Stat(walPath); err == nil {
				walSize = formatBytes(info.Size())
				lastSeq = replication.LastSequenceFromFile(walPath)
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

		fmt.Printf("%-8d %-10s %-12s %-10d %d\n", i, status, walSize, lastSeq, snapCount)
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
