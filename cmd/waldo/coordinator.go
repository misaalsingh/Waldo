package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/auth"
	"github.com/vecdb/vecdb/server/coordinator"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

func coordinatorConfigPath() string {
	return filepath.Join(waldoDir(), "coordinator.yaml")
}

func runCoordinator(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: waldo coordinator <init|start|status> [args...]")
		os.Exit(1)
	}

	switch args[0] {
	case "init":
		runCoordinatorInit(args[1:])
	case "start":
		runCoordinatorStart(args[1:])
	case "status":
		runCoordinatorStatus()
	default:
		fmt.Fprintf(os.Stderr, "Unknown coordinator command: %s\nUsage: waldo coordinator <init|start|status>\n", args[0])
		os.Exit(1)
	}
}

func runCoordinatorInit(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo coordinator init <num_shards>")
		os.Exit(1)
	}

	numShards, err := strconv.Atoi(args[0])
	if err != nil || numShards < 1 {
		fmt.Fprintln(os.Stderr, "Error: num_shards must be a positive integer")
		os.Exit(1)
	}

	cfgPath := coordinatorConfigPath()

	if _, err := os.Stat(cfgPath); err == nil {
		fmt.Fprintf(os.Stderr, "Error: coordinator already initialized (%s exists)\n", cfgPath)
		fmt.Fprintln(os.Stderr, "Delete the file to reinitialize.")
		os.Exit(1)
	}

	// Create placeholder config with example nodes
	nodes := make([]coordinator.NodeConfig, 0, numShards)
	for i := 0; i < numShards; i++ {
		nodes = append(nodes, coordinator.NodeConfig{
			Address:  fmt.Sprintf("localhost:%d", 50051+i),
			Role:     "leader",
			ShardIDs: []int{i},
		})
	}

	cfg := &coordinator.CoordinatorConfig{
		NumShards: numShards,
		ShardKeys: make(map[string]string),
		Nodes:     nodes,
	}

	if err := coordinator.SaveCoordinatorConfig(cfgPath, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Coordinator config created: %s\n", cfgPath)
	fmt.Printf("  %d shard(s), %d node(s) (placeholder addresses)\n", numShards, len(nodes))
	fmt.Println("Edit the file to set correct node addresses before starting.")
}

func runCoordinatorStart(args []string) {
	port := "50050"
	daemonize := false

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--port":
			if i+1 < len(args) {
				i++
				port = args[i]
			}
		case "-d", "--daemon":
			daemonize = true
		}
	}

	if daemonize {
		runCoordinatorDaemon(port)
		return
	}

	cfgPath := coordinatorConfigPath()
	cfg, err := coordinator.LoadCoordinatorConfig(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "No coordinator config. Run 'waldo coordinator init <num_shards>' first.")
		} else {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}

	fmt.Printf("coordinator: %d shard(s), %d node(s)\n", cfg.NumShards, len(cfg.Nodes))
	for _, node := range cfg.Nodes {
		fmt.Printf("  %s [%s] shards=%v\n", node.Address, node.Role, node.ShardIDs)
	}

	coord, err := coordinator.NewCoordinator(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	defer coord.Close()

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to listen on port %s: %v\n", port, err)
		os.Exit(1)
	}

	// Build gRPC server options
	var opts []grpc.ServerOption

	// TLS
	if tlsCert := GetConfigValue("tls-cert"); tlsCert != "" {
		tlsKey := GetConfigValue("tls-key")
		creds, tlsErr := credentials.NewServerTLSFromFile(tlsCert, tlsKey)
		if tlsErr != nil {
			fmt.Fprintf(os.Stderr, "TLS error: %v\n", tlsErr)
			os.Exit(1)
		}
		opts = append(opts, grpc.Creds(creds))
		fmt.Println("TLS: enabled")
	}

	// Auth interceptors
	store := auth.NewUserStore(usersPath())
	if store.HasUsers() {
		opts = append(opts,
			grpc.UnaryInterceptor(store.UnaryInterceptor()),
			grpc.StreamInterceptor(store.StreamInterceptor()),
		)
		fmt.Println("auth: enabled")
	}

	srv := grpc.NewServer(opts...)
	proto.RegisterVecDBServer(srv, coord)

	// Graceful shutdown
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		fmt.Println("\nshutting down coordinator...")
		srv.GracefulStop()
	}()

	fmt.Printf("coordinator listening on :%s\n", port)
	if err := srv.Serve(lis); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runCoordinatorDaemon(port string) {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot find executable: %v\n", err)
		os.Exit(1)
	}

	cmd := exec.Command(exe, "coordinator", "start", "--port", port)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to start coordinator daemon: %v\n", err)
		os.Exit(1)
	}

	pid := cmd.Process.Pid

	ensureWaldoDir()
	pidPath := filepath.Join(waldoDir(), "coordinator.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)), 0600); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not write PID file: %v\n", err)
	}

	fmt.Printf("coordinator started in background (pid %d, port %s)\n", pid, port)
}

func runCoordinatorStatus() {
	cfgPath := coordinatorConfigPath()
	cfg, err := coordinator.LoadCoordinatorConfig(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Println("No coordinator configured. Run 'waldo coordinator init <num_shards>' to set up.")
		} else {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}

	fmt.Printf("Coordinator: %d shard(s), %d node(s)\n", cfg.NumShards, len(cfg.Nodes))
	if len(cfg.ShardKeys) > 0 {
		fmt.Println("Shard key overrides:")
		for table, col := range cfg.ShardKeys {
			fmt.Printf("  %s → %s\n", table, col)
		}
	}
	fmt.Println()

	// Try to get health data from leaders via GetClusterHealth RPC
	healthData := fetchClusterHealth(cfg)

	if len(healthData.nodes) > 0 {
		// Enhanced display with health data
		fmt.Printf("%-15s %-25s %-10s %-10s %-12s %s\n", "NODE ID", "ADDRESS", "ROLE", "STATUS", "SHARDS", "LAG")
		fmt.Printf("%-15s %-25s %-10s %-10s %-12s %s\n", "-------", "-------", "----", "------", "------", "---")

		for _, node := range healthData.nodes {
			lag := "-"
			if node.Role == "follower" && len(healthData.leaderSeqs) > 0 {
				maxLag := uint64(0)
				for sid, leaderSeq := range healthData.leaderSeqs {
					followerSeq, ok := node.ShardSequences[sid]
					if !ok {
						followerSeq = 0
					}
					if leaderSeq > followerSeq {
						diff := leaderSeq - followerSeq
						if diff > maxLag {
							maxLag = diff
						}
					}
				}
				lag = fmt.Sprintf("%d", maxLag)
			}

			shardStr := fmt.Sprintf("%v", node.ShardIds)
			fmt.Printf("%-15s %-25s %-10s %-10s %-12s %s\n",
				node.NodeId, node.Address, node.Role, node.Status, shardStr, lag)
		}
	} else {
		// Fallback: basic connectivity check (same as before)
		fmt.Printf("%-25s %-10s %-12s %s\n", "ADDRESS", "ROLE", "SHARDS", "STATUS")
		fmt.Printf("%-25s %-10s %-12s %s\n", "-------", "----", "------", "------")

		for _, node := range cfg.Nodes {
			status := "unknown"
			conn, err := grpc.NewClient(node.Address, grpc.WithTransportCredentials(insecure.NewCredentials()))
			if err == nil {
				client := proto.NewVecDBClient(conn)
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, execErr := client.Execute(ctx, &proto.QueryRequest{Sql: "SHOW TABLES;"})
				cancel()
				conn.Close()
				if execErr == nil {
					status = "ok"
				} else {
					status = "error"
				}
			} else {
				status = "unreachable"
			}
			fmt.Printf("%-25s %-10s %-12v %s\n", node.Address, node.Role, node.ShardIDs, status)
		}
	}
}

type clusterHealthData struct {
	nodes      []*proto.NodeHealth
	leaderSeqs map[int32]uint64
}

func fetchClusterHealth(cfg *coordinator.CoordinatorConfig) clusterHealthData {
	result := clusterHealthData{
		leaderSeqs: make(map[int32]uint64),
	}

	// Find leader addresses and query each for health
	polled := make(map[string]bool)
	for _, node := range cfg.Nodes {
		if node.Role != "leader" || polled[node.Address] {
			continue
		}
		polled[node.Address] = true

		conn, err := grpc.NewClient(node.Address, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			continue
		}

		client := proto.NewReplicationClient(conn)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		resp, err := client.GetClusterHealth(ctx, &proto.ClusterHealthRequest{})
		cancel()
		conn.Close()

		if err != nil {
			continue
		}

		// Fill in leader address if empty
		for _, n := range resp.Nodes {
			if n.Address == "" {
				n.Address = node.Address
			}
		}

		result.nodes = append(result.nodes, resp.Nodes...)
		for sid, seq := range resp.LeaderSequences {
			result.leaderSeqs[sid] = seq
		}
	}

	return result
}
