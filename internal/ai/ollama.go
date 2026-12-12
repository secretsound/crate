package ai

import (
	"context"
	"fmt"
	"net/http"
)

// Ollama talks to a local Ollama server (or any server with the same API).
type Ollama struct {
	BaseURL string
	Model   string
	Client  *http.Client
}

func (p Ollama) Name() string { return "ollama" }

func (p Ollama) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return http.DefaultClient
}

func (p Ollama) base() string {
	if p.BaseURL == "" {
		return "http://127.0.0.1:11434"
	}
	return p.BaseURL
}

type olChatReq struct {
	Model    string      `json:"model"`
	Messages []oaMessage `json:"messages"`
	Stream   bool        `json:"stream"`
	Format   string      `json:"format,omitempty"`
	Options  struct {
		Temperature float64 `json:"temperature"`
		NumPredict  int     `json:"num_predict,omitempty"`
	} `json:"options"`
}

type olChatResp struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Error string `json:"error"`
}

func (p Ollama) Complete(ctx context.Context, c Completion) (string, error) {
	if len(c.Images) > 0 {
		return p.completeVision(ctx, c)
	}
	if p.Model == "" {
		return "", fmt.Errorf("ollama model is not set")
	}
	msgs := make([]oaMessage, 0, len(c.Messages)+1)
	if c.System != "" {
		msgs = append(msgs, oaMessage{Role: "system", Content: c.System})
	}
	for _, m := range c.Messages {
		msgs = append(msgs, oaMessage{Role: m.Role, Content: m.Content})
	}
	req := olChatReq{Model: p.Model, Messages: msgs, Stream: false}
	req.Options.Temperature = 0.2
	req.Options.NumPredict = c.MaxTokens
	if c.JSON {
		req.Format = "json"
		req.Options.Temperature = 0
	}
	var resp olChatResp
	if err := postJSON(ctx, p.client(), joinURL(p.base(), "api/chat"), nil, req, &resp); err != nil {
		return "", err
	}
	if resp.Error != "" {
		return "", fmt.Errorf("ollama: %s", resp.Error)
	}
	return resp.Message.Content, nil
}

type olEmbedReq struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type olEmbedResp struct {
	Embeddings [][]float32 `json:"embeddings"`
	Embedding  []float32   `json:"embedding"`
	Error      string      `json:"error"`
}

func (p Ollama) Embed(ctx context.Context, model string, texts []string) ([][]float32, error) {
	if model == "" {
		model = p.Model
	}
	if model == "" {
		return nil, fmt.Errorf("ollama embedding model is not set")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	var resp olEmbedResp
	if err := postJSON(ctx, p.client(), joinURL(p.base(), "api/embed"), nil, olEmbedReq{Model: model, Input: texts}, &resp); err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, fmt.Errorf("ollama: %s", resp.Error)
	}
	if len(resp.Embeddings) == len(texts) {
		return resp.Embeddings, nil
	}
	if len(texts) == 1 && len(resp.Embedding) > 0 {
		return [][]float32{resp.Embedding}, nil
	}
	return nil, fmt.Errorf("ollama returned %d embeddings for %d inputs", len(resp.Embeddings), len(texts))
}
