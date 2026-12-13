package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	configKey     = "ai.config"
	configVersion = 2

	// Legacy single-provider secret slots (before the two model roles).
	legacyOpenAIKey    = "ai.secret.openai"
	legacyAnthropicKey = "ai.secret.anthropic"

	providerOllama    = "ollama"
	providerOpenAI    = "openai"
	providerAnthropic = "anthropic"

	// RoleEmbedding is the small, fast model used for search and matching.
	RoleEmbedding = "embedding"
	// RoleLanguage is the chat model used for Ask, extraction and fallback.
	RoleLanguage = "language"

	defaultOllamaURL = "http://127.0.0.1:11434"
	defaultOpenAIURL = "https://api.openai.com/v1"
)

// ErrDisabled means AI has not been turned on.
var ErrDisabled = errors.New("ai is off")

// ErrNoLanguage means no language (chat) model is configured.
var ErrNoLanguage = errors.New("no language model is configured")

// ErrCloudRefused means local-only mode blocked a cloud provider.
var ErrCloudRefused = errors.New("local-only mode refuses cloud providers")

// Role is one model's provider settings. The API key is write-only: it is
// accepted on save, encrypted, and never returned (HasKey reports it).
type Role struct {
	// Provider is "", "ollama", "openai" (any OpenAI-compatible server) or
	// "anthropic". Anthropic is not available for the embedding role.
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey,omitempty"`
	HasKey   bool   `json:"hasKey"`
}

// Configured reports whether the role has a provider chosen.
func (r Role) Configured() bool { return r.Provider != "" }

// MatchTargets selects which kinds of option are classified automatically.
type MatchTargets struct {
	Tags     bool `json:"tags"`
	Entities bool `json:"entities"`
	Senders  bool `json:"senders"`
	Kinds    bool `json:"kinds"`
	Folders  bool `json:"folders"`
}

// Matching tunes the automatic classification pipeline.
type Matching struct {
	// AutoApplyThreshold: scores at or above this are applied without asking.
	AutoApplyThreshold float64 `json:"autoApplyThreshold"`
	// SuggestThreshold: scores from here up to AutoApplyThreshold become
	// pending suggestions. Below it, the language model is asked (if allowed).
	SuggestThreshold float64      `json:"suggestThreshold"`
	Targets          MatchTargets `json:"targets"`
	// AllowCreateNew lets the language model propose options that do not
	// exist yet. They are suggestions only and are never created unprompted.
	AllowCreateNew bool `json:"allowCreateNew"`
	// UseLanguageModel asks the language model when embeddings are unsure.
	UseLanguageModel bool `json:"useLanguageModel"`
	// MaxCandidates is how many existing options are sent to the language model.
	MaxCandidates int `json:"maxCandidates"`
}

// Default matching values.
const (
	DefaultAutoApply     = 0.82
	DefaultSuggest       = 0.60
	DefaultMaxCandidates = 8
)

// DefaultMatching is used until an administrator changes it.
func DefaultMatching() Matching {
	return Matching{
		AutoApplyThreshold: DefaultAutoApply,
		SuggestThreshold:   DefaultSuggest,
		Targets:            MatchTargets{Tags: true, Entities: true, Senders: true, Kinds: true, Folders: false},
		AllowCreateNew:     true,
		UseLanguageModel:   true,
		MaxCandidates:      DefaultMaxCandidates,
	}
}

// Config is the public AI configuration. API keys are never included.
type Config struct {
	Enabled   bool `json:"enabled"`
	LocalOnly bool `json:"localOnly"`
	// Embedding is the "matching model": semantic search, the similarity
	// graph, and automatic matching of tags, entities, senders, kinds, folders.
	Embedding Role `json:"embedding"`
	// Language is the "assistant model": Ask, metadata extraction, and the
	// fallback when matching is unsure.
	Language  Role     `json:"language"`
	Matching  Matching `json:"matching"`
	NeighborK int      `json:"neighborK"`
	// VectorBackend is how embeddings are ranked: blob, sqlite-vec, or pgvector.
	VectorBackend string `json:"vectorBackend,omitempty"`
}

// stored is the persisted form; Version marks the two-role shape.
type stored struct {
	Version int `json:"version"`
	Config
}

// DefaultConfig is used before anything is saved. AI is off.
func DefaultConfig() Config {
	return Config{
		Matching:  DefaultMatching(),
		NeighborK: DefaultNeighborK,
	}
}

func (r Role) normalized() Role {
	r.Provider = strings.ToLower(strings.TrimSpace(r.Provider))
	r.BaseURL = strings.TrimSpace(r.BaseURL)
	r.Model = strings.TrimSpace(r.Model)
	r.APIKey = strings.TrimSpace(r.APIKey)
	r.HasKey = false
	switch r.Provider {
	case providerOllama:
		if r.BaseURL == "" {
			r.BaseURL = defaultOllamaURL
		}
	case providerOpenAI:
		if r.BaseURL == "" {
			r.BaseURL = defaultOpenAIURL
		}
	case providerAnthropic:
		r.BaseURL = ""
	}
	return r
}

func (m Matching) normalized() Matching {
	if m.MaxCandidates < 1 {
		m.MaxCandidates = DefaultMaxCandidates
	}
	if m.MaxCandidates > 30 {
		m.MaxCandidates = 30
	}
	return m
}

func (c Config) normalized() Config {
	c.Embedding = c.Embedding.normalized()
	c.Language = c.Language.normalized()
	c.Matching = c.Matching.normalized()
	if c.NeighborK < 1 {
		c.NeighborK = DefaultNeighborK
	}
	if c.NeighborK > 32 {
		c.NeighborK = 32
	}
	c.VectorBackend = ""
	return c
}

// Validate checks a configuration that is about to be saved or used.
func (c Config) Validate() error {
	c = c.normalized()
	switch c.Language.Provider {
	case "", providerOllama, providerOpenAI, providerAnthropic:
	default:
		return fmt.Errorf("language provider must be ollama, openai, or anthropic")
	}
	switch c.Embedding.Provider {
	case "", providerOllama, providerOpenAI:
	case providerAnthropic:
		return fmt.Errorf("anthropic does not create embeddings; choose ollama or an OpenAI-compatible server for the matching model")
	default:
		return fmt.Errorf("embedding provider must be ollama or openai")
	}
	if c.Enabled && !c.Embedding.Configured() && !c.Language.Configured() {
		return fmt.Errorf("choose a model before turning AI on")
	}
	m := c.Matching
	if m.AutoApplyThreshold < 0 || m.AutoApplyThreshold > 1 || m.SuggestThreshold < 0 || m.SuggestThreshold > 1 {
		return fmt.Errorf("thresholds must be between 0 and 1")
	}
	if m.SuggestThreshold > m.AutoApplyThreshold {
		return fmt.Errorf("the suggest threshold cannot be above the auto-apply threshold")
	}
	return c.checkLocal()
}

func (r Role) checkLocal() error {
	switch r.Provider {
	case providerAnthropic:
		return ErrCloudRefused
	case providerOpenAI, providerOllama:
		if !IsLocalURL(r.BaseURL) {
			return ErrCloudRefused
		}
	}
	return nil
}

// checkLocal refuses cloud endpoints while local-only mode is on.
func (c Config) checkLocal() error {
	if !c.LocalOnly {
		return nil
	}
	if err := c.Embedding.checkLocal(); err != nil {
		return err
	}
	return c.Language.checkLocal()
}

// --- legacy single-provider shape ---

type legacyConfig struct {
	Enabled   bool   `json:"enabled"`
	LocalOnly bool   `json:"localOnly"`
	Provider  string `json:"provider"`
	NeighborK int    `json:"neighborK"`
	Ollama    struct {
		BaseURL    string `json:"baseUrl"`
		Model      string `json:"model"`
		EmbedModel string `json:"embedModel"`
	} `json:"ollama"`
	OpenAI struct {
		BaseURL    string `json:"baseUrl"`
		Model      string `json:"model"`
		EmbedModel string `json:"embedModel"`
	} `json:"openai"`
	Anthropic struct {
		Model string `json:"model"`
	} `json:"anthropic"`
}

// upgrade maps the old single provider onto the two roles. The language role
// takes the old provider. The embedding role takes the old embedding model:
// the explicit one when set, otherwise (Ollama) the chat model, which is what
// the old code embedded with, so stored vectors stay valid.
func (l legacyConfig) upgrade() Config {
	cfg := DefaultConfig()
	cfg.Enabled, cfg.LocalOnly = l.Enabled, l.LocalOnly
	if l.NeighborK > 0 {
		cfg.NeighborK = l.NeighborK
	}
	switch strings.TrimSpace(l.Provider) {
	case providerOllama:
		cfg.Language = Role{Provider: providerOllama, BaseURL: l.Ollama.BaseURL, Model: l.Ollama.Model}
		model := strings.TrimSpace(l.Ollama.EmbedModel)
		if model == "" {
			model = l.Ollama.Model
		}
		cfg.Embedding = Role{Provider: providerOllama, BaseURL: l.Ollama.BaseURL, Model: model}
	case providerOpenAI:
		cfg.Language = Role{Provider: providerOpenAI, BaseURL: l.OpenAI.BaseURL, Model: l.OpenAI.Model}
		if strings.TrimSpace(l.OpenAI.EmbedModel) != "" {
			cfg.Embedding = Role{Provider: providerOpenAI, BaseURL: l.OpenAI.BaseURL, Model: l.OpenAI.EmbedModel}
		}
	case providerAnthropic:
		cfg.Language = Role{Provider: providerAnthropic, Model: l.Anthropic.Model}
		// Anthropic cannot embed; the old code fell back to a local Ollama
		// embedding model, then to an OpenAI-compatible one.
		switch {
		case strings.TrimSpace(l.Ollama.EmbedModel) != "":
			cfg.Embedding = Role{Provider: providerOllama, BaseURL: l.Ollama.BaseURL, Model: l.Ollama.EmbedModel}
		case strings.TrimSpace(l.OpenAI.EmbedModel) != "":
			cfg.Embedding = Role{Provider: providerOpenAI, BaseURL: l.OpenAI.BaseURL, Model: l.OpenAI.EmbedModel}
		}
	}
	return cfg.normalized()
}

// parseStored reads the persisted config in either shape.
func parseStored(raw []byte) (cfg Config, legacy bool, err error) {
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return DefaultConfig(), false, fmt.Errorf("ai config: %w", err)
	}
	if head.Version >= configVersion {
		cfg = DefaultConfig()
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return cfg, false, fmt.Errorf("ai config: %w", err)
		}
		return cfg.normalized(), false, nil
	}
	var l legacyConfig
	if err := json.Unmarshal(raw, &l); err != nil {
		return DefaultConfig(), true, fmt.Errorf("ai config: %w", err)
	}
	return l.upgrade(), true, nil
}

// ParseUpdate applies a PUT /ai/settings body on top of cur. It accepts the
// two-role shape (omitted fields keep their current value) and the old
// single-provider shape with openaiApiKey/anthropicApiKey. API keys arrive in
// each role's APIKey field.
func ParseUpdate(cur Config, body []byte) (Config, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return cur, fmt.Errorf("invalid JSON: %w", err)
	}
	_, hasEmb := raw["embedding"]
	_, hasLang := raw["language"]
	if !hasEmb && !hasLang {
		for _, k := range []string{"provider", "ollama", "openai", "anthropic", "openaiApiKey", "anthropicApiKey"} {
			if _, ok := raw[k]; ok {
				return parseLegacyUpdate(cur, body, raw)
			}
		}
	}
	next := cur
	next.Embedding.APIKey, next.Language.APIKey = "", ""
	if v, ok := raw["enabled"]; ok {
		if err := json.Unmarshal(v, &next.Enabled); err != nil {
			return cur, fmt.Errorf("enabled: %w", err)
		}
	}
	if v, ok := raw["localOnly"]; ok {
		if err := json.Unmarshal(v, &next.LocalOnly); err != nil {
			return cur, fmt.Errorf("localOnly: %w", err)
		}
	}
	if v, ok := raw["neighborK"]; ok {
		_ = json.Unmarshal(v, &next.NeighborK)
	}
	for name, dst := range map[string]*Role{"embedding": &next.Embedding, "language": &next.Language} {
		v, ok := raw[name]
		if !ok {
			continue
		}
		before := *dst
		var keys map[string]json.RawMessage
		_ = json.Unmarshal(v, &keys)
		if err := json.Unmarshal(v, dst); err != nil {
			return cur, fmt.Errorf("%s: %w", name, err)
		}
		// Switching provider without naming a URL must not carry the old
		// provider's URL (or key) over.
		if _, hasURL := keys["baseUrl"]; !hasURL && strings.ToLower(strings.TrimSpace(dst.Provider)) != before.Provider {
			dst.BaseURL = ""
		}
	}
	if v, ok := raw["matching"]; ok {
		if err := json.Unmarshal(v, &next.Matching); err != nil {
			return cur, fmt.Errorf("matching: %w", err)
		}
	}
	return next.normalized(), nil
}

func parseLegacyUpdate(cur Config, body []byte, raw map[string]json.RawMessage) (Config, error) {
	var in struct {
		legacyConfig
		OpenAIAPIKey    string `json:"openaiApiKey"`
		AnthropicAPIKey string `json:"anthropicApiKey"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return cur, fmt.Errorf("invalid settings: %w", err)
	}
	next := in.upgrade()
	next.Matching = cur.Matching
	if _, ok := raw["neighborK"]; !ok {
		next.NeighborK = cur.NeighborK
	}
	for _, r := range []*Role{&next.Language, &next.Embedding} {
		switch r.Provider {
		case providerOpenAI:
			r.APIKey = in.OpenAIAPIKey
		case providerAnthropic:
			r.APIKey = in.AnthropicAPIKey
		}
	}
	return next.normalized(), nil
}

// --- load, save, migrate ---

// LoadConfig returns the configuration. A config saved in the old
// single-provider shape is mapped onto the two roles on the fly.
func (s *Service) LoadConfig(ctx context.Context) (Config, error) {
	cfg := DefaultConfig()
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return cfg, err
	}
	if raw, ok := all[configKey]; ok && len(raw) > 0 {
		cfg, _, err = parseStored(raw)
		if err != nil {
			return DefaultConfig(), err
		}
	}
	cfg = cfg.normalized()
	cfg.Embedding.HasKey = s.roleSecret(all, RoleEmbedding, cfg.Embedding) != ""
	cfg.Language.HasKey = s.roleSecret(all, RoleLanguage, cfg.Language) != ""
	if s.st != nil {
		cfg.VectorBackend = s.st.VectorBackend(ctx)
	}
	return cfg, nil
}

// MigrateLegacy rewrites a stored single-provider config into the two-role
// shape and copies its API keys into per-role secret slots. It is idempotent
// and safe to call on every start. LoadConfig works without it.
func (s *Service) MigrateLegacy(ctx context.Context) error {
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return err
	}
	raw, ok := all[configKey]
	if !ok || len(raw) == 0 {
		return nil
	}
	cfg, legacy, err := parseStored(raw)
	if err != nil {
		return err
	}
	if !legacy {
		return nil
	}
	patch := map[string]json.RawMessage{}
	for role, r := range map[string]Role{RoleEmbedding: cfg.Embedding, RoleLanguage: cfg.Language} {
		if r.Provider == "" {
			continue
		}
		slot := secretSlot(role, r.Provider)
		if _, have := all[slot]; have {
			continue
		}
		if old, ok := all[legacySlot(r.Provider)]; ok && legacySlot(r.Provider) != "" {
			patch[slot] = old
		}
	}
	out, err := json.Marshal(stored{Version: configVersion, Config: cfg})
	if err != nil {
		return err
	}
	patch[configKey] = out
	if err := s.st.PatchSettings(ctx, patch); err != nil {
		return err
	}
	s.log.Info("migrated ai settings to separate matching and assistant models")
	return nil
}

func secretSlot(role, provider string) string { return "ai.secret." + role + "." + provider }

func legacySlot(provider string) string {
	switch provider {
	case providerOpenAI:
		return legacyOpenAIKey
	case providerAnthropic:
		return legacyAnthropicKey
	}
	return ""
}

// SaveConfig stores the public configuration and, for each role whose APIKey
// is non-empty, replaces its encrypted key. An empty key keeps the stored one.
func (s *Service) SaveConfig(ctx context.Context, cfg Config) error {
	cfg = cfg.normalized()
	if err := cfg.Validate(); err != nil {
		return err
	}
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return err
	}
	if cfg.Enabled {
		for role, r := range map[string]Role{RoleEmbedding: cfg.Embedding, RoleLanguage: cfg.Language} {
			if err := s.requireReady(all, role, r); err != nil {
				return fmt.Errorf("%s model: %w", role, err)
			}
		}
	}
	patch := map[string]json.RawMessage{}
	for role, r := range map[string]Role{RoleEmbedding: cfg.Embedding, RoleLanguage: cfg.Language} {
		if r.Provider == "" || r.APIKey == "" {
			continue
		}
		sealed, err := s.seal(r.APIKey)
		if err != nil {
			return err
		}
		patch[secretSlot(role, r.Provider)] = sealed
	}
	cfg.Embedding.APIKey, cfg.Language.APIKey = "", ""
	cfg.Embedding.HasKey, cfg.Language.HasKey = false, false
	raw, err := json.Marshal(stored{Version: configVersion, Config: cfg})
	if err != nil {
		return err
	}
	patch[configKey] = raw
	before, _ := s.LoadConfig(ctx)
	if err := s.st.PatchSettings(ctx, patch); err != nil {
		return err
	}
	if embeddingIdentity(before) != embeddingIdentity(cfg) {
		// New matching model: cached option vectors no longer apply, and
		// document vectors must be rebuilt.
		if err := s.st.ClearOptionEmbeddings(ctx); err != nil {
			s.log.Warn("clear option embeddings", "err", err)
		}
		if cfg.Enabled {
			s.requeueEmbeds(ctx)
		}
	}
	return nil
}

// embeddingIdentity names the matching model so changes can be detected.
func embeddingIdentity(c Config) string {
	r := c.Embedding
	if r.Provider == "" || r.Model == "" {
		return ""
	}
	return r.Provider + "|" + r.BaseURL + "|" + r.Model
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

func (s *Service) requireReady(all map[string]json.RawMessage, role string, r Role) error {
	switch r.Provider {
	case "":
		return nil
	case providerOllama:
		if r.Model == "" {
			return fmt.Errorf("model name is required")
		}
	case providerOpenAI:
		if r.Model == "" {
			return fmt.Errorf("model name is required")
		}
		if r.APIKey == "" && s.roleSecret(all, role, r) == "" && needsKey(r.BaseURL) {
			return fmt.Errorf("API key is required")
		}
	case providerAnthropic:
		if r.Model == "" {
			return fmt.Errorf("model name is required")
		}
		if r.APIKey == "" && s.roleSecret(all, role, r) == "" {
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

func (s *Service) open(all map[string]json.RawMessage, key string) string {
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

// roleSecret returns the decrypted key of a role: its own slot, then the old
// shared slot for the same provider.
func (s *Service) roleSecret(all map[string]json.RawMessage, role string, r Role) string {
	if r.Provider == "" {
		return ""
	}
	if k := s.open(all, secretSlot(role, r.Provider)); k != "" {
		return k
	}
	if slot := legacySlot(r.Provider); slot != "" {
		return s.open(all, slot)
	}
	return ""
}

// --- providers ---

func (s *Service) roleProvider(r Role, key string) (Provider, error) {
	switch r.Provider {
	case providerOllama:
		return Ollama{BaseURL: r.BaseURL, Model: r.Model, Client: s.http}, nil
	case providerOpenAI:
		return OpenAI{BaseURL: r.BaseURL, APIKey: key, Model: r.Model, Client: s.http}, nil
	case providerAnthropic:
		return Anthropic{APIKey: key, Model: r.Model, Client: s.http}, nil
	}
	return nil, errors.New("no provider is chosen")
}

// chatter returns the language model provider.
func (s *Service) chatter(ctx context.Context) (Provider, Config, error) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, cfg, err
	}
	if !cfg.Enabled {
		return nil, cfg, ErrDisabled
	}
	if s.testLLM != nil {
		return s.testLLM, cfg, nil
	}
	if !cfg.Language.Configured() {
		return nil, cfg, ErrNoLanguage
	}
	if cfg.Language.Model == "" {
		return nil, cfg, fmt.Errorf("language model is not set")
	}
	if err := cfg.Language.localCheck(cfg.LocalOnly); err != nil {
		return nil, cfg, err
	}
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return nil, cfg, err
	}
	p, err := s.roleProvider(cfg.Language, s.roleSecret(all, RoleLanguage, cfg.Language))
	return p, cfg, err
}

func (r Role) localCheck(localOnly bool) error {
	if !localOnly {
		return nil
	}
	return r.checkLocal()
}

// embedder returns the matching model provider and its model name.
func (s *Service) embedder(ctx context.Context) (Provider, string, error) {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return nil, "", err
	}
	if !cfg.Enabled {
		return nil, "", ErrDisabled
	}
	if s.testEmb != nil {
		return s.testEmb, s.testEmbModel, nil
	}
	if !cfg.Embedding.Configured() || cfg.Embedding.Model == "" {
		return nil, "", ErrNoEmbeddings
	}
	if err := cfg.Embedding.localCheck(cfg.LocalOnly); err != nil {
		return nil, "", err
	}
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	p, err := s.roleProvider(cfg.Embedding, s.roleSecret(all, RoleEmbedding, cfg.Embedding))
	if err != nil {
		return nil, "", err
	}
	return p, cfg.Embedding.Model, nil
}

// TestResult reports one connection test.
type TestResult struct {
	Role     string `json:"role"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Dims is the embedding vector size (embedding role only).
	Dims   int   `json:"dims,omitempty"`
	Millis int64 `json:"millis"`
}

// TestRole checks one model. override, when set, is tested instead of (or on
// top of) the saved role; an empty API key falls back to the stored one.
func (s *Service) TestRole(ctx context.Context, role string, override *Role) (TestResult, error) {
	if role != RoleEmbedding && role != RoleLanguage {
		return TestResult{}, fmt.Errorf("role must be %s or %s", RoleEmbedding, RoleLanguage)
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return TestResult{}, err
	}
	r := cfg.Language
	if role == RoleEmbedding {
		r = cfg.Embedding
	}
	key := ""
	if override != nil {
		r = override.normalized()
		key = r.APIKey
	}
	if r.Provider == "" {
		return TestResult{}, errors.New("choose a provider first")
	}
	if role == RoleEmbedding && r.Provider == providerAnthropic {
		return TestResult{}, errors.New("anthropic does not create embeddings")
	}
	if r.Model == "" {
		return TestResult{}, errors.New("enter a model name first")
	}
	if err := r.localCheck(cfg.LocalOnly); err != nil {
		return TestResult{}, err
	}
	if key == "" {
		all, err := s.st.GetSettings(ctx)
		if err != nil {
			return TestResult{}, err
		}
		key = s.roleSecret(all, role, r)
	}
	p, err := s.roleProvider(r, key)
	if err != nil {
		return TestResult{}, err
	}
	res := TestResult{Role: role, Provider: r.Provider, Model: r.Model}
	start := time.Now()
	if role == RoleEmbedding {
		vecs, err := p.Embed(ctx, r.Model, []string{"ok"})
		if err != nil {
			return res, err
		}
		if len(vecs) == 0 || len(vecs[0]) == 0 {
			return res, errors.New("the model returned an empty vector")
		}
		res.Dims = len(vecs[0])
	} else {
		out, err := p.Complete(ctx, Completion{
			System:   "Reply with the single word ok.",
			Messages: []Message{{Role: "user", Content: "ping"}},
			// Reasoning models spend the first tokens thinking. A tiny limit
			// comes back with an empty answer even though the server was reached.
			MaxTokens: 512,
		})
		if err != nil {
			return res, err
		}
		if strings.TrimSpace(out) == "" {
			return res, errors.New("provider returned an empty response")
		}
	}
	res.Millis = time.Since(start).Milliseconds()
	return res, nil
}
