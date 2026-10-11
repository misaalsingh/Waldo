package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/vecdb/vecdb/cmd/waldo/tui"
	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/auth"
	"golang.org/x/term"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

func runTUI() {
	cfg := LoadConfig()

	host := cfg["host"]
	if host == "" {
		host = "localhost"
	}
	port := GetConfigValue("port")
	if port == "" {
		port = "50051"
	}
	addr := host + ":" + port

	// Auth — same pattern as cli.go
	store := auth.NewUserStore(usersPath())
	var username, password string
	if store.HasUsers() {
		fmt.Print("Username: ")
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() {
			fmt.Println()
			return
		}
		username = strings.TrimSpace(scanner.Text())

		fmt.Print("Password: ")
		pw, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading password: %v\n", err)
			os.Exit(1)
		}
		password = string(pw)
	}

	// Connect with optional TLS
	var creds credentials.TransportCredentials
	if tlsCert := GetConfigValue("tls-cert"); tlsCert != "" {
		var tlsErr error
		creds, tlsErr = credentials.NewClientTLSFromFile(tlsCert, "")
		if tlsErr != nil {
			fmt.Fprintf(os.Stderr, "TLS error: %v\n", tlsErr)
			os.Exit(1)
		}
	} else {
		creds = insecure.NewCredentials()
	}

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(creds))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()

	grpcClient := proto.NewVecDBClient(conn)

	// Verify auth
	ctx := context.Background()
	if username != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "username", username, "password", password)
	}
	_, err = grpcClient.Execute(ctx, &proto.QueryRequest{Sql: "SHOW TABLES;"})
	if err != nil {
		if strings.Contains(err.Error(), "authentication") {
			fmt.Fprintln(os.Stderr, "Error: authentication failed")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "Failed to connect to %s: %v\n", addr, err)
		os.Exit(1)
	}

	// Launch TUI
	client := tui.NewClient(grpcClient, username, password)
	app := tui.NewApp(client)

	p := tea.NewProgram(app, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
