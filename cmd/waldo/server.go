package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
)

func runServer(args []string) {
	if len(args) == 0 || args[0] != "start" {
		fmt.Fprintln(os.Stderr, "Usage: waldo server start [-d]")
		os.Exit(1)
	}

	daemonize := false
	for _, a := range args[1:] {
		if a == "-d" || a == "--daemon" {
			daemonize = true
		}
	}

	if daemonize {
		runServerDaemon()
		return
	}

	runServerForeground()
}

// findServerBinary looks for a pre-built vecdb-server binary.
// Priority: VECDB_SERVER_BIN env var > vecdb-server on PATH.
// Returns empty string if no binary is found (falls back to go run).
func findServerBinary() string {
	if bin := os.Getenv("VECDB_SERVER_BIN"); bin != "" {
		if _, err := os.Stat(bin); err == nil {
			return bin
		}
	}
	if path, err := exec.LookPath("vecdb-server"); err == nil {
		return path
	}
	return ""
}

func runServerForeground() {
	port := GetConfigValue("port")
	if port == "" {
		port = "50051"
	}
	apiKey := GetConfigValue("api-key")

	var cmd *exec.Cmd

	if serverBin := findServerBinary(); serverBin != "" {
		// Use pre-built binary (Docker / production)
		cmd = exec.Command(serverBin)
	} else {
		// Fall back to go run for local development
		root, err := findProjectRoot()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		cmd = exec.Command("go", "run", "./server/")
		cmd.Dir = root

		// Set library path (only needed for local dev)
		libDir := filepath.Join(root, "build", "lib")
		if _, statErr := os.Stat(libDir); statErr == nil {
			var envVar string
			switch runtime.GOOS {
			case "darwin":
				envVar = "DYLD_LIBRARY_PATH"
			default:
				envVar = "LD_LIBRARY_PATH"
			}
			current := os.Getenv(envVar)
			if current == "" {
				cmd.Env = append(os.Environ(), envVar+"="+libDir)
			} else {
				cmd.Env = append(os.Environ(), envVar+"="+libDir+":"+current)
			}
		}
	}

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	// Set up environment (append to existing if not already set)
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "VECDB_PORT="+port)
	if apiKey != "" {
		cmd.Env = append(cmd.Env, "VECDB_OPENAI_API_KEY="+apiKey)
	}

	// Always pass user store path so the server can load auth
	cmd.Env = append(cmd.Env, "WALDO_USERS_PATH="+usersPath())

	// Pass data directory for WAL persistence
	cmd.Env = append(cmd.Env, "WALDO_DATA_DIR="+filepath.Join(waldoDir(), "data"))

	// Pass models registry path
	cmd.Env = append(cmd.Env, "WALDO_MODELS_PATH="+modelsPath())

	// Pass cluster config path
	clusterCfg := clusterConfigPath()
	cmd.Env = append(cmd.Env, "WALDO_CLUSTER_CONFIG="+clusterCfg)

	// Pass TLS config
	if tlsCert := GetConfigValue("tls-cert"); tlsCert != "" {
		cmd.Env = append(cmd.Env, "VECDB_TLS_CERT="+tlsCert)
	}
	if tlsKey := GetConfigValue("tls-key"); tlsKey != "" {
		cmd.Env = append(cmd.Env, "VECDB_TLS_KEY="+tlsKey)
	}

	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Server exited: %v\n", err)
		os.Exit(1)
	}
}

func runServerDaemon() {
	root, err := findProjectRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Re-exec waldo server start in background
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot find executable: %v\n", err)
		os.Exit(1)
	}

	cmd := exec.Command(exe, "server", "start")
	cmd.Dir = root
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to start daemon: %v\n", err)
		os.Exit(1)
	}

	pid := cmd.Process.Pid

	ensureWaldoDir()
	pidPath := filepath.Join(waldoDir(), "server.pid")
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(pid)), 0600); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not write PID file: %v\n", err)
	}

	fmt.Printf("vecdb server started in background (pid %d)\n", pid)
}
