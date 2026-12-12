package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/store"
)

// Voice memos: audio files are stored as they are and, when a transcription
// endpoint is configured, sent to an OpenAI-compatible
// POST {baseUrl}/audio/transcriptions (OpenAI Whisper, faster-whisper-server,
// whisper.cpp server, LocalAI, ...). The transcript becomes the document text
// and is also rendered as a small PDF so the memo can be previewed.

const (
	// SettingVoice holds VoiceConfig.
	SettingVoice = "voiceTranscription"
	// VoiceSecretKey is the sealed API key.
	VoiceSecretKey = "voice.secret.transcription"
	// maxAudioUpload caps what is sent to the endpoint.
	maxAudioUpload = 200 << 20
)

// VoiceConfig is the transcription endpoint.
type VoiceConfig struct {
	// BaseURL includes the version prefix, e.g. https://api.openai.com/v1.
	BaseURL string `json:"baseUrl"`
	// Model is the model name the endpoint expects, e.g. whisper-1.
	Model string `json:"model"`
	// Language is an optional ISO-639-1 hint such as "de"; empty detects it.
	Language string `json:"language"`
}

// Configured reports whether memos can be transcribed.
func (c VoiceConfig) Configured() bool { return c.BaseURL != "" && c.Model != "" }

// Endpoint is the full transcription URL.
func (c VoiceConfig) Endpoint() string {
	return strings.TrimRight(c.BaseURL, "/") + "/audio/transcriptions"
}

var langHint = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)

// Validate normalizes the config. An empty config (no address) switches
// transcription off.
func (c *VoiceConfig) Validate() error {
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Model = strings.TrimSpace(c.Model)
	c.Language = strings.ToLower(strings.TrimSpace(c.Language))
	if c.BaseURL == "" && c.Model == "" {
		return nil
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("the address must start with http:// or https://")
	}
	if c.Model == "" {
		return errors.New("enter the model name the endpoint expects, for example whisper-1")
	}
	if c.Language != "" && !langHint.MatchString(c.Language) {
		return errors.New("language must be a code like en or de")
	}
	return nil
}

// LoadVoiceConfig reads the setting; absent or broken means not configured.
func LoadVoiceConfig(ctx context.Context, st *store.Store) VoiceConfig {
	var c VoiceConfig
	all, err := st.GetSettings(ctx)
	if err != nil {
		return c
	}
	if raw, ok := all[SettingVoice]; ok {
		_ = json.Unmarshal(raw, &c)
	}
	return c
}

// IsAudioMIME reports whether mime is an audio type handled as a voice memo.
func IsAudioMIME(mime string) bool { return strings.HasPrefix(mime, "audio/") }

// Transcribe sends one audio file to the endpoint and returns the text.
func Transcribe(ctx context.Context, client *http.Client, cfg VoiceConfig, token, path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if fi.Size() > maxAudioUpload {
		return "", errors.New("the audio file is too large to transcribe")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(path))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(fw, f); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", cfg.Model)
	_ = mw.WriteField("response_format", "json")
	if cfg.Language != "" {
		_ = mw.WriteField("language", strings.SplitN(cfg.Language, "-", 2)[0])
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.Endpoint(), &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(data))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
			msg = e.Error.Message
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return "", fmt.Errorf("endpoint returned HTTP %d %s", resp.StatusCode, msg)
	}
	var reply struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		// Some servers answer plain text when response_format is ignored.
		if t := strings.TrimSpace(string(data)); t != "" && !strings.HasPrefix(t, "{") {
			return t, nil
		}
		return "", errors.New("endpoint did not return JSON with a text field")
	}
	return strings.TrimSpace(reply.Text), nil
}

// transcribeMemo fills conv.text and conv.pdf for an audio original. It never
// fails the job: without an endpoint, for AI-excluded documents or when the
// endpoint errors, the file stays stored and the processing log says why.
func (p *Processor) transcribeMemo(ctx context.Context, log *slog.Logger, doc *store.Document, src, work string, plog func(level, stage, msg string), conv *conversion) {
	cfg := LoadVoiceConfig(ctx, p.store)
	switch {
	case !cfg.Configured():
		plog("info", "transcribe", "voice memo stored; transcription is not set up (add a Whisper-compatible endpoint under Admin > AI)")
		return
	case doc.ExcludeFromAI:
		plog("info", "transcribe", "voice memo stored; it is excluded from AI so it was not sent for transcription")
		return
	}
	if p.backends.AllowRemote != nil {
		if err := p.backends.AllowRemote(ctx, cfg.BaseURL); err != nil {
			plog("warn", "transcribe", "voice memo stored; not transcribed: "+err.Error())
			return
		}
	}
	token := ""
	if p.backends.VoiceToken != nil {
		token = p.backends.VoiceToken(ctx)
	}
	text, err := Transcribe(ctx, nil, cfg, token, src)
	if err != nil {
		log.Warn("transcription failed", "err", err)
		plog("warn", "transcribe", "voice memo stored; transcription failed: "+err.Error())
		return
	}
	if text == "" {
		plog("info", "transcribe", "transcription finished but no speech was found")
		return
	}
	conv.text = text
	out := filepath.Join(work, "transcript.pdf")
	if err := pdfops.TextToPDF(out, text); err == nil {
		conv.pdf = out
	}
	plog("info", "transcribe", fmt.Sprintf("transcribed %d characters", len(text)))
}
