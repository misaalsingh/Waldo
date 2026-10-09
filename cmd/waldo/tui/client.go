package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vecdb/vecdb/proto"
	"google.golang.org/grpc/metadata"
)

// Client wraps the gRPC VecDB client with credentials.
type Client struct {
	grpc     proto.VecDBClient
	username string
	password string
}

// NewClient creates a new TUI gRPC client wrapper.
func NewClient(grpc proto.VecDBClient, username, password string) *Client {
	return &Client{
		grpc:     grpc,
		username: username,
		password: password,
	}
}

// QueryResult is the tea.Msg returned by async gRPC queries.
type QueryResult struct {
	SQL    string
	Result string
	IsErr  bool
	Err    error  // gRPC transport error
	Tag    string // routes result to correct pane
}

// ExecCmd returns a tea.Cmd that executes SQL asynchronously.
// The Tag string routes the result to the correct pane in Update.
func (c *Client) ExecCmd(sql, tag string) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		if c.username != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "username", c.username, "password", c.password)
		}

		resp, err := c.grpc.Execute(ctx, &proto.QueryRequest{Sql: sql})
		if err != nil {
			return QueryResult{
				SQL: sql,
				Err: err,
				Tag: tag,
			}
		}

		return QueryResult{
			SQL:    sql,
			Result: resp.Result,
			IsErr:  resp.IsError,
			Tag:    tag,
		}
	}
}
