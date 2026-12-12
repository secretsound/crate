package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

const anthropicURL = "https://api.anthropic.com/v1/messages"

// anthropicEndpoint is the Messages URL. Tests point it at httptest.
var anthropicEndpoint = anthropicURL

// Anthropic talks to the Anthropic Messages API. It cannot create embeddings.
type Anthropic struct {
	APIKey string
	Model  string
	Client *http.Client
}

func (p Anthropic) Name() string { return "anthropic" }

func (p Anthropic) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return http.DefaultClient
}

type anMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type anReq struct {
	Model     string  `json:"model"`
	MaxTokens int     `json:"max_tokens"`
	System    string  `json:"system,omitempty"`
	Messages  []anMsg `json:"messages"`
}

type anResp struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (p Anthropic) Complete(ctx context.Context, c Completion) (string, error) {
	if len(c.Images) > 0 {
		return p.completeVision(ctx, c)
	}
	if p.APIKey == "" {
		return "", fmt.Errorf("anthropic API key is not set")
	}
	if p.Model == "" {
		return "", fmt.Errorf("anthropic model is not set")
	}
	maxTok := c.MaxTokens
	if maxTok <= 0 {
		maxTok = 1024
	}
	msgs := make([]anMsg, 0, len(c.Messages))
	for _, m := range c.Messages {
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, anMsg{Role: role, Content: m.Content})
	}
	if len(msgs) == 0 {
		msgs = append(msgs, anMsg{Role: "user", Content: "ok"})
	}
	var resp anResp
	err := postJSON(ctx, p.client(), anthropicEndpoint, map[string]string{
		"x-api-key":         p.APIKey,
		"anthropic-version": "2023-06-01",
	}, anReq{Model: p.Model, MaxTokens: maxTok, System: c.System, Messages: msgs}, &resp)
	if err != nil {
		return "", err
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return "", fmt.Errorf("anthropic: %s", resp.Error.Message)
	}
	var b strings.Builder
	for _, part := range resp.Content {
		if part.Type == "text" || part.Type == "" {
			b.WriteString(part.Text)
		}
	}
	return b.String(), nil
}

func (p Anthropic) Embed(context.Context, string, []string) ([][]float32, error) {
	return nil, ErrNoEmbeddings
}
