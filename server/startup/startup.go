package startup

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/auth"
	"github.com/vecdb/vecdb/server/embedding"
	"github.com/vecdb/vecdb/server/engine"
	"github.com/vecdb/vecdb/server/importer"
	"github.com/vecdb/vecdb/server/rewriter"
	"github.com/vecdb/vecdb/server/sharding"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

type vecdbServer struct {
	proto.UnimplementedVecDBServer
	eng      sharding.Executor
	rw       *rewriter.Rewriter
	registry *embedding.Registry
}

func (s *vecdbServer) Execute(ctx context.Context, req *proto.QueryRequest) (*proto.QueryResponse, error) {
	sql := req.Sql

	// Intercept SHOW MODELS
	upper := strings.TrimRight(strings.ToUpper(strings.TrimSpace(sql)), ";")
	if upper == "SHOW MODELS" {
		return s.handleShowModels()
	}

	// Intercept SNAPSHOT
	if upper == "SNAPSHOT" {
		return s.handleSnapshot()
	}

	// Intercept COPY INTO
	if strings.HasPrefix(upper, "COPY INTO") {
		return s.handleCopyInto(sql)
	}

	if s.rw != nil {
		rewritten, err := s.rw.Rewrite(sql)
		if err != nil {
			return &proto.QueryResponse{
				Result:  "Error: " + err.Error(),
				IsError: true,
			}, nil
		}
		sql = rewritten
	} else {
		upper := strings.ToUpper(sql)
		if strings.Contains(upper, "TEXT EMBED") {
			return &proto.QueryResponse{
				Result:  "Error: TEXT EMBED requires an embedding model. Use 'waldo model register' or set VECDB_OPENAI_API_KEY.",
				IsError: true,
			}, nil
		}
		if strings.Contains(upper, "SIMILAR TO") {
			return &proto.QueryResponse{
				Result:  "Error: SIMILAR TO requires an embedding model. Use 'waldo model register' or set VECDB_OPENAI_API_KEY.",
				IsError: true,
			}, nil
		}
	}

	result, isError := s.eng.Execute(sql)

	// Log successful mutations to WAL and track view DDLs
	if !isError && isMutating(sql) {
		if s.eng.IsInTransaction() {
			// Buffer WAL during transaction — flush happens on COMMIT
			s.eng.BufferWAL(sql)
		} else {
			if err := s.eng.AppendWAL(sql); err != nil {
				fmt.Fprintf(os.Stderr, "WAL write error: %v\n", err)
			}
		}

		// Track CREATE/DROP VIEW
		s.trackView(sql)

		// Increment mutation counter (may trigger auto-snapshot)
		if !s.eng.IsInTransaction() {
			s.eng.IncrementMutations()
		}
	}

	return &proto.QueryResponse{
		Result:  result,
		IsError: isError,
	}, nil
}

func (s *vecdbServer) handleSnapshot() (*proto.QueryResponse, error) {
	info, err := s.eng.SnapshotAndCompact()
	if err != nil {
		return &proto.QueryResponse{
			Result:  "Error: " + err.Error(),
			IsError: true,
		}, nil
	}
	msg := fmt.Sprintf("Snapshot created: %s (%d tables, %d rows)", info.Path, info.TableCount, info.RowCount)
	return &proto.QueryResponse{Result: msg}, nil
}

// trackView updates the engine's view DDL tracking based on successful SQL.
func (s *vecdbServer) trackView(sql string) {
	trimmed := strings.TrimSpace(sql)
	upper := strings.ToUpper(trimmed)
	if strings.HasPrefix(upper, "CREATE VIEW") {
		// Extract view name (3rd token)
		parts := strings.Fields(trimmed)
		if len(parts) >= 3 {
			name := parts[2]
			s.eng.TrackViewDDL(name, strings.TrimRight(trimmed, ";")+";")
		}
	} else if strings.HasPrefix(upper, "DROP VIEW") {
		parts := strings.Fields(trimmed)
		if len(parts) >= 3 {
			name := strings.TrimRight(parts[2], ";")
			s.eng.RemoveViewDDL(name)
		}
	}
}

func (s *vecdbServer) handleShowModels() (*proto.QueryResponse, error) {
	if s.registry == nil {
		return &proto.QueryResponse{
			Result: "No models registered. Use 'waldo model register' to add one.",
		}, nil
	}

	models := s.registry.List()
	if len(models) == 0 {
		return &proto.QueryResponse{
			Result: "No models registered. Use 'waldo model register' to add one.",
		}, nil
	}

	defaultName := s.registry.DefaultName()
	var b strings.Builder
	b.WriteString("NAME | PROVIDER | MODEL | DIMENSIONS | DEFAULT\n")
	for _, m := range models {
		def := ""
		if m.Name == defaultName {
			def = "*"
		}
		b.WriteString(fmt.Sprintf("%s | %s | %s | %d | %s\n", m.Name, m.Provider, m.Model, m.Dimensions, def))
	}
	return &proto.QueryResponse{Result: b.String()}, nil
}

func (s *vecdbServer) handleCopyInto(sql string) (*proto.QueryResponse, error) {
	cfg, err := importer.ParseCopyInto(sql)
	if err != nil {
		return &proto.QueryResponse{
			Result:  "Error: " + err.Error(),
			IsError: true,
		}, nil
	}

	exec := func(stmt string) (string, bool, error) {
		// Run through the full Execute path (rewriter + engine + WAL)
		if s.rw != nil {
			rewritten, err := s.rw.Rewrite(stmt)
			if err != nil {
				return "Error: " + err.Error(), true, nil
			}
			stmt = rewritten
		}
		result, isError := s.eng.Execute(stmt)
		if !isError && isMutating(stmt) {
			if err := s.eng.AppendWAL(stmt); err != nil {
				fmt.Fprintf(os.Stderr, "WAL write error: %v\n", err)
			}
		}
		return result, isError, nil
	}

	result, err := importer.Import(cfg, exec)
	if err != nil {
		return &proto.QueryResponse{
			Result:  "Error: " + err.Error(),
			IsError: true,
		}, nil
	}

	msg := fmt.Sprintf("Imported %d rows into '%s'", result.RowsImported, result.TableName)
	if len(result.Errors) > 0 {
		msg += fmt.Sprintf(" (%d errors)", len(result.Errors))
	}
	return &proto.QueryResponse{Result: msg}, nil
}

// isMutating returns true if the SQL statement modifies data/schema.
func isMutating(sql string) bool {
	upper := strings.ToUpper(strings.TrimSpace(sql))
	return strings.HasPrefix(upper, "CREATE") ||
		strings.HasPrefix(upper, "DROP") ||
		strings.HasPrefix(upper, "ALTER") ||
		strings.HasPrefix(upper, "INSERT") ||
		strings.HasPrefix(upper, "UPDATE") ||
		strings.HasPrefix(upper, "DELETE") ||
		strings.HasPrefix(upper, "TRUNCATE")
}

// Config holds configuration for starting the VecDB server.
type Config struct {
	Port              string
	APIKey            string
	UserStore         *auth.UserStore
	DataDir           string
	ModelsPath        string
	SnapshotInterval  int64 // auto-snapshot after N mutations (0 = disabled, default 1000)
	TLSCertPath       string
	TLSKeyPath        string
	ClusterConfigPath string // path to cluster.yaml (empty = single-engine mode)
}

// StartServer starts the gRPC server with the given configuration.
// It blocks until the server is shut down (via SIGINT/SIGTERM).
func StartServer(cfg Config) error {
	if cfg.Port == "" {
		cfg.Port = "50051"
	}

	lis, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	var exec sharding.Executor

	// Check for cluster mode
	clusterMode := false
	if cfg.ClusterConfigPath != "" {
		if _, statErr := os.Stat(cfg.ClusterConfigPath); statErr == nil {
			clusterCfg, loadErr := sharding.LoadClusterConfig(cfg.ClusterConfigPath)
			if loadErr != nil {
				return fmt.Errorf("load cluster config: %w", loadErr)
			}

			if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
				return fmt.Errorf("create data dir: %w", err)
			}

			se, seErr := sharding.NewShardedEngine(clusterCfg, cfg.DataDir)
			if seErr != nil {
				return fmt.Errorf("init sharded engine: %w", seErr)
			}
			exec = se
			clusterMode = true
			fmt.Printf("cluster: %d shard(s)\n", clusterCfg.NumShards)
			if len(clusterCfg.ShardKeys) > 0 {
				for table, col := range clusterCfg.ShardKeys {
					fmt.Printf("  shard key: %s → %s\n", table, col)
				}
			}

			// Configure auto-snapshot interval on all shards
			interval := cfg.SnapshotInterval
			if interval == 0 {
				interval = 1000
			}
			if interval > 0 {
				se.SetSnapshotInterval(interval)
				fmt.Printf("snapshot: auto every %d mutations (per shard)\n", interval)
			}
		}
	}

	// Single-engine mode (no cluster config or file doesn't exist)
	if !clusterMode {
		var eng *engine.Engine
		if cfg.DataDir != "" {
			if err := os.MkdirAll(cfg.DataDir, 0700); err != nil {
				return fmt.Errorf("create data dir: %w", err)
			}
			walPath := filepath.Join(cfg.DataDir, "wal.log")
			fmt.Printf("WAL: %s\n", walPath)
			var walErr error
			eng, walErr = engine.NewWithWAL(walPath)
			if walErr != nil {
				return fmt.Errorf("init WAL: %w", walErr)
			}
			// Configure auto-snapshot interval
			interval := cfg.SnapshotInterval
			if interval == 0 {
				interval = 1000 // default
			}
			if interval > 0 {
				eng.SetSnapshotInterval(interval)
				fmt.Printf("snapshot: auto every %d mutations\n", interval)
			}
		} else {
			eng = engine.New()
		}
		exec = eng
	}
	defer exec.Close()

	var rw *rewriter.Rewriter
	var registry *embedding.Registry

	// Try loading model registry from models.yaml
	if cfg.ModelsPath != "" {
		if r, err := embedding.LoadRegistry(cfg.ModelsPath); err == nil {
			registry = r
			models := r.List()
			fmt.Printf("embedding: %d model(s) registered (default: %s)\n", len(models), r.DefaultName())
			for _, m := range models {
				fmt.Printf("  - %s [%s/%s, %d dims]\n", m.Name, m.Provider, m.Model, m.Dimensions)
			}
		} else if !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "warning: could not load models.yaml: %v\n", err)
		}
	}

	// Backward compat: if no registry but legacy API key exists, create one
	if registry == nil && cfg.APIKey != "" {
		registry = embedding.NewRegistryFromConfig(cfg.APIKey)
		fmt.Println("embedding: OpenAI text-embedding-3-small (legacy api-key)")
	}

	if registry != nil {
		schema := rewriter.NewSchemaTracker()
		rw = rewriter.NewRewriter(registry, schema)
	} else {
		fmt.Println("embedding: disabled (use 'waldo model register' or set VECDB_OPENAI_API_KEY)")
	}

	var opts []grpc.ServerOption
	if cfg.TLSCertPath != "" && cfg.TLSKeyPath != "" {
		creds, err := credentials.NewServerTLSFromFile(cfg.TLSCertPath, cfg.TLSKeyPath)
		if err != nil {
			return fmt.Errorf("load TLS cert/key: %w", err)
		}
		opts = append(opts, grpc.Creds(creds))
		fmt.Println("tls: enabled")
	} else {
		fmt.Println("tls: disabled (no cert/key configured)")
	}

	if cfg.UserStore != nil {
		if cfg.UserStore.HasUsers() {
			users, _ := cfg.UserStore.ListUsers()
			fmt.Printf("auth: enabled (%d user(s))\n", len(users))
			opts = append(opts, grpc.UnaryInterceptor(cfg.UserStore.UnaryInterceptor()))
		} else {
			fmt.Println("auth: disabled (no users configured)")
		}
	} else {
		fmt.Println("auth: disabled")
	}

	srv := grpc.NewServer(opts...)
	proto.RegisterVecDBServer(srv, &vecdbServer{eng: exec, rw: rw, registry: registry})

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		fmt.Println("\nshutting down...")
		// Create shutdown snapshot before stopping
		if cfg.DataDir != "" {
			info, err := exec.SnapshotAndCompact()
			if err != nil {
				fmt.Fprintf(os.Stderr, "shutdown snapshot error: %v\n", err)
			} else {
				fmt.Printf("shutdown snapshot: %s (%d tables, %d rows)\n", info.Path, info.TableCount, info.RowCount)
			}
		}
		srv.GracefulStop()
	}()

	fmt.Printf("vecdb server listening on :%s\n", cfg.Port)
	if err := srv.Serve(lis); err != nil {
		return fmt.Errorf("failed to serve: %w", err)
	}
	return nil
}
