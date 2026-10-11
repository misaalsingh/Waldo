package sdk

import (
	"context"
	"fmt"

	"github.com/vecdb/vecdb/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// Client connects to a VecDB server over gRPC.
type Client struct {
	conn   *grpc.ClientConn
	client proto.VecDBClient
}

// Connect dials the VecDB server at the given address (e.g. "localhost:50051").
func Connect(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("vecdb: dial failed: %w", err)
	}
	return &Client{
		conn:   conn,
		client: proto.NewVecDBClient(conn),
	}, nil
}

// ConnectWithTLS dials the VecDB server using TLS with the given CA certificate file.
func ConnectWithTLS(addr, caCertPath string) (*Client, error) {
	creds, err := credentials.NewClientTLSFromFile(caCertPath, "")
	if err != nil {
		return nil, fmt.Errorf("vecdb: load TLS cert: %w", err)
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, fmt.Errorf("vecdb: dial failed: %w", err)
	}
	return &Client{
		conn:   conn,
		client: proto.NewVecDBClient(conn),
	}, nil
}

// Execute sends a SQL statement to the server and returns the result.
// Returns an error if the server returned an error response.
func (c *Client) Execute(sql string) (string, error) {
	resp, err := c.client.Execute(context.Background(), &proto.QueryRequest{Sql: sql})
	if err != nil {
		return "", fmt.Errorf("vecdb: rpc failed: %w", err)
	}
	if resp.IsError {
		return "", fmt.Errorf("vecdb: %s", resp.Result)
	}
	return resp.Result, nil
}

// Close closes the connection to the server.
func (c *Client) Close() error {
	return c.conn.Close()
}
