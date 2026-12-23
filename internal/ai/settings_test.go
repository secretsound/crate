package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/secrets"
)

func newSvc(t *testing.T) *Service {
	t.Helper()
	box, err := secrets.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	return New(openStore(t), box, nil)
}

// putStored writes a raw ai.config the way an older build did.
func putStored(t *testing.T, svc *Service, v any, extra map[string]json.RawMessage) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	patch := map[string]json.RawMessage{configKey: raw}
	for k, val := range extra {
		patch[k] = val
	}
	if err := svc.st.PatchSettings(context.Background(), patch); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyOllamaMapsToBothRoles(t *testing.T) {
	svc := newSvc(t)
	putStored(t, svc, map[string]any{
		"enabled": true, "localOnly": true, "provider": "ollama",
		"ollama": map[string]any{"baseUrl": "http://127.0.0.1:11434", "model": "llama3.1", "embedModel": "nomic-embed-text"},
	}, nil)
	cfg, err := svc.LoadConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled {
		t.Fatalf("enabled lost: %+v", cfg)
	}
	if cfg.Language.OneAtATime || cfg.Embedding.OneAtATime {
		t.Fatalf("queue switches must default off: %+v / %+v", cfg.Language, cfg.Embedding)
	}
	if cfg.Language.Provider != "ollama" || cfg.Language.Model != "llama3.1" {
		t.Fatalf("language = %+v", cfg.Language)
	}
	if cfg.Embedding.Provider != "ollama" || cfg.Embedding.Model != "nomic-embed-text" {
		t.Fatalf("embedding = %+v", cfg.Embedding)
	}
	if cfg.Matching.AutoApplyThreshold != 0.82 || cfg.Matching.SuggestThreshold != 0.60 {
		t.Fatalf("matching defaults = %+v", cfg.Matching)
	}
}

func TestLegacyOllamaWithoutEmbedModelKeepsChatModelForVectors(t *testing.T) {
	svc := newSvc(t)
	putStored(t, svc, map[string]any{
		"enabled": true, "provider": "ollama",
		"ollama": map[string]any{"model": "llama3.1"},
	}, nil)
	cfg, _ := svc.LoadConfig(context.Background())
	// The old code embedded with the chat model; keeping it keeps stored vectors valid.
	if cfg.Embedding.Model != "llama3.1" || cfg.Language.Model != "llama3.1" {
		t.Fatalf("roles = %+v / %+v", cfg.Embedding, cfg.Language)
	}
}

func TestLegacyAnthropicHasNoEmbeddingRoleUnlessOneWasSet(t *testing.T) {
	svc := newSvc(t)
	putStored(t, svc, map[string]any{
		"enabled": true, "provider": "anthropic", "anthropic": map[string]any{"model": "claude-x"},
	}, nil)
	cfg, _ := svc.LoadConfig(context.Background())
	if cfg.Language.Provider != "anthropic" || cfg.Embedding.Configured() {
		t.Fatalf("roles = %+v / %+v", cfg.Embedding, cfg.Language)
	}
	putStored(t, svc, map[string]any{
		"enabled": true, "provider": "anthropic", "anthropic": map[string]any{"model": "claude-x"},
		"ollama": map[string]any{"embedModel": "nomic-embed-text"},
	}, nil)
	cfg, _ = svc.LoadConfig(context.Background())
	if cfg.Embedding.Provider != "ollama" || cfg.Embedding.Model != "nomic-embed-text" {
		t.Fatalf("embedding = %+v", cfg.Embedding)
	}
}

func TestMigrateLegacyKeepsOldKeyUsable(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	sealed, err := svc.seal("sk-old")
	if err != nil {
		t.Fatal(err)
	}
	putStored(t, svc, map[string]any{
		"enabled": true, "provider": "openai",
		"openai": map[string]any{"baseUrl": "https://api.openai.com/v1", "model": "gpt-x", "embedModel": "text-embedding-3-small"},
	}, map[string]json.RawMessage{legacyOpenAIKey: sealed})

	before, _ := svc.LoadConfig(ctx)
	if !before.Language.HasKey || !before.Embedding.HasKey {
		t.Fatalf("old shared key should serve both roles before migrating: %+v", before)
	}
	if err := svc.MigrateLegacy(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.MigrateLegacy(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	all, _ := svc.st.GetSettings(ctx)
	var head struct{ Version int }
	_ = json.Unmarshal(all[configKey], &head)
	if head.Version != configVersion {
		t.Fatalf("not rewritten: %s", all[configKey])
	}
	if svc.open(all, secretSlot(RoleLanguage, providerOpenAI)) != "sk-old" || svc.open(all, secretSlot(RoleEmbedding, providerOpenAI)) != "sk-old" {
		t.Fatal("per-role key slots were not filled from the old key")
	}
	after, _ := svc.LoadConfig(ctx)
	if after.Language.Model != "gpt-x" || after.Embedding.Model != "text-embedding-3-small" || !after.Language.HasKey {
		t.Fatalf("after = %+v", after)
	}
}

func TestParseUpdateAcceptsOldPayload(t *testing.T) {
	cur := DefaultConfig()
	cur.Matching.AutoApplyThreshold = 0.9
	body := `{"enabled":true,"localOnly":false,"provider":"openai",
		"openai":{"baseUrl":"https://api.openai.com/v1","model":"gpt-x","embedModel":"emb-1"},
		"openaiApiKey":"sk-new"}`
	got, err := ParseUpdate(cur, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Language.Provider != "openai" || got.Language.Model != "gpt-x" || got.Language.APIKey != "sk-new" {
		t.Fatalf("language = %+v", got.Language)
	}
	if got.Embedding.Model != "emb-1" || got.Embedding.APIKey != "sk-new" {
		t.Fatalf("embedding = %+v", got.Embedding)
	}
	if got.Matching.AutoApplyThreshold != 0.9 {
		t.Fatalf("old payloads must not reset matching: %+v", got.Matching)
	}
}

func TestParseUpdatePartialTwoRolePayloadKeepsTheRest(t *testing.T) {
	cur := DefaultConfig()
	cur.Enabled = true
	cur.Embedding = Role{Provider: "ollama", BaseURL: "http://127.0.0.1:11434", Model: "nomic"}
	cur.Language = Role{Provider: "ollama", BaseURL: "http://127.0.0.1:11434", Model: "llama"}
	got, err := ParseUpdate(cur, []byte(`{"matching":{"autoApplyThreshold":0.9,"targets":{"folders":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Embedding.Model != "nomic" || got.Language.Model != "llama" {
		t.Fatalf("lost values: %+v", got)
	}
	if got.Matching.AutoApplyThreshold != 0.9 || !got.Matching.Targets.Folders || !got.Matching.Targets.Tags || got.Matching.SuggestThreshold != 0.6 {
		t.Fatalf("matching = %+v", got.Matching)
	}
	// Switching a role's provider without a URL must not carry the old URL over.
	got, err = ParseUpdate(cur, []byte(`{"language":{"provider":"openai","model":"gpt-x"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Language.BaseURL != defaultOpenAIURL {
		t.Fatalf("language url = %q", got.Language.BaseURL)
	}
	cur.Language.OneAtATime = true
	got, err = ParseUpdate(cur, []byte(`{"language":{"model":"llama3.2"}}`))
	if err != nil || !got.Language.OneAtATime || got.Language.Model != "llama3.2" {
		t.Fatalf("omitted switch: %+v %v", got.Language, err)
	}
	got, err = ParseUpdate(got, []byte(`{"localOnly":true,"language":{"oneAtATime":false}}`))
	if err != nil || got.Language.OneAtATime || got.Language.Model != "llama3.2" {
		t.Fatalf("explicit off or leftover localOnly: %+v %v", got.Language, err)
	}
}

func TestSaveConfigRoleKeysAreSeparateAndEmptyKeepsExisting(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Embedding = Role{Provider: "openai", BaseURL: "https://emb.example/v1", Model: "emb", APIKey: "emb-key"}
	cfg.Language = Role{Provider: "anthropic", Model: "claude-x", APIKey: "ant-key"}
	if err := svc.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.LoadConfig(ctx)
	if !got.Embedding.HasKey || !got.Language.HasKey || got.Embedding.APIKey != "" || got.Language.APIKey != "" {
		t.Fatalf("keys must be write-only: %+v", got)
	}
	// Save again without keys: both stay.
	got.Embedding.Model = "emb-2"
	if err := svc.SaveConfig(ctx, got); err != nil {
		t.Fatal(err)
	}
	all, _ := svc.st.GetSettings(ctx)
	if svc.open(all, secretSlot(RoleEmbedding, "openai")) != "emb-key" || svc.open(all, secretSlot(RoleLanguage, "anthropic")) != "ant-key" {
		t.Fatal("an empty apiKey must keep the stored key")
	}
	raw := string(all[configKey])
	if strings.Contains(raw, "emb-key") || strings.Contains(raw, "ant-key") {
		t.Fatalf("keys leaked into config: %s", raw)
	}
}

func TestAnthropicIsRejectedForEmbeddings(t *testing.T) {
	svc := newSvc(t)
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Embedding = Role{Provider: "anthropic", Model: "x", APIKey: "k"}
	if err := svc.SaveConfig(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), "embeddings") {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.TestRole(context.Background(), RoleEmbedding, &Role{Provider: "anthropic", Model: "x"}); err == nil {
		t.Fatal("testing anthropic embeddings should fail")
	}
}

func TestCloudProvidersAreAllowed(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.Language = Role{Provider: "anthropic", Model: "claude-x", APIKey: "k", OneAtATime: true}
	cfg.Embedding = Role{Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "emb", APIKey: "k"}
	if err := svc.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := svc.LoadConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.Language.Provider != "anthropic" || !got.Language.OneAtATime || got.Embedding.OneAtATime {
		t.Fatalf("saved = %+v / %+v", got.Language, got.Embedding)
	}
	all, _ := svc.st.GetSettings(ctx)
	if strings.Contains(string(all[configKey]), "localOnly") {
		t.Fatalf("wrote localOnly: %s", all[configKey])
	}
}

func TestLeftoverLocalOnlyIsIgnored(t *testing.T) {
	svc := newSvc(t)
	ctx := context.Background()
	putStored(t, svc, map[string]any{
		"version": 2, "enabled": true, "localOnly": true,
		"language":  map[string]any{"provider": "anthropic", "model": "claude-x", "oneAtATime": true},
		"embedding": map[string]any{"provider": "openai", "baseUrl": "https://api.openai.com/v1", "model": "emb"},
	}, nil)
	cfg, err := svc.LoadConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Language.Provider != "anthropic" || !cfg.Language.OneAtATime || cfg.Embedding.OneAtATime {
		t.Fatalf("loaded = %+v / %+v", cfg.Language, cfg.Embedding)
	}
	cfg.Language.APIKey, cfg.Embedding.APIKey = "k", "k"
	if err := svc.SaveConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	all, _ := svc.st.GetSettings(ctx)
	raw := string(all[configKey])
	if strings.Contains(raw, "localOnly") {
		t.Fatalf("localOnly was written back: %s", raw)
	}
	if !strings.Contains(raw, `"oneAtATime":true`) || !strings.Contains(raw, `"oneAtATime":false`) {
		t.Fatalf("switches not stored: %s", raw)
	}
}

func TestThresholdsAreValidated(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Matching.SuggestThreshold, cfg.Matching.AutoApplyThreshold = 0.9, 0.5
	if cfg.Validate() == nil {
		t.Fatal("suggest above auto-apply must be rejected")
	}
	cfg = DefaultConfig()
	cfg.Matching.AutoApplyThreshold = 1.5
	if cfg.Validate() == nil {
		t.Fatal("out-of-range threshold must be rejected")
	}
}

func TestDefaultMatching(t *testing.T) {
	m := DefaultMatching()
	if m.AutoApplyThreshold != 0.82 || m.SuggestThreshold != 0.60 || m.MaxCandidates != 8 || !m.AllowCreateNew || !m.UseLanguageModel {
		t.Fatalf("%+v", m)
	}
	want := MatchTargets{Tags: true, Entities: true, Senders: true, Kinds: true}
	if m.Targets != want {
		t.Fatalf("targets = %+v", m.Targets)
	}
}
