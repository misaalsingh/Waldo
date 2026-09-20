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
	"github.com/vecdb/vecdb/server/rewriter"
	"google.golang.org/grpc"
)

type vecdbServer struct {
	proto.UnimplementedVecDBServer
	eng *engine.Engine
	rw  *rewriter.Rewriter
}

func (s *vecdbServer) Execute(ctx context.Context, req *proto.QueryRequest) (*proto.QueryResponse, error) {
	sql := req.Sql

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
				Result:  "Error: TEXT EMBED requires an embedding provider. Set VECDB_OPENAI_API_KEY.",
				IsError: true,
			}, nil
		}
		if strings.Contains(upper, "SIMILAR TO") {
			return &proto.QueryResponse{
				Result:  "Error: SIMILAR TO requires an embedding provider. Set VECDB_OPENAI_API_KEY.",
				IsError: true,
			}, nil
		}
	}

	result, isError := s.eng.Execute(sql)

	// Log successful mutations to WAL
	if !isError && isMutating(sql) {
		if err := s.eng.AppendWAL(sql); err != nil {
			fmt.Fprintf(os.Stderr, "WAL write error: %v\n", err)
		}
	}

	return &proto.QueryResponse{
		Result:  result,
		IsError: isError,
	}, nil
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
	Port      string
	APIKey    string
	UserStore *auth.UserStore
	DataDir   string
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
	} else {
		eng = engine.New()
	}
	defer eng.Close()

	var rw *rewriter.Rewriter
	if cfg.APIKey != "" {
		emb := embedding.NewOpenAIEmbedder(cfg.APIKey)
		schema := rewriter.NewSchemaTracker()
		rw = rewriter.NewRewriter(emb, schema)
		fmt.Println("embedding: OpenAI text-embedding-3-small")
	} else {
		fmt.Println("embedding: disabled (set VECDB_OPENAI_API_KEY to enable)")
	}

	var opts []grpc.ServerOption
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
	proto.RegisterVecDBServer(srv, &vecdbServer{eng: eng, rw: rw})

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		fmt.Println("\nshutting down...")
		srv.GracefulStop()
	}()

	fmt.Printf("vecdb server listening on :%s\n", cfg.Port)
	if err := srv.Serve(lis); err != nil {
		return fmt.Errorf("failed to serve: %w", err)
	}
	return nil
}
