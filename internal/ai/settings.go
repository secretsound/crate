package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	configKey         = "ai.config"
	openAIKey         = "ai.secret.openai"
	anthropicKey      = "ai.secret.anthropic"
	providerOllama    = "ollama"
	providerOpenAI    = "openai"
	providerAnthropic = "anthropic"
)

// ErrDisabled means AI has not been turned on.
var ErrDisabled = errors.New("ai is off")

// ErrCloudRefused means local-only mode blocked a cloud provider.
var ErrCloudRefused = errors.New("local-only mode refuses cloud providers")

// Config is the public AI configuration. API keys are never included.
type Config struct {
	Enabled   bool            `json:"enabled"`
	LocalOnly bool            `json:"localOnly"`
	Provider  string          `json:"provider"`
	NeighborK int             `json:"neighborK"`
	Ollama    OllamaConfig    `json:"ollama"`
	OpenAI    OpenAIConfig    `json:"openai"`
	Anthropic AnthropicConfig `json:"anthropic"`
	// HasOpenAIKey and HasAnthropicKey report whether a secret is stored.
	HasOpenAIKey    bool `json:"hasOpenaiKey"`
	HasAnthropicKey bool `json:"hasAnthropicKey"`
	// VectorBackend is how embeddings are ranked: blob, sqlite-vec, or pgvector.
	VectorBackend string `json:"vectorBackend,omitempty"`
}

// OllamaConfig is a local Ollama server.
type OllamaConfig struct {
	BaseURL    string `json:"baseUrl"`
	Model      string `json:"model"`
	EmbedModel string `json:"embedModel"`
}

// OpenAIConfig is any OpenAI-compatible endpoint.
type OpenAIConfig struct {
	BaseURL    string `json:"baseUrl"`
	Model      string `json:"model"`
	EmbedModel string `json:"embedModel"`
}

// AnthropicConfig is the Anthropic Messages API. It has no embeddings.
type AnthropicConfig struct {
	Model string `json:"model"`
}

// DefaultConfig is used before anything is saved. AI is off.
func DefaultConfig() Config {
	return Config{
		Provider:  "",
		NeighborK: DefaultNeighborK,
		Ollama:    OllamaConfig{BaseURL: "http://127.0.0.1:11434"},
		OpenAI:    OpenAIConfig{BaseURL: "https://api.openai.com/v1"},
	}
}

func (c Config) normalized() Config {
	c.Provider = strings.TrimSpace(c.Provider)
	c.Ollama.BaseURL = strings.TrimSpace(c.Ollama.BaseURL)
	c.Ollama.Model = strings.TrimSpace(c.Ollama.Model)
	c.Ollama.EmbedModel = strings.TrimSpace(c.Ollama.EmbedModel)
	c.OpenAI.BaseURL = strings.TrimSpace(c.OpenAI.BaseURL)
	c.OpenAI.Model = strings.TrimSpace(c.OpenAI.Model)
	c.OpenAI.EmbedModel = strings.TrimSpace(c.OpenAI.EmbedModel)
	c.Anthropic.Model = strings.TrimSpace(c.Anthropic.Model)
	if c.Ollama.BaseURL == "" {
		c.Ollama.BaseURL = "http://127.0.0.1:11434"
	}
	if c.OpenAI.BaseURL == "" {
		c.OpenAI.BaseURL = "https://api.openai.com/v1"
	}
	if c.NeighborK < 1 {
		c.NeighborK = DefaultNeighborK
	}
	if c.NeighborK > 32 {
		c.NeighborK = 32
	}
	c.HasOpenAIKey = false
	c.HasAnthropicKey = false
	c.VectorBackend = ""
	return c
}

// Validate checks a configuration that is about to be saved or used.
func (c Config) Validate() error {
	c = c.normalized()
	switch c.Provider {
	case "", providerOllama, providerOpenAI, providerAnthropic:
	default:
		return fmt.Errorf("provider must be ollama, openai, or anthropic")
	}
	if c.Enabled && c.Provider == "" {
		return fmt.Errorf("choose a provider before turning AI on")
	}
	if err := c.checkLocal(); err != nil {
		return err
	}
	return nil
}

// checkLocal refuses cloud endpoints while local-only mode is on.
func (c Config) checkLocal() error {
	if !c.LocalOnly {
		return nil
	}
	if c.Provider == providerAnthropic {
		return ErrCloudRefused
	}
	if c.Provider == providerOpenAI && !IsLocalURL(c.OpenAI.BaseURL) {
		return ErrCloudRefused
	}
	if c.Provider == providerOllama && !IsLocalURL(c.Ollama.BaseURL) {
		return ErrCloudRefused
	}
	// An embedding fallback must also stay on a local address.
	if c.OpenAI.EmbedModel != "" && c.Provider != providerOpenAI && !IsLocalURL(c.OpenAI.BaseURL) {
		return ErrCloudRefused
	}
	return nil
}

func (s *Service) LoadConfig(ctx context.Context) (Config, error) {
	cfg := DefaultConfig()
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return cfg, err
	}
	if raw, ok := all[configKey]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("ai config: %w", err)
		}
	}
	cfg = cfg.normalized()
	cfg.HasOpenAIKey = len(s.secret(all, openAIKey)) > 0
	cfg.HasAnthropicKey = len(s.secret(all, anthropicKey)) > 0
	if s.st != nil {
		cfg.VectorBackend = s.st.VectorBackend(ctx)
	}
	return cfg, nil
}

// SaveConfig stores the public configuration and, when a key is non-empty,
// replaces the encrypted API key. An empty key leaves the stored secret.
func (s *Service) SaveConfig(ctx context.Context, cfg Config, openaiKey, anthropicKey string) error {
	cfg = cfg.normalized()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if cfg.Enabled {
		if err := s.requireReady(ctx, cfg, openaiKey, anthropicKey); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	patch := map[string]json.RawMessage{configKey: raw}
	if strings.TrimSpace(openaiKey) != "" {
		sealed, err := s.seal(openaiKey)
		if err != nil {
			return err
		}
		patch[openAIKey] = sealed
	}
	if strings.TrimSpace(anthropicKey) != "" {
		sealed, err := s.seal(anthropicKey)
		if err != nil {
			return err
		}
		patch[anthropicKey] = sealed
	}
	before, _ := s.LoadConfig(ctx)
	if err := s.st.PatchSettings(ctx, patch); err != nil {
		return err
	}
	if cfg.Enabled && embedIdentity(before) != embedIdentity(cfg) {
		s.requeueEmbeds(ctx)
	}
	return nil
}

func embedIdentity(c Config) string {
	switch c.Provider {
	case providerOllama:
		model := c.Ollama.EmbedModel
		if model == "" {
			model = c.Ollama.Model
		}
		return "ollama|" + c.Ollama.BaseURL + "|" + model
	case providerOpenAI:
		return "openai|" + c.OpenAI.BaseURL + "|" + c.OpenAI.EmbedModel
	default:
		if c.Ollama.EmbedModel != "" {
			return "ollama|" + c.Ollama.BaseURL + "|" + c.Ollama.EmbedModel
		}
		return "openai|" + c.OpenAI.BaseURL + "|" + c.OpenAI.EmbedModel
	}
}

func (s *Service) requeueEmbeds(ctx context.Context) {
	ids, err := s.st.ListEmbeddableDocuments(ctx)
	if err != nil {
		s.log.Warn("requeue embeddings", "err", err)
		return
	}
	for _, id := range ids {
		s.enqueue(ctx, JobEmbed, id)
	}
}

func (s *Service) requireReady(ctx context.Context, cfg Config, openaiKey, anthropicKey string) error {
	switch cfg.Provider {
	case providerOllama:
		if cfg.Ollama.Model == "" {
			return fmt.Errorf("ollama model is required")
		}
	case providerOpenAI:
		if cfg.OpenAI.Model == "" {
			return fmt.Errorf("model is required")
		}
		if strings.TrimSpace(openaiKey) == "" && !s.hasSecret(ctx, openAIKey) && needsKey(cfg.OpenAI.BaseURL) {
			return fmt.Errorf("API key is required")
		}
	case providerAnthropic:
		if cfg.Anthropic.Model == "" {
			return fmt.Errorf("model is required")
		}
		if strings.TrimSpace(anthropicKey) == "" && !s.hasSecret(ctx, anthropicKey) {
			return fmt.Errorf("API key is required")
		}
	}
	return nil
}

// needsKey is false for local OpenAI-compatible servers that often have no key.
func needsKey(base string) bool { return !IsLocalURL(base) }

func (s *Service) seal(plain string) (json.RawMessage, error) {
	if s.box == nil {
		return nil, errors.New("secret key is not available")
	}
	sealed, err := s.box.Seal([]byte(strings.TrimSpace(plain)))
	if err != nil {
		return nil, err
	}
	return json.Marshal(sealed)
}

func (s *Service) secret(all map[string]json.RawMessage, key string) string {
	raw, ok := all[key]
	if !ok || s.box == nil {
		return ""
	}
	var sealed string
	if json.Unmarshal(raw, &sealed) != nil || sealed == "" {
		return ""
	}
	plain, err := s.box.Open(sealed)
	if err != nil {
		return ""
	}
	return string(plain)
}

func (s *Service) hasSecret(ctx context.Context, key string) bool {
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return false
	}
	return s.secret(all, key) != ""
}

func (s *Service) chatter(ctx context.Context) (Provider, Config, error) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, cfg, err
	}
	if !cfg.Enabled {
		return nil, cfg, ErrDisabled
	}
	if err := cfg.checkLocal(); err != nil {
		return nil, cfg, err
	}
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return nil, cfg, err
	}
	p, err := s.provider(cfg, all)
	return p, cfg, err
}

func (s *Service) provider(cfg Config, all map[string]json.RawMessage) (Provider, error) {
	switch cfg.Provider {
	case providerOllama:
		if cfg.Ollama.Model == "" {
			return nil, fmt.Errorf("ollama model is not set")
		}
		return Ollama{BaseURL: cfg.Ollama.BaseURL, Model: cfg.Ollama.Model, Client: s.http}, nil
	case providerOpenAI:
		if cfg.OpenAI.Model == "" {
			return nil, fmt.Errorf("model is not set")
		}
		return OpenAI{BaseURL: cfg.OpenAI.BaseURL, APIKey: s.secret(all, openAIKey), Model: cfg.OpenAI.Model, Client: s.http}, nil
	case providerAnthropic:
		if cfg.Anthropic.Model == "" {
			return nil, fmt.Errorf("model is not set")
		}
		return Anthropic{APIKey: s.secret(all, anthropicKey), Model: cfg.Anthropic.Model, Client: s.http}, nil
	default:
		return nil, ErrDisabled
	}
}

// embedder returns a provider that can embed, and the embedding model name.
// Anthropic has no embeddings API, so an Ollama or OpenAI embedding model is
// used when one is configured.
func (s *Service) embedder(ctx context.Context) (Provider, string, error) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, "", err
	}
	if !cfg.Enabled {
		return nil, "", ErrDisabled
	}
	if err := cfg.checkLocal(); err != nil {
		return nil, "", err
	}
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	switch cfg.Provider {
	case providerOllama:
		model := cfg.Ollama.EmbedModel
		if model == "" {
			model = cfg.Ollama.Model
		}
		if model == "" {
			return nil, "", ErrNoEmbeddings
		}
		return Ollama{BaseURL: cfg.Ollama.BaseURL, Model: cfg.Ollama.Model, Client: s.http}, model, nil
	case providerOpenAI:
		if cfg.OpenAI.EmbedModel == "" {
			return nil, "", ErrNoEmbeddings
		}
		return OpenAI{BaseURL: cfg.OpenAI.BaseURL, APIKey: s.secret(all, openAIKey), Model: cfg.OpenAI.Model, Client: s.http}, cfg.OpenAI.EmbedModel, nil
	}
	// Chat provider cannot embed. Prefer a local Ollama embed model, then OpenAI.
	if cfg.Ollama.EmbedModel != "" && IsLocalURL(cfg.Ollama.BaseURL) {
		return Ollama{BaseURL: cfg.Ollama.BaseURL, Model: cfg.Ollama.EmbedModel, Client: s.http}, cfg.Ollama.EmbedModel, nil
	}
	if cfg.OpenAI.EmbedModel != "" && (!cfg.LocalOnly || IsLocalURL(cfg.OpenAI.BaseURL)) {
		return OpenAI{BaseURL: cfg.OpenAI.BaseURL, APIKey: s.secret(all, openAIKey), Model: cfg.OpenAI.EmbedModel, Client: s.http}, cfg.OpenAI.EmbedModel, nil
	}
	return nil, "", ErrNoEmbeddings
}
