package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type modelEntry struct {
	Name       string `yaml:"name"`
	Provider   string `yaml:"provider"`
	Model      string `yaml:"model"`
	Dimensions int    `yaml:"dimensions"`
	APIKey     string `yaml:"api-key,omitempty"`
	Endpoint   string `yaml:"endpoint,omitempty"`
}

type modelsFile struct {
	Models  []modelEntry `yaml:"models"`
	Default string       `yaml:"default"`
}

func modelsPath() string {
	return filepath.Join(waldoDir(), "models.yaml")
}

func loadModels() *modelsFile {
	data, err := os.ReadFile(modelsPath())
	if err != nil {
		return &modelsFile{}
	}
	var mf modelsFile
	if err := yaml.Unmarshal(data, &mf); err != nil {
		fmt.Fprintf(os.Stderr, "Error: invalid models.yaml: %v\n", err)
		os.Exit(1)
	}
	return &mf
}

func saveModels(mf *modelsFile) {
	ensureWaldoDir()
	data, err := yaml.Marshal(mf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot marshal models: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(modelsPath(), data, 0600); err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot write models.yaml: %v\n", err)
		os.Exit(1)
	}
}

func prompt(reader *bufio.Reader, label string) string {
	fmt.Printf("%s: ", label)
	line, _ := reader.ReadString('\n')
	return strings.TrimSpace(line)
}

func runModelRegister() {
	reader := bufio.NewReader(os.Stdin)

	name := prompt(reader, "Model name (e.g. openai-small)")
	if name == "" {
		fmt.Fprintln(os.Stderr, "Error: name cannot be empty")
		os.Exit(1)
	}

	provider := prompt(reader, "Provider (openai or ollama)")
	if provider != "openai" && provider != "ollama" {
		fmt.Fprintf(os.Stderr, "Error: unsupported provider %q (must be openai or ollama)\n", provider)
		os.Exit(1)
	}

	model := prompt(reader, "Model identifier (e.g. text-embedding-3-small)")
	if model == "" {
		fmt.Fprintln(os.Stderr, "Error: model identifier cannot be empty")
		os.Exit(1)
	}

	dimsStr := prompt(reader, "Dimensions")
	dims, err := strconv.Atoi(dimsStr)
	if err != nil || dims <= 0 {
		fmt.Fprintln(os.Stderr, "Error: dimensions must be a positive integer")
		os.Exit(1)
	}

	entry := modelEntry{
		Name:       name,
		Provider:   provider,
		Model:      model,
		Dimensions: dims,
	}

	switch provider {
	case "openai":
		apiKey := prompt(reader, "API key")
		if apiKey == "" {
			fmt.Fprintln(os.Stderr, "Error: API key cannot be empty for OpenAI")
			os.Exit(1)
		}
		entry.APIKey = apiKey
	case "ollama":
		endpoint := prompt(reader, "Endpoint (default: http://localhost:11434)")
		if endpoint == "" {
			endpoint = "http://localhost:11434"
		}
		entry.Endpoint = endpoint
	}

	mf := loadModels()

	// Replace existing entry with same name
	replaced := false
	for i, m := range mf.Models {
		if m.Name == name {
			mf.Models[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		mf.Models = append(mf.Models, entry)
	}

	// Auto-set default if this is the first model
	if mf.Default == "" {
		mf.Default = name
	}

	saveModels(mf)
	if replaced {
		fmt.Printf("Model %q updated.\n", name)
	} else {
		fmt.Printf("Model %q registered.\n", name)
	}
}

func runModelRemove(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo model remove <name>")
		os.Exit(1)
	}
	name := args[0]
	mf := loadModels()

	found := false
	for i, m := range mf.Models {
		if m.Name == name {
			mf.Models = append(mf.Models[:i], mf.Models[i+1:]...)
			found = true
			break
		}
	}
	if !found {
		fmt.Fprintf(os.Stderr, "Error: model %q not found\n", name)
		os.Exit(1)
	}

	if mf.Default == name {
		mf.Default = ""
		if len(mf.Models) > 0 {
			mf.Default = mf.Models[0].Name
		}
	}

	saveModels(mf)
	fmt.Printf("Model %q removed.\n", name)
}

func runModelList() {
	mf := loadModels()
	if len(mf.Models) == 0 {
		fmt.Println("No models registered. Use 'waldo model register'.")
		return
	}
	for _, m := range mf.Models {
		def := ""
		if m.Name == mf.Default {
			def = " (default)"
		}
		apiKeyDisplay := ""
		if m.APIKey != "" {
			if len(m.APIKey) > 8 {
				apiKeyDisplay = m.APIKey[:4] + "..." + m.APIKey[len(m.APIKey)-4:]
			} else {
				apiKeyDisplay = "****"
			}
			apiKeyDisplay = ", api-key: " + apiKeyDisplay
		}
		endpointDisplay := ""
		if m.Endpoint != "" {
			endpointDisplay = ", endpoint: " + m.Endpoint
		}
		fmt.Printf("  %s  provider: %s, model: %s, dims: %d%s%s%s\n",
			m.Name, m.Provider, m.Model, m.Dimensions, apiKeyDisplay, endpointDisplay, def)
	}
}

func runModelDefault(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "Usage: waldo model default <name>")
		os.Exit(1)
	}
	name := args[0]
	mf := loadModels()

	found := false
	for _, m := range mf.Models {
		if m.Name == name {
			found = true
			break
		}
	}
	if !found {
		fmt.Fprintf(os.Stderr, "Error: model %q not found\n", name)
		os.Exit(1)
	}

	mf.Default = name
	saveModels(mf)
	fmt.Printf("Default model set to %q.\n", name)
}

func runModel(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: waldo model <register|remove|list|default> [args...]")
		os.Exit(1)
	}
	switch args[0] {
	case "register":
		runModelRegister()
	case "remove":
		runModelRemove(args[1:])
	case "list":
		runModelList()
	case "default":
		runModelDefault(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown model command: %s\nUsage: waldo model <register|remove|list|default>\n", args[0])
		os.Exit(1)
	}
}
