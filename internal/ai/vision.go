package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Vision support: pictures attached to a Completion. Each provider has its
// own wire format, so every one gets a small method here and a one-line
// branch at the top of its Complete.

// ErrNoVision means the provider cannot take pictures.
var ErrNoVision = errors.New("this model provider cannot read images")

func (i Image) dataURL() string {
	mime := i.MIME
	if mime == "" {
		mime = "image/jpeg"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(i.Data)
}

// lastUser is the index of the last user message, or -1.
func lastUser(msgs []Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" {
			return i
		}
	}
	return -1
}

func (p OpenAI) completeVision(ctx context.Context, c Completion) (string, error) {
	if p.Model == "" {
		return "", fmt.Errorf("openai model is not set")
	}
	type part map[string]any
	type msg struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	msgs := make([]msg, 0, len(c.Messages)+1)
	if c.System != "" {
		msgs = append(msgs, msg{Role: "system", Content: c.System})
	}
	at := lastUser(c.Messages)
	for i, m := range c.Messages {
		if i != at {
			msgs = append(msgs, msg{Role: m.Role, Content: m.Content})
			continue
		}
		parts := []part{{"type": "text", "text": m.Content}}
		for _, img := range c.Images {
			parts = append(parts, part{"type": "image_url", "image_url": map[string]string{"url": img.dataURL()}})
		}
		msgs = append(msgs, msg{Role: m.Role, Content: parts})
	}
	req := struct {
		Model       string  `json:"model"`
		Messages    []msg   `json:"messages"`
		Temperature float64 `json:"temperature"`
		MaxTokens   int     `json:"max_tokens,omitempty"`
	}{p.Model, msgs, 0, c.MaxTokens}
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
	if text := resp.Choices[0].Message.text(); text != "" {
		return text, nil
	}
	if reason := resp.Choices[0].FinishReason; reason != "" {
		return "", fmt.Errorf("openai returned an empty message (finish_reason: %s)", reason)
	}
	return "", fmt.Errorf("openai returned an empty message")
}

func (p Ollama) completeVision(ctx context.Context, c Completion) (string, error) {
	if p.Model == "" {
		return "", fmt.Errorf("ollama model is not set")
	}
	type msg struct {
		Role    string   `json:"role"`
		Content string   `json:"content"`
		Images  []string `json:"images,omitempty"`
	}
	msgs := make([]msg, 0, len(c.Messages)+1)
	if c.System != "" {
		msgs = append(msgs, msg{Role: "system", Content: c.System})
	}
	at := lastUser(c.Messages)
	for i, m := range c.Messages {
		out := msg{Role: m.Role, Content: m.Content}
		if i == at {
			for _, img := range c.Images {
				out.Images = append(out.Images, base64.StdEncoding.EncodeToString(img.Data))
			}
		}
		msgs = append(msgs, out)
	}
	req := struct {
		Model    string `json:"model"`
		Messages []msg  `json:"messages"`
		Stream   bool   `json:"stream"`
		Options  struct {
			Temperature float64 `json:"temperature"`
			NumPredict  int     `json:"num_predict,omitempty"`
		} `json:"options"`
	}{Model: p.Model, Messages: msgs}
	req.Options.NumPredict = c.MaxTokens
	var resp olChatResp
	if err := postJSON(ctx, p.client(), joinURL(p.base(), "api/chat"), nil, req, &resp); err != nil {
		return "", err
	}
	if resp.Error != "" {
		return "", fmt.Errorf("ollama: %s", resp.Error)
	}
	return resp.Message.Content, nil
}

func (p Anthropic) completeVision(ctx context.Context, c Completion) (string, error) {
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
	type block map[string]any
	type msg struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	var msgs []msg
	at := lastUser(c.Messages)
	for i, m := range c.Messages {
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		if i != at {
			msgs = append(msgs, msg{Role: role, Content: m.Content})
			continue
		}
		var blocks []block
		for _, img := range c.Images {
			mime := img.MIME
			if mime == "" {
				mime = "image/jpeg"
			}
			blocks = append(blocks, block{"type": "image", "source": map[string]string{
				"type": "base64", "media_type": mime, "data": base64.StdEncoding.EncodeToString(img.Data),
			}})
		}
		blocks = append(blocks, block{"type": "text", "text": m.Content})
		msgs = append(msgs, msg{Role: role, Content: blocks})
	}
	req := struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    string `json:"system,omitempty"`
		Messages  []msg  `json:"messages"`
	}{p.Model, maxTok, c.System, msgs}
	var resp anResp
	err := postJSON(ctx, p.client(), anthropicEndpoint, map[string]string{
		"x-api-key":         p.APIKey,
		"anthropic-version": "2023-06-01",
	}, req, &resp)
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

// --- Service entry points used by OCR routing (package pipeline) ---

const visionOCRSystem = `You are an OCR engine. Transcribe all text visible in the image exactly as written, including handwriting.
Keep the reading order and line breaks. Do not translate, summarize, correct or comment.
If a word is illegible write [illegible]. If the image has no text reply with an empty message.
Reply with the transcription only.`

// VisionReady reports why page images cannot go to the language model, or
// nil when they can: AI is on, a language model is set, and it is allowed by
// the local-only switch.
func (s *Service) VisionReady(ctx context.Context) error {
	_, _, err := s.chatter(ctx)
	return err
}

// VisionOCR transcribes one page image with the language model.
func (s *Service) VisionOCR(ctx context.Context, img []byte, mime, languages string) (string, error) {
	p, _, err := s.chatter(ctx)
	if err != nil {
		return "", err
	}
	hint := ""
	if languages != "" {
		hint = " Expected languages (tesseract codes): " + strings.ReplaceAll(languages, "+", ", ") + "."
	}
	out, err := p.Complete(ctx, Completion{
		System:    visionOCRSystem,
		Messages:  []Message{{Role: "user", Content: "Transcribe this page." + hint}},
		Images:    []Image{{MIME: mime, Data: img}},
		MaxTokens: 4096,
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// AllowRemote reports why a document may not be sent to url: with local-only
// on, only local addresses are allowed.
func (s *Service) AllowRemote(ctx context.Context, url string) error {
	cfg, err := s.LoadConfig(ctx)
	if err != nil {
		return err
	}
	if cfg.LocalOnly && !IsLocalURL(url) {
		return errors.New("local-only mode is on and the OCR endpoint is not a local address")
	}
	return nil
}

// SealSecret encrypts a secret for storage in settings.
func (s *Service) SealSecret(plain string) (json.RawMessage, error) { return s.seal(plain) }

// OpenSecret decrypts the secret stored under a settings key, or "".
func (s *Service) OpenSecret(ctx context.Context, key string) string {
	all, err := s.st.GetSettings(ctx)
	if err != nil {
		return ""
	}
	return s.open(all, key)
}
