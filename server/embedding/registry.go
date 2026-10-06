package embedding

import (
	"fmt"
	"os"
	"sync"

	"gopkg.in/yaml.v3"
)

// ModelConfig describes a registered embedding model.
type ModelConfig struct {
	Name       string `yaml:"name"`
	Provider   string `yaml:"provider"`
	Model      string `yaml:"model"`
	Dimensions int    `yaml:"dimensions"`
	APIKey     string `yaml:"api-key,omitempty"`
	Endpoint   string `yaml:"endpoint,omitempty"`
}

type modelsFile struct {
	Models  []ModelConfig `yaml:"models"`
	Default string        `yaml:"default"`
}

// Registry manages embedding models and lazily creates embedders.
type Registry struct {
	mu          sync.Mutex
	models      map[string]ModelConfig
	embedders   map[string]Embedder
	defaultName string
}

// LoadRegistry reads a models.yaml file and returns a Registry.
func LoadRegistry(path string) (*Registry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read models file: %w", err)
	}

	var mf modelsFile
	if err := yaml.Unmarshal(data, &mf); err != nil {
		return nil, fmt.Errorf("parse models file: %w", err)
	}

	r := &Registry{
		models:      make(map[string]ModelConfig),
		embedders:   make(map[string]Embedder),
		defaultName: mf.Default,
	}

	for _, m := range mf.Models {
		r.models[m.Name] = m
	}

	return r, nil
}

// NewRegistryFromConfig creates a single-model registry for backward compatibility.
// Used when no models.yaml exists but a legacy API key is configured.
func NewRegistryFromConfig(apiKey string) *Registry {
	r := &Registry{
		models:      make(map[string]ModelConfig),
		embedders:   make(map[string]Embedder),
		defaultName: "openai-default",
	}
	r.models["openai-default"] = ModelConfig{
		Name:       "openai-default",
		Provider:   "openai",
		Model:      "text-embedding-3-small",
		Dimensions: 1536,
		APIKey:     apiKey,
	}
	return r
}

// Get returns an embedder for the named model, creating it on first use.
func (r *Registry) Get(name string) (Embedder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if emb, ok := r.embedders[name]; ok {
		return emb, nil
	}

	cfg, ok := r.models[name]
	if !ok {
		return nil, fmt.Errorf("unknown model: %q", name)
	}

	emb, err := createEmbedder(cfg)
	if err != nil {
		return nil, err
	}

	r.embedders[name] = emb
	return emb, nil
}

// Default returns the embedder for the default model.
func (r *Registry) Default() (Embedder, error) {
	if r.defaultName == "" {
		return nil, fmt.Errorf("no default model configured")
	}
	return r.Get(r.defaultName)
}

// DefaultName returns the name of the default model.
func (r *Registry) DefaultName() string {
	return r.defaultName
}

// List returns all registered model configs.
func (r *Registry) List() []ModelConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]ModelConfig, 0, len(r.models))
	for _, m := range r.models {
		result = append(result, m)
	}
	return result
}

// DimensionsFor returns the dimensions for a named model without creating an embedder.
func (r *Registry) DimensionsFor(name string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cfg, ok := r.models[name]
	if !ok {
		return 0, fmt.Errorf("unknown model: %q", name)
	}
	return cfg.Dimensions, nil
}

// NewTestRegistry creates a registry with a single model backed by the given embedder.
// Intended for use in tests.
func NewTestRegistry(name string, emb Embedder) *Registry {
	return &Registry{
		models: map[string]ModelConfig{
			name: {
				Name:       name,
				Dimensions: emb.Dimensions(),
			},
		},
		embedders:   map[string]Embedder{name: emb},
		defaultName: name,
	}
}

func createEmbedder(cfg ModelConfig) (Embedder, error) {
	switch cfg.Provider {
	case "openai":
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("model %q (openai) requires an api-key", cfg.Name)
		}
		return NewOpenAIEmbedder(cfg.APIKey, cfg.Model, cfg.Dimensions), nil
	case "ollama":
		endpoint := cfg.Endpoint
		if endpoint == "" {
			endpoint = "http://localhost:11434"
		}
		return NewOllamaEmbedder(endpoint, cfg.Model, cfg.Dimensions), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %q", cfg.Provider)
	}
}
