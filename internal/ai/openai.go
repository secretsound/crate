package ai

import (
	"context"
	"fmt"
	"net/http"
	"sort"
)

// OpenAI is any server that speaks the OpenAI chat and embeddings APIs.
// BaseURL should include the version prefix, for example
// https://api.openai.com/v1 or http://127.0.0.1:8080/v1.
type OpenAI struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func (p OpenAI) Name() string { return "openai" }

func (p OpenAI) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return http.DefaultClient
}

type oaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type oaChatReq struct {
	Model          string         `json:"model"`
	Messages       []oaMessage    `json:"messages"`
	Temperature    float64        `json:"temperature"`
	MaxTokens      int            `json:"max_tokens,omitempty"`
	ResponseFormat map[string]any `json:"response_format,omitempty"`
}

type oaChatResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (p OpenAI) Complete(ctx context.Context, c Completion) (string, error) {
	if len(c.Images) > 0 {
		return p.completeVision(ctx, c)
	}
	if p.Model == "" {
		return "", fmt.Errorf("openai model is not set")
	}
	msgs := make([]oaMessage, 0, len(c.Messages)+1)
	if c.System != "" {
		msgs = append(msgs, oaMessage{Role: "system", Content: c.System})
	}
	for _, m := range c.Messages {
		msgs = append(msgs, oaMessage{Role: m.Role, Content: m.Content})
	}
	req := oaChatReq{Model: p.Model, Messages: msgs, Temperature: 0.2, MaxTokens: c.MaxTokens}
	if c.JSON {
		req.Temperature = 0
		req.ResponseFormat = map[string]any{"type": "json_object"}
	}
	var resp oaChatResp
	headers := map[string]string{}
	if p.APIKey != "" {
		headers["Authorization"] = "Bearer " + p.APIKey
	}
	if err := postJSON(ctx, p.client(), joinURL(p.BaseURL, "chat/completions"), headers, req, &resp); err != nil {
		return "", err
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return "", fmt.Errorf("openai: %s", resp.Error.Message)
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("openai returned no choices")
	}
	return resp.Choices[0].Message.Content, nil
}

type oaEmbedReq struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type oaEmbedResp struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (p OpenAI) Embed(ctx context.Context, model string, texts []string) ([][]float32, error) {
	if model == "" {
		return nil, fmt.Errorf("openai embedding model is not set")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	var resp oaEmbedResp
	headers := map[string]string{}
	if p.APIKey != "" {
		headers["Authorization"] = "Bearer " + p.APIKey
	}
	if err := postJSON(ctx, p.client(), joinURL(p.BaseURL, "embeddings"), headers, oaEmbedReq{Model: model, Input: texts}, &resp); err != nil {
		return nil, err
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return nil, fmt.Errorf("openai: %s", resp.Error.Message)
	}
	sort.Slice(resp.Data, func(i, j int) bool { return resp.Data[i].Index < resp.Data[j].Index })
	out := make([][]float32, len(resp.Data))
	for i, d := range resp.Data {
		out[i] = d.Embedding
	}
	if len(out) != len(texts) {
		return nil, fmt.Errorf("openai returned %d embeddings for %d inputs", len(out), len(texts))
	}
	return out, nil
}
