package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/auth"
	"github.com/vecdb/vecdb/server/importer"
	"golang.org/x/term"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

func runImport(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: waldo import <file> [flags]")
		fmt.Fprintln(os.Stderr, "")
		fmt.Fprintln(os.Stderr, "Flags:")
		fmt.Fprintln(os.Stderr, "  --table <name>     Target table (default: auto-create from filename)")
		fmt.Fprintln(os.Stderr, "  --format <fmt>     File format: csv, json (default: auto-detect)")
		fmt.Fprintln(os.Stderr, "  --no-header        CSV has no header row")
		fmt.Fprintln(os.Stderr, "  --batch <n>        Rows per INSERT batch (default: 100)")
		os.Exit(1)
	}

	filePath := args[0]
	var tableName, formatStr string
	hasHeader := true
	batchSize := 100

	// Parse flags
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--table":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Error: --table requires a value")
				os.Exit(1)
			}
			i++
			tableName = args[i]
		case "--format":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Error: --format requires a value")
				os.Exit(1)
			}
			i++
			formatStr = args[i]
		case "--no-header":
			hasHeader = false
		case "--batch":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "Error: --batch requires a value")
				os.Exit(1)
			}
			i++
			n := 0
			for _, c := range args[i] {
				if c < '0' || c > '9' {
					fmt.Fprintf(os.Stderr, "Error: --batch must be a positive integer\n")
					os.Exit(1)
				}
				n = n*10 + int(c-'0')
			}
			if n <= 0 {
				fmt.Fprintln(os.Stderr, "Error: --batch must be a positive integer")
				os.Exit(1)
			}
			batchSize = n
		default:
			fmt.Fprintf(os.Stderr, "Unknown flag: %s\n", args[i])
			os.Exit(1)
		}
	}

	// Detect format
	var format importer.Format
	if formatStr != "" {
		switch strings.ToLower(formatStr) {
		case "csv":
			format = importer.CSV
		case "json":
			format = importer.JSON
		default:
			fmt.Fprintf(os.Stderr, "Error: unsupported format %q (use csv or json)\n", formatStr)
			os.Exit(1)
		}
	} else {
		var err error
		format, err = importer.DetectFormat(filePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
	}

	// Check file exists before connecting
	if _, err := os.Stat(filePath); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Connect to server (same pattern as cli.go)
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

	// Auth
	store := auth.NewUserStore(usersPath())
	var username, password string
	if store.HasUsers() {
		fmt.Print("Username: ")
		var u string
		fmt.Scanln(&u)
		username = strings.TrimSpace(u)

		fmt.Print("Password: ")
		pw, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading password: %v\n", err)
			os.Exit(1)
		}
		password = string(pw)
	}

	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()

	client := proto.NewVecDBClient(conn)
	ctx := context.Background()
	if username != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "username", username, "password", password)
	}

	// Test connection
	_, err = client.Execute(ctx, &proto.QueryRequest{Sql: "SHOW TABLES;"})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect to server at %s: %v\n", addr, err)
		os.Exit(1)
	}

	// Build executor with progress
	totalRows := 0
	exec := func(sql string) (string, bool, error) {
		resp, err := client.Execute(ctx, &proto.QueryRequest{Sql: sql})
		if err != nil {
			return "", false, err
		}
		// Print progress for INSERT statements
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(sql)), "INSERT") {
			// Count rows in this batch by counting top-level parentheses in VALUES
			valIdx := strings.Index(strings.ToUpper(sql), "VALUES")
			if valIdx >= 0 {
				valPart := sql[valIdx:]
				depth := 0
				rows := 0
				for _, c := range valPart {
					if c == '(' {
						if depth == 0 {
							rows++
						}
						depth++
					} else if c == ')' {
						depth--
					}
				}
				totalRows += rows
				fmt.Printf("Imported %d rows...\r", totalRows)
			}
		}
		return resp.Result, resp.IsError, nil
	}

	fmt.Printf("Importing %s...\n", filePath)

	result, err := importer.Import(importer.Config{
		FilePath:  filePath,
		TableName: tableName,
		Format:    format,
		HasHeader: hasHeader,
		BatchSize: batchSize,
	}, exec)

	if err != nil {
		fmt.Fprintf(os.Stderr, "\nError: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\nImported %d rows into '%s'\n", result.RowsImported, result.TableName)
	if len(result.Errors) > 0 {
		fmt.Fprintf(os.Stderr, "Errors (%d):\n", len(result.Errors))
		for _, e := range result.Errors {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
	}
}
