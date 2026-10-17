package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "server":
		runServer(args)
	case "cli":
		runCLI()
	case "tui":
		runTUI()
	case "config":
		runConfig(args)
	case "user":
		runUser(args)
	case "model":
		runModel(args)
	case "import":
		runImport(args)
	case "cluster":
		runCluster(args)
	case "coordinator":
		runCoordinator(args)
	case "build":
		runBuild()
	case "version":
		runVersion()
	case "help", "--help", "-h":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Printf(`waldo v%s — VecDB command-line tool

Usage:
  waldo <command> [args...]

Commands:
  server start [-d]           Start the VecDB gRPC server (-d for background)
  cli                         Launch the interactive SQL REPL
  tui                         Launch the terminal UI (interactive explorer)
  config set <key> <value>    Set a configuration value
  config get <key>            Get a configuration value
  config list                 List all configuration values
  user create <username>      Create a new user (prompts for password)
  user delete <username>      Delete a user
  user list                   List all users
  model register              Register an embedding model (interactive)
  model remove <name>         Remove a registered model
  model list                  List all registered models
  model default <name>        Set the default embedding model
  import <file> [flags]       Import CSV/JSON data into a table
  cluster init <num_shards>   Initialize a sharded cluster
  cluster status              Show cluster shard status
  coordinator init <shards>   Create coordinator config
  coordinator start [--port]  Start the coordinator proxy (default port: 50050)
  coordinator status          Check connectivity to all nodes
  build                       Build the C++ engine (cmake --build build)
  version                     Print version information

Configuration keys:
  api-key    OpenAI API key (env: VECDB_OPENAI_API_KEY)
  port       Server port (env: VECDB_PORT, default: 50051)
  host       Server host (default: localhost)

Files:
  ~/.waldo/config.yaml        Configuration file
  ~/.waldo/users.yaml         User credentials (bcrypt hashed)
  ~/.waldo/models.yaml        Registered embedding models
`, Version)
}
