package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/peterh/liner"
	"github.com/vecdb/vecdb/proto"
	"github.com/vecdb/vecdb/server/auth"
	"golang.org/x/term"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

func historyPath() string {
	return filepath.Join(waldoDir(), "history")
}

func runCLI() {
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

	// Check if auth is needed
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

	client := proto.NewVecDBClient(conn)

	// Test the connection (and credentials) with a simple query
	ctx := context.Background()
	if username != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "username", username, "password", password)
	}

	// Verify auth by sending a no-op query
	_, err = client.Execute(ctx, &proto.QueryRequest{Sql: "SHOW TABLES;"})
	if err != nil {
		if strings.Contains(err.Error(), "authentication") {
			fmt.Fprintln(os.Stderr, "Error: authentication failed")
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "Failed to connect to %s: %v\n", addr, err)
		os.Exit(1)
	}

	fmt.Printf("Connected to VecDB at %s\n", addr)
	fmt.Println(`Type SQL terminated by ";", \h for help, \q to quit.`)

	// Check if stdin is a terminal — if not, run in batch mode
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		runBatchMode(client, username, password, os.Stdin)
		return
	}

	// Interactive mode with liner
	line := liner.NewLiner()
	defer line.Close()
	line.SetCtrlCAborts(true)

	// Load history
	ensureWaldoDir()
	if f, err := os.Open(historyPath()); err == nil {
		line.ReadHistory(f)
		f.Close()
	}

	// Tab completion: SQL keywords + meta-commands
	sqlKeywords := []string{
		"SELECT", "INSERT", "INTO", "FROM", "WHERE", "CREATE", "TABLE",
		"DELETE", "UPDATE", "SET", "VALUES", "LIMIT", "ORDER", "BY",
		"AND", "OR", "NOT", "NULL", "IS", "IN", "LIKE", "BETWEEN",
		"JOIN", "INNER", "ON", "GROUP", "HAVING", "DISTINCT", "AS",
		"ASC", "DESC", "DROP", "SHOW", "TABLES", "DESCRIBE", "ALTER",
		"ADD", "COLUMN", "PRIMARY", "KEY", "FOREIGN", "REFERENCES",
		"DEFAULT", "UNIQUE", "CHECK", "INT", "TEXT", "FLOAT", "BOOLEAN",
		"VECTOR", "SIMILAR", "COUNT", "SUM", "AVG", "MIN", "MAX",
		"CASE", "WHEN", "THEN", "ELSE", "END", "TRUE", "FALSE",
		"BEGIN", "COMMIT", "ROLLBACK", "TRANSACTION",
	}
	line.SetCompleter(func(input string) []string {
		var completions []string
		upper := strings.ToUpper(input)
		// Find the last word
		lastSpace := strings.LastIndexAny(input, " \t")
		var prefix, lastWord string
		if lastSpace >= 0 {
			prefix = input[:lastSpace+1]
			lastWord = strings.ToUpper(input[lastSpace+1:])
		} else {
			lastWord = upper
		}
		if lastWord == "" {
			return nil
		}
		for _, kw := range sqlKeywords {
			if strings.HasPrefix(kw, lastWord) {
				completions = append(completions, prefix+kw+" ")
			}
		}
		// Meta-commands
		if strings.HasPrefix(input, `\`) {
			metaCmds := []string{`\q`, `\h`, `\dt`, `\d `, `\timing`, `\x`, `\i `, `\o `, `\! `, `\format `}
			for _, mc := range metaCmds {
				if strings.HasPrefix(mc, input) {
					completions = append(completions, mc)
				}
			}
		}
		return completions
	})

	var buf strings.Builder
	showTiming := false
	expandedMode := false
	outputFormat := "table" // table, csv, json
	var outputFile *os.File

	outputWriter := func() io.Writer {
		if outputFile != nil {
			return outputFile
		}
		return os.Stdout
	}

	for {
		prompt := "vecdb> "
		if buf.Len() > 0 {
			prompt = "    -> "
		}

		input, err := line.Prompt(prompt)
		if err == liner.ErrPromptAborted {
			// Ctrl+C — clear buffer, re-prompt
			if buf.Len() > 0 {
				buf.Reset()
				fmt.Println("Query cancelled.")
			}
			continue
		}
		if err != nil {
			// EOF or other error
			fmt.Println()
			break
		}

		trimmed := strings.TrimSpace(input)

		// Handle meta-commands only when buffer is empty
		if buf.Len() == 0 {
			lower := strings.ToLower(trimmed)

			switch {
			case lower == `\q` || lower == "quit" || lower == "exit":
				fmt.Println("Bye!")
				if f, err := os.Create(historyPath()); err == nil {
					line.WriteHistory(f)
					f.Close()
				}
				return
			case lower == `\h` || lower == "help":
				printCLIHelp()
				continue
			case lower == `\dt`:
				// Show tables
				trimmed = "SHOW TABLES;"
				// Fall through to execute
			case strings.HasPrefix(lower, `\d `) || lower == `\d`:
				if lower == `\d` {
					trimmed = "SHOW TABLES;"
				} else {
					tableName := strings.TrimSpace(trimmed[3:])
					trimmed = "DESCRIBE " + tableName + ";"
				}
			case lower == `\timing`:
				showTiming = !showTiming
				if showTiming {
					fmt.Println("Timing is on.")
				} else {
					fmt.Println("Timing is off.")
				}
				continue
			case lower == `\x`:
				expandedMode = !expandedMode
				if expandedMode {
					fmt.Println("Expanded display is on.")
				} else {
					fmt.Println("Expanded display is off.")
				}
				continue
			case strings.HasPrefix(lower, `\format `):
				f := strings.TrimSpace(trimmed[8:])
				switch f {
				case "csv", "json", "table":
					outputFormat = f
					fmt.Printf("Output format is %s.\n", outputFormat)
				default:
					fmt.Println("Unknown format. Use: table, csv, json")
				}
				continue
			case strings.HasPrefix(lower, `\i `):
				filePath := strings.TrimSpace(trimmed[3:])
				executeFile(client, username, password, filePath, showTiming, outputWriter())
				continue
			case strings.HasPrefix(lower, `\o`):
				rest := strings.TrimSpace(trimmed[2:])
				if rest == "" {
					// Reset to stdout
					if outputFile != nil {
						outputFile.Close()
						outputFile = nil
					}
					fmt.Println("Output reset to stdout.")
				} else {
					if outputFile != nil {
						outputFile.Close()
					}
					f, err := os.Create(rest)
					if err != nil {
						fmt.Fprintf(os.Stderr, "Error: %v\n", err)
						continue
					}
					outputFile = f
					fmt.Printf("Output redirected to %s\n", rest)
				}
				continue
			case strings.HasPrefix(lower, `\! `):
				shellCmd := strings.TrimSpace(trimmed[3:])
				cmd := exec.Command("sh", "-c", shellCmd)
				cmd.Stdout = os.Stdout
				cmd.Stderr = os.Stderr
				cmd.Stdin = os.Stdin
				cmd.Run()
				continue
			case lower == `\c`:
				fmt.Printf("Connected to VecDB at %s\n", addr)
				continue
			case trimmed == "":
				continue
			}
		}

		if buf.Len() > 0 {
			buf.WriteByte(' ')
		}
		buf.WriteString(trimmed)

		if !strings.HasSuffix(trimmed, ";") {
			continue
		}

		sql := buf.String()
		buf.Reset()

		line.AppendHistory(sql)

		reqCtx := context.Background()
		if username != "" {
			reqCtx = metadata.AppendToOutgoingContext(reqCtx, "username", username, "password", password)
		}

		start := time.Now()
		resp, err := client.Execute(reqCtx, &proto.QueryRequest{Sql: sql})
		elapsed := time.Since(start)

		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}

		w := outputWriter()

		if resp.IsError {
			fmt.Fprintf(os.Stderr, "%s\n", resp.Result)
		} else {
			output := resp.Result
			if expandedMode && isSelectResult(output) {
				output = formatExpanded(output)
			} else if outputFormat == "csv" && isSelectResult(output) {
				output = formatCSV(output)
			} else if outputFormat == "json" && isSelectResult(output) {
				output = formatJSON(output)
			}
			// Pager: if output is long and going to terminal
			if w == os.Stdout && strings.Count(output, "\n") > terminalHeight()-2 {
				pipeToPage(output)
			} else {
				fmt.Fprintln(w, output)
			}
		}

		if showTiming {
			fmt.Fprintf(w, "Time: %.3f ms\n", float64(elapsed.Microseconds())/1000.0)
		}
	}

	// Save history on exit
	if f, err := os.Create(historyPath()); err == nil {
		line.WriteHistory(f)
		f.Close()
	}

	if outputFile != nil {
		outputFile.Close()
	}
}

func runBatchMode(client proto.VecDBClient, username, password string, r io.Reader) {
	scanner := bufio.NewScanner(r)
	var buf strings.Builder
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		if buf.Len() > 0 {
			buf.WriteByte(' ')
		}
		buf.WriteString(line)
		if !strings.HasSuffix(line, ";") {
			continue
		}
		sql := buf.String()
		buf.Reset()

		ctx := context.Background()
		if username != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "username", username, "password", password)
		}
		resp, err := client.Execute(ctx, &proto.QueryRequest{Sql: sql})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}
		if resp.IsError {
			fmt.Fprintf(os.Stderr, "%s\n", resp.Result)
		} else {
			fmt.Println(resp.Result)
		}
	}
}

func executeFile(client proto.VecDBClient, username, password, filePath string, showTiming bool, w io.Writer) {
	f, err := os.Open(filePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot open %s: %v\n", filePath, err)
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	var buf strings.Builder
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		if buf.Len() > 0 {
			buf.WriteByte(' ')
		}
		buf.WriteString(line)
		if !strings.HasSuffix(line, ";") {
			continue
		}
		sql := buf.String()
		buf.Reset()

		ctx := context.Background()
		if username != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "username", username, "password", password)
		}

		start := time.Now()
		resp, err := client.Execute(ctx, &proto.QueryRequest{Sql: sql})
		elapsed := time.Since(start)

		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}
		if resp.IsError {
			fmt.Fprintf(os.Stderr, "%s\n", resp.Result)
		} else {
			fmt.Fprintln(w, resp.Result)
		}
		if showTiming {
			fmt.Fprintf(w, "Time: %.3f ms\n", float64(elapsed.Microseconds())/1000.0)
		}
	}
}

// isSelectResult checks if the output looks like a table result (has header + separator)
func isSelectResult(output string) bool {
	lines := strings.SplitN(output, "\n", 3)
	return len(lines) >= 2 && strings.Contains(lines[1], "-+-")
}

// formatExpanded converts tabular output to vertical format
func formatExpanded(output string) string {
	lines := strings.Split(output, "\n")
	if len(lines) < 3 {
		return output
	}

	// Parse header
	headers := splitTableRow(lines[0])
	// Skip separator (lines[1])

	var result strings.Builder
	rowNum := 0
	for i := 2; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line, "(") {
			result.WriteString(line + "\n")
			continue
		}
		if line == "" {
			continue
		}
		rowNum++
		result.WriteString(fmt.Sprintf("-[ RECORD %d ]", rowNum))
		result.WriteString("\n")
		values := splitTableRow(line)
		maxHdr := 0
		for _, h := range headers {
			if len(h) > maxHdr {
				maxHdr = len(h)
			}
		}
		for j, h := range headers {
			val := ""
			if j < len(values) {
				val = values[j]
			}
			result.WriteString(fmt.Sprintf("%-*s | %s\n", maxHdr, h, val))
		}
	}
	return result.String()
}

// formatCSV converts tabular output to CSV
func formatCSV(output string) string {
	lines := strings.Split(output, "\n")
	if len(lines) < 3 {
		return output
	}

	headers := splitTableRow(lines[0])
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	w.Write(headers)
	for i := 2; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line, "(") || line == "" {
			continue
		}
		w.Write(splitTableRow(line))
	}
	w.Flush()
	return strings.TrimSpace(buf.String())
}

// formatJSON converts tabular output to JSON
func formatJSON(output string) string {
	lines := strings.Split(output, "\n")
	if len(lines) < 3 {
		return output
	}

	headers := splitTableRow(lines[0])
	var rows []map[string]string
	for i := 2; i < len(lines); i++ {
		line := lines[i]
		if strings.HasPrefix(line, "(") || line == "" {
			continue
		}
		values := splitTableRow(line)
		row := make(map[string]string)
		for j, h := range headers {
			if j < len(values) {
				row[h] = values[j]
			}
		}
		rows = append(rows, row)
	}
	b, _ := json.MarshalIndent(rows, "", "  ")
	return string(b)
}

// splitTableRow splits a pipe-delimited row into trimmed values
func splitTableRow(line string) []string {
	parts := strings.Split(line, " | ")
	var result []string
	for _, p := range parts {
		result = append(result, strings.TrimSpace(p))
	}
	return result
}

func terminalHeight() int {
	_, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || h <= 0 {
		return 40 // fallback
	}
	return h
}

func pipeToPage(output string) {
	pager := os.Getenv("PAGER")
	if pager == "" {
		pager = "less"
	}
	cmd := exec.Command(pager)
	cmd.Stdin = strings.NewReader(output)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		// Pager failed, just print directly
		fmt.Println(output)
	}
}

func printCLIHelp() {
	fmt.Println(`VecDB Interactive CLI

Commands:
  \q, quit, exit   Exit the CLI
  \h, help         Show this help
  \dt              List all tables (SHOW TABLES)
  \d <table>       Describe a table (DESCRIBE)
  \timing          Toggle query timing display
  \x               Toggle expanded (vertical) output
  \format <fmt>    Set output format: table, csv, json
  \i <file>        Execute SQL from a file
  \o [file]        Redirect output to file (no arg = reset to stdout)
  \! <cmd>         Execute a shell command
  \c               Show connection info

Usage:
  Type SQL statements terminated by a semicolon (;).
  Multi-line input is supported — keep typing until you end with ;
  Use up/down arrows to recall previous commands.
  Press Ctrl+C to cancel current query input.
  Press Tab for keyword completion.

Examples:
  vecdb> SELECT * FROM users WHERE age > 20;

Vector-native mode (requires api-key configured):
  vecdb> CREATE TABLE docs (id INT, content TEXT EMBED);
  vecdb> INSERT INTO docs VALUES (1, 'cats are friendly');
  vecdb> SELECT id, content FROM docs
      -> WHERE content SIMILAR TO 'pets and animals' LIMIT 5;

Manual vector mode:
  vecdb> CREATE TABLE items (id INT, embedding VECTOR(3));
  vecdb> INSERT INTO items VALUES (1, [0.1, 0.2, 0.3]);
  vecdb> SELECT * FROM items WHERE SIMILAR([0.1, 0.2, 0.3]) LIMIT 5;`)
}
