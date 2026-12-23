package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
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
	Choices []oaChoice `json:"choices"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type oaChoice struct {
	FinishReason string      `json:"finish_reason"`
	Message      oaAssistant `json:"message"`
}

// oaAssistant accepts the shapes OpenAI-compatible gateways actually return.
// Reasoning models (Qwen, DeepSeek, and Bifrost in front of them) often leave
// content empty and put the text in reasoning_content, reasoning, or
// reasoning_details. Content itself may be a string or a list of parts.
type oaAssistant struct {
	Content          json.RawMessage `json:"content"`
	Reasoning        string          `json:"reasoning"`
	ReasoningContent string          `json:"reasoning_content"`
	ReasoningDetails []struct {
		Text string `json:"text"`
	} `json:"reasoning_details"`
}

func (m oaAssistant) text() string {
	cands := m.candidates()
	if len(cands) == 0 {
		return ""
	}
	return cands[0]
}

// jsonText prefers whichever field is actually JSON. Reasoning models often
// leave a fragment in content and the object in reasoning_content.
func (m oaAssistant) jsonText() string {
	var first string
	for _, c := range m.candidates() {
		if first == "" {
			first = c
		}
		if json.Valid([]byte(extractJSON(c))) {
			return c
		}
	}
	return first
}

func (m oaAssistant) candidates() []string {
	var out []string
	if s := strings.TrimSpace(textFromRaw(m.Content)); s != "" {
		out = append(out, s)
	}
	if s := strings.TrimSpace(m.ReasoningContent); s != "" {
		out = append(out, s)
	}
	if s := strings.TrimSpace(m.Reasoning); s != "" {
		out = append(out, s)
	}
	var b strings.Builder
	for _, d := range m.ReasoningDetails {
		if t := strings.TrimSpace(d.Text); t != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(t)
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func textFromRaw(raw json.RawMessage) string {
	raw = bytesTrim(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type != "" && p.Type != "text" && p.Type != "output_text" {
			continue
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

func bytesTrim(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func (p OpenAI) Complete(ctx context.Context, c Completion) (string, error) {
	text, err := p.complete(ctx, c, c.JSON)
	// Gateways such as Bifrost reject the whole call when json_object mode
	// gets imperfect JSON, and they do not return the text. Ask once more
	// without that mode so the reply can be repaired locally.
	if err != nil && c.JSON && structuredOutputFailed(err) {
		plain := c
		plain.JSON = false
		return p.complete(ctx, plain, true)
	}
	return text, err
}

func structuredOutputFailed(err error) bool {
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) {
		return false
	}
	body := strings.ToLower(httpErr.Body)
	return strings.Contains(body, "structured_output_failed") || strings.Contains(body, "not return valid json")
}

func (p OpenAI) complete(ctx context.Context, c Completion, preferJSON bool) (string, error) {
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
	msg := resp.Choices[0].Message
	text := msg.text()
	if preferJSON {
		text = msg.jsonText()
	}
	if text != "" {
		return text, nil
	}
	if reason := resp.Choices[0].FinishReason; reason != "" {
		return "", fmt.Errorf("openai returned an empty message (finish_reason: %s)", reason)
	}
	return "", fmt.Errorf("openai returned an empty message")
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
