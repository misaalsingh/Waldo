package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vecdb/vecdb/sdk"
)

func main() {
	addr := flag.String("addr", "localhost:50051", "VecDB server address")
	flag.Parse()

	client, err := sdk.Connect(*addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect: %v\n", err)
		os.Exit(1)
	}
	defer client.Close()

	fmt.Printf("Connected to VecDB at %s\n", *addr)
	fmt.Println(`Type SQL terminated by ";", or \h for help.`)

	scanner := bufio.NewScanner(os.Stdin)
	var buf strings.Builder

	for {
		if buf.Len() == 0 {
			fmt.Print("vecdb> ")
		} else {
			fmt.Print("    -> ")
		}

		if !scanner.Scan() {
			// EOF (Ctrl-D)
			fmt.Println()
			break
		}

		line := scanner.Text()
		trimmed := strings.TrimSpace(line)

		if buf.Len() == 0 {
			switch strings.ToLower(trimmed) {
			case `\q`, "quit", "exit":
				fmt.Println("Bye!")
				return
			case `\h`, "help":
				printHelp()
				continue
			case "":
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

		result, err := client.Execute(sql)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}
		fmt.Println(result)
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "Read error: %v\n", err)
		os.Exit(1)
	}
}

func printHelp() {
	fmt.Println(`VecDB Interactive CLI

Commands:
  \q, quit, exit   Exit the CLI
  \h, help         Show this help

Usage:
  Type SQL statements terminated by a semicolon (;).
  Multi-line input is supported — keep typing until you end with ;

Examples:
  vecdb> SELECT * FROM users WHERE age > 20;

Vector-native mode (requires VECDB_OPENAI_API_KEY):
  vecdb> CREATE TABLE docs (id INT, content TEXT EMBED);
  vecdb> INSERT INTO docs VALUES (1, 'cats are friendly');
  vecdb> SELECT id, content FROM docs
      -> WHERE content SIMILAR TO 'pets and animals' LIMIT 5;

Manual vector mode:
  vecdb> CREATE TABLE items (id INT, embedding VECTOR(3));
  vecdb> INSERT INTO items VALUES (1, [0.1, 0.2, 0.3]);
  vecdb> SELECT * FROM items WHERE SIMILAR([0.1, 0.2, 0.3]) LIMIT 5;`)
}
