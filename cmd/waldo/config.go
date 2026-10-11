package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

func waldoDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot determine home directory: %v\n", err)
		os.Exit(1)
	}
	return filepath.Join(home, ".waldo")
}

func configPath() string {
	return filepath.Join(waldoDir(), "config.yaml")
}

func ensureWaldoDir() {
	dir := waldoDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot create %s: %v\n", dir, err)
		os.Exit(1)
	}
}

// LoadConfig reads ~/.waldo/config.yaml into a map.
// Returns an empty map if the file doesn't exist.
func LoadConfig() map[string]string {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return make(map[string]string)
	}
	cfg := make(map[string]string)
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Error: invalid config.yaml: %v\n", err)
		os.Exit(1)
	}
	if cfg == nil {
		cfg = make(map[string]string)
	}
	return cfg
}

func saveConfig(cfg map[string]string) {
	ensureWaldoDir()
	data, err := yaml.Marshal(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot marshal config: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(configPath(), data, 0600); err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot write config.yaml: %v\n", err)
		os.Exit(1)
	}
}

// GetConfigValue returns a config value with env var override.
// Env var mapping: "api-key" -> VECDB_OPENAI_API_KEY, "port" -> VECDB_PORT.
func GetConfigValue(key string) string {
	envKey := configEnvVar(key)
	if envKey != "" {
		if v := os.Getenv(envKey); v != "" {
			return v
		}
	}
	cfg := LoadConfig()
	return cfg[key]
}

func configEnvVar(key string) string {
	switch key {
	case "api-key":
		return "VECDB_OPENAI_API_KEY"
	case "port":
		return "VECDB_PORT"
	case "tls-cert":
		return "VECDB_TLS_CERT"
	case "tls-key":
		return "VECDB_TLS_KEY"
	default:
		return ""
	}
}

func runConfigSet(args []string) {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: waldo config set <key> <value>")
		os.Exit(1)
	}
	key, value := args[0], args[1]
	cfg := LoadConfig()
	cfg[key] = value
	saveConfig(cfg)
	fmt.Printf("%s = %s\n", key, value)
}

func runConfigGet(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo config get <key>")
		os.Exit(1)
	}
	key := args[0]
	value := GetConfigValue(key)
	if value == "" {
		fmt.Printf("%s is not set\n", key)
	} else {
		// Mask api-key values
		if key == "api-key" {
			if len(value) > 8 {
				value = value[:4] + "..." + value[len(value)-4:]
			} else {
				value = "****"
			}
		}
		fmt.Printf("%s = %s\n", key, value)
	}
}

func runConfigList() {
	cfg := LoadConfig()
	if len(cfg) == 0 {
		fmt.Println("No configuration set. Use 'waldo config set <key> <value>'.")
		return
	}
	keys := make([]string, 0, len(cfg))
	for k := range cfg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := cfg[k]
		if k == "api-key" {
			if len(v) > 8 {
				v = v[:4] + "..." + v[len(v)-4:]
			} else {
				v = "****"
			}
		}
		fmt.Printf("%s = %s\n", k, v)
	}
}

func runConfig(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: waldo config <set|get|list> [args...]")
		os.Exit(1)
	}
	switch args[0] {
	case "set":
		runConfigSet(args[1:])
	case "get":
		runConfigGet(args[1:])
	case "list":
		runConfigList()
	default:
		fmt.Fprintf(os.Stderr, "Unknown config command: %s\nUsage: waldo config <set|get|list>\n", args[0])
		os.Exit(1)
	}
}
