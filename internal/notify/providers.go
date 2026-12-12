package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Message is a rendered notification.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Link  string `json:"link,omitempty"`
	// Priority is low, normal or high.
	Priority string `json:"priority,omitempty"`
	Event    string `json:"event,omitempty"`
	// Data is the template context, used by the webhook body template.
	Data *TemplateData `json:"-"`
}

// Provider IDs.
const (
	ProviderCrate         = "crate" // in-app + Web Push + email to chosen users
	ProviderSMTP          = "smtp"
	ProviderWebhook       = "webhook"
	ProviderNtfy          = "ntfy"
	ProviderGotify        = "gotify"
	ProviderPushover      = "pushover"
	ProviderDiscord       = "discord"
	ProviderSlack         = "slack"
	ProviderTelegram      = "telegram"
	ProviderMatrix        = "matrix"
	ProviderTeams         = "teams"
	ProviderHomeAssistant = "homeassistant"
	ProviderApprise       = "apprise"
)

// ProviderSpec describes a destination type: which config and secret keys
// it needs and how to deliver.
type ProviderSpec struct {
	ID              string   `json:"id"`
	RequiredConfig  []string `json:"requiredConfig"`
	RequiredSecrets []string `json:"requiredSecrets"`
	Secrets         []string `json:"secrets"`
	send            func(ctx context.Context, s *Sender, d *Destination, m Message) error
}

var providers = map[string]*ProviderSpec{}

func register(p *ProviderSpec) { providers[p.ID] = p }

// Providers lists the known provider specs.
func Providers() []*ProviderSpec {
	ids := []string{ProviderCrate, ProviderSMTP, ProviderWebhook, ProviderNtfy, ProviderGotify, ProviderPushover, ProviderDiscord,
		ProviderSlack, ProviderTelegram, ProviderMatrix, ProviderTeams, ProviderHomeAssistant, ProviderApprise}
	out := make([]*ProviderSpec, 0, len(ids))
	for _, id := range ids {
		out = append(out, providers[id])
	}
	return out
}

// Provider returns the spec for id.
func Provider(id string) (*ProviderSpec, bool) {
	p, ok := providers[id]
	return p, ok
}

// Sender performs outbound deliveries.
type Sender struct {
	HTTP *http.Client
	// Attempts and Backoff control retries of failed HTTP deliveries.
	Attempts int
	Backoff  func(attempt int) time.Duration
	// TelegramAPI and PushoverAPI are overridable for tests.
	TelegramAPI string
	PushoverAPI string
	// SendMail delivers an email; replaced in tests.
	SendMail  func(ctx context.Context, d *Destination, from string, to []string, msg []byte) error
	UserAgent string
}

// NewSender returns a Sender with production defaults.
func NewSender() *Sender {
	return &Sender{
		HTTP:        &http.Client{Timeout: 20 * time.Second},
		Attempts:    3,
		Backoff:     func(i int) time.Duration { return time.Duration(1<<i) * time.Second },
		TelegramAPI: "https://api.telegram.org",
		PushoverAPI: "https://api.pushover.net",
		SendMail:    smtpSend,
		UserAgent:   "Crate",
	}
}

// Send delivers m through destination d.
func (s *Sender) Send(ctx context.Context, d *Destination, m Message) error {
	p, ok := providers[d.Provider]
	if !ok || p.send == nil {
		return fmt.Errorf("unknown provider %q", d.Provider)
	}
	return p.send(ctx, s, d, m)
}

// HTTPError is a non-2xx response from a destination.
type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func retryable(err error) bool {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.Status == http.StatusTooManyRequests || he.Status >= 500
	}
	return !errors.Is(err, context.Canceled)
}

// do sends an HTTP request, retrying network errors, 429 and 5xx.
func (s *Sender) do(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid URL %q", redactURL(rawURL))
	}
	attempts := max(s.Attempts, 1)
	var lastErr error
	for i := range attempts {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(s.Backoff(i - 1)):
			}
		}
		lastErr = s.once(ctx, method, rawURL, headers, body)
		if lastErr == nil || !retryable(lastErr) {
			return lastErr
		}
	}
	return lastErr
}

func (s *Sender) once(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", s.UserAgent)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		// url.Error includes the URL, which may embed tokens.
		var ue *url.Error
		if errors.As(err, &ue) {
			return fmt.Errorf("%s %s: %w", method, redactURL(rawURL), ue.Err)
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return &HTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// redactURL hides path and query, which often carry tokens (webhook URLs).
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(invalid)"
	}
	return u.Scheme + "://" + u.Host + "/…"
}

func postJSON(ctx context.Context, s *Sender, rawURL string, headers map[string]string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := map[string]string{"Content-Type": "application/json"}
	for k, val := range headers {
		h[k] = val
	}
	return s.do(ctx, http.MethodPost, rawURL, h, body)
}

// textBody joins body and link for plain-text providers.
func textBody(m Message) string {
	b := m.Body
	if m.Link != "" {
		if b != "" {
			b += "\n"
		}
		b += m.Link
	}
	return b
}

func joinURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

func init() {
	register(&ProviderSpec{ID: ProviderCrate})
	register(&ProviderSpec{
		ID: ProviderSMTP, RequiredConfig: []string{"host", "from", "to"}, Secrets: []string{"password"},
		send: sendSMTP,
	})
	register(&ProviderSpec{
		ID: ProviderWebhook, RequiredConfig: []string{"url"}, Secrets: []string{"hmacSecret", "authorization"},
		send: sendWebhook,
	})
	register(&ProviderSpec{
		ID: ProviderNtfy, RequiredConfig: []string{"topic"}, Secrets: []string{"token"},
		send: sendNtfy,
	})
	register(&ProviderSpec{
		ID: ProviderGotify, RequiredConfig: []string{"server"}, RequiredSecrets: []string{"token"}, Secrets: []string{"token"},
		send: sendGotify,
	})
	register(&ProviderSpec{
		ID: ProviderPushover, RequiredSecrets: []string{"userKey", "apiToken"}, Secrets: []string{"userKey", "apiToken"},
		send: sendPushover,
	})
	register(&ProviderSpec{
		ID: ProviderDiscord, RequiredSecrets: []string{"webhookUrl"}, Secrets: []string{"webhookUrl"},
		send: sendDiscord,
	})
	register(&ProviderSpec{
		ID: ProviderSlack, RequiredSecrets: []string{"webhookUrl"}, Secrets: []string{"webhookUrl"},
		send: sendSlack,
	})
	register(&ProviderSpec{
		ID: ProviderTelegram, RequiredConfig: []string{"chatId"}, RequiredSecrets: []string{"botToken"}, Secrets: []string{"botToken"},
		send: sendTelegram,
	})
	register(&ProviderSpec{
		ID: ProviderMatrix, RequiredConfig: []string{"homeserver", "roomId"}, RequiredSecrets: []string{"accessToken"},
		Secrets: []string{"accessToken"}, send: sendMatrix,
	})
	register(&ProviderSpec{
		ID: ProviderTeams, RequiredSecrets: []string{"webhookUrl"}, Secrets: []string{"webhookUrl"},
		send: sendTeams,
	})
	register(&ProviderSpec{
		ID: ProviderHomeAssistant, RequiredConfig: []string{"url", "service"}, RequiredSecrets: []string{"token"},
		Secrets: []string{"token"}, send: sendHomeAssistant,
	})
	register(&ProviderSpec{
		ID: ProviderApprise, RequiredConfig: []string{"url"}, Secrets: []string{"urls"},
		send: sendApprise,
	})
}

// ---- providers

func priorityNumber(p string, low, normal, high int) int {
	switch p {
	case "low":
		return low
	case "high":
		return high
	}
	return normal
}

// WebhookPayload is the default JSON body for generic webhooks.
type WebhookPayload struct {
	Event    string    `json:"event"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	Link     string    `json:"link,omitempty"`
	Priority string    `json:"priority,omitempty"`
	Rule     *RuleView `json:"rule,omitempty"`
	Document *struct {
		ID    string   `json:"id"`
		Title string   `json:"title"`
		Tags  []string `json:"tags"`
		Link  string   `json:"link"`
	} `json:"document,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// SignatureHeader carries the HMAC-SHA256 of the request body.
const SignatureHeader = "X-Crate-Signature-256"

// Sign returns the signature header value for body.
func Sign(secret, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func sendWebhook(ctx context.Context, s *Sender, d *Destination, m Message) error {
	method := strings.ToUpper(d.ConfigString("method"))
	if method == "" {
		method = http.MethodPost
	}
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodGet:
	default:
		return fmt.Errorf("unsupported method %s", method)
	}
	var body []byte
	if tmpl := d.ConfigString("bodyTemplate"); tmpl != "" {
		data := TemplateData{}
		if m.Data != nil {
			data = *m.Data
		}
		out, err := RenderJSON(tmpl, data)
		if err != nil {
			return err
		}
		body = []byte(out)
	} else if method != http.MethodGet {
		p := WebhookPayload{Event: m.Event, Title: m.Title, Message: m.Body, Link: m.Link, Priority: m.Priority, Timestamp: time.Now().UTC()}
		if m.Data != nil {
			if m.Data.Rule.ID != "" {
				r := m.Data.Rule
				p.Rule = &r
			}
			if m.Data.HasDocument {
				doc := m.Data.Document
				p.Document = &struct {
					ID    string   `json:"id"`
					Title string   `json:"title"`
					Tags  []string `json:"tags"`
					Link  string   `json:"link"`
				}{doc.ID, doc.Title, append([]string{}, doc.Tags...), doc.Link}
			}
		}
		var err error
		if body, err = json.Marshal(p); err != nil {
			return err
		}
	}
	headers := map[string]string{"X-Crate-Event": m.Event}
	if len(body) > 0 {
		ct := d.ConfigString("contentType")
		if ct == "" {
			ct = "application/json"
		}
		headers["Content-Type"] = ct
	}
	for k, v := range d.ConfigStringMap("headers") {
		if http.CanonicalHeaderKey(k) == "Host" {
			continue
		}
		headers[k] = v
	}
	if a := d.Secrets["authorization"]; a != "" {
		headers["Authorization"] = a
	}
	if sec := d.Secrets["hmacSecret"]; sec != "" {
		headers[SignatureHeader] = Sign([]byte(sec), body)
	}
	return s.do(ctx, method, d.ConfigString("url"), headers, body)
}

func sendNtfy(ctx context.Context, s *Sender, d *Destination, m Message) error {
	server := d.ConfigString("server")
	if server == "" {
		server = "https://ntfy.sh"
	}
	payload := map[string]any{
		"topic":    d.ConfigString("topic"),
		"title":    m.Title,
		"message":  m.Body,
		"priority": priorityNumber(m.Priority, 2, 3, 4),
	}
	if m.Link != "" {
		payload["click"] = m.Link
	}
	if tags := d.ConfigStringList("tags"); len(tags) > 0 {
		payload["tags"] = tags
	}
	headers := map[string]string{}
	if tok := d.Secrets["token"]; tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}
	return postJSON(ctx, s, strings.TrimRight(server, "/"), headers, payload)
}

func sendGotify(ctx context.Context, s *Sender, d *Destination, m Message) error {
	payload := map[string]any{
		"title":    m.Title,
		"message":  textBody(m),
		"priority": priorityNumber(m.Priority, 2, 5, 8),
	}
	if m.Link != "" {
		payload["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]string{"url": m.Link}}}
	}
	return postJSON(ctx, s, joinURL(d.ConfigString("server"), "/message"), map[string]string{"X-Gotify-Key": d.Secrets["token"]}, payload)
}

func sendPushover(ctx context.Context, s *Sender, d *Destination, m Message) error {
	form := url.Values{
		"token":    {d.Secrets["apiToken"]},
		"user":     {d.Secrets["userKey"]},
		"title":    {m.Title},
		"message":  {m.Body},
		"priority": {strconv.Itoa(priorityNumber(m.Priority, -1, 0, 1))},
	}
	if m.Link != "" {
		form.Set("url", m.Link)
		form.Set("url_title", "Open in Crate")
	}
	if dev := d.ConfigString("device"); dev != "" {
		form.Set("device", dev)
	}
	if snd := d.ConfigString("sound"); snd != "" {
		form.Set("sound", snd)
	}
	return s.do(ctx, http.MethodPost, joinURL(s.PushoverAPI, "/1/messages.json"),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, []byte(form.Encode()))
}

func sendDiscord(ctx context.Context, s *Sender, d *Destination, m Message) error {
	embed := map[string]any{"title": truncateRunes(m.Title, 256), "description": truncateRunes(m.Body, 4000)}
	if m.Link != "" {
		embed["url"] = m.Link
	}
	payload := map[string]any{"embeds": []any{embed}, "allowed_mentions": map[string]any{"parse": []string{}}}
	if u := d.ConfigString("username"); u != "" {
		payload["username"] = u
	}
	return postJSON(ctx, s, d.Secrets["webhookUrl"], nil, payload)
}

func sendSlack(ctx context.Context, s *Sender, d *Destination, m Message) error {
	text := "*" + slackEscape(m.Title) + "*"
	if m.Body != "" {
		text += "\n" + slackEscape(m.Body)
	}
	if m.Link != "" {
		text += "\n<" + m.Link + "|Open in Crate>"
	}
	return postJSON(ctx, s, d.Secrets["webhookUrl"], nil, map[string]any{"text": text})
}

func slackEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func sendTelegram(ctx context.Context, s *Sender, d *Destination, m Message) error {
	text := m.Title
	if b := textBody(m); b != "" {
		text += "\n\n" + b
	}
	payload := map[string]any{"chat_id": d.ConfigString("chatId"), "text": truncateRunes(text, 4096), "disable_web_page_preview": true}
	return postJSON(ctx, s, joinURL(s.TelegramAPI, "/bot"+d.Secrets["botToken"]+"/sendMessage"), nil, payload)
}

func sendMatrix(ctx context.Context, s *Sender, d *Destination, m Message) error {
	text := m.Title
	if b := textBody(m); b != "" {
		text += "\n" + b
	}
	txn := make([]byte, 8)
	_, _ = rand.Read(txn)
	path := "/_matrix/client/v3/rooms/" + url.PathEscape(d.ConfigString("roomId")) + "/send/m.room.message/crate" + hex.EncodeToString(txn)
	body, _ := json.Marshal(map[string]string{"msgtype": "m.text", "body": text})
	return s.do(ctx, http.MethodPut, joinURL(d.ConfigString("homeserver"), path), map[string]string{
		"Content-Type": "application/json", "Authorization": "Bearer " + d.Secrets["accessToken"],
	}, body)
}

func sendTeams(ctx context.Context, s *Sender, d *Destination, m Message) error {
	card := map[string]any{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.4",
		"body": []any{
			map[string]any{"type": "TextBlock", "text": m.Title, "weight": "Bolder", "size": "Medium", "wrap": true},
			map[string]any{"type": "TextBlock", "text": m.Body, "wrap": true},
		},
	}
	if m.Link != "" {
		card["actions"] = []any{map[string]any{"type": "Action.OpenUrl", "title": "Open in Crate", "url": m.Link}}
	}
	payload := map[string]any{
		"type":        "message",
		"attachments": []any{map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "content": card}},
	}
	return postJSON(ctx, s, d.Secrets["webhookUrl"], nil, payload)
}

func sendHomeAssistant(ctx context.Context, s *Sender, d *Destination, m Message) error {
	service := strings.TrimPrefix(d.ConfigString("service"), "notify.")
	payload := map[string]any{"title": m.Title, "message": m.Body}
	if m.Link != "" {
		payload["data"] = map[string]any{"url": m.Link, "clickAction": m.Link}
	}
	return postJSON(ctx, s, joinURL(d.ConfigString("url"), "/api/services/notify/"+url.PathEscape(service)),
		map[string]string{"Authorization": "Bearer " + d.Secrets["token"]}, payload)
}

func sendApprise(ctx context.Context, s *Sender, d *Destination, m Message) error {
	typ := "info"
	if m.Priority == "high" {
		typ = "warning"
	}
	payload := map[string]any{"title": m.Title, "body": textBody(m), "type": typ}
	if u := d.Secrets["urls"]; u != "" {
		payload["urls"] = u
	}
	if tag := d.ConfigString("tag"); tag != "" {
		payload["tag"] = tag
	}
	return postJSON(ctx, s, d.ConfigString("url"), nil, payload)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// ---- email

func sendSMTP(ctx context.Context, s *Sender, d *Destination, m Message) error {
	return s.SendEmail(ctx, d, d.ConfigStringList("to"), m)
}

// SendEmail sends m to recipients through SMTP destination d.
func (s *Sender) SendEmail(ctx context.Context, d *Destination, to []string, m Message) error {
	if len(to) == 0 {
		return errors.New("no recipients")
	}
	from := d.ConfigString("from")
	msg := BuildEmail(from, to, m, time.Now())
	return s.SendMail(ctx, d, from, to, msg)
}

// BuildEmail formats a plain-text UTF-8 email.
func BuildEmail(from string, to []string, m Message, now time.Time) []byte {
	var b bytes.Buffer
	idBytes := make([]byte, 12)
	_, _ = rand.Read(idBytes)
	domain := "crate.local"
	if i := strings.LastIndexByte(from, '@'); i >= 0 {
		domain = strings.Trim(from[i+1:], "> ")
	}
	hdr := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	hdr("From", from)
	hdr("To", strings.Join(to, ", "))
	hdr("Subject", mime.QEncoding.Encode("utf-8", m.Title))
	hdr("Date", now.Format(time.RFC1123Z))
	hdr("Message-ID", "<"+hex.EncodeToString(idBytes)+"@"+domain+">")
	hdr("MIME-Version", "1.0")
	hdr("Content-Type", "text/plain; charset=utf-8")
	hdr("Content-Transfer-Encoding", "quoted-printable")
	hdr("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	_, _ = qp.Write([]byte(strings.ReplaceAll(textBody(m), "\n", "\r\n")))
	_ = qp.Close()
	return b.Bytes()
}

func smtpSend(ctx context.Context, d *Destination, from string, to []string, msg []byte) error {
	host := d.ConfigString("host")
	port := d.ConfigString("port")
	security := d.ConfigString("security")
	if security == "" {
		security = "starttls"
	}
	if port == "" {
		switch security {
		case "tls":
			port = "465"
		case "none":
			port = "25"
		default:
			port = "587"
		}
	}
	addr := net.JoinHostPort(host, port)
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	var err error
	if security == "tls" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: host})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(time.Minute))
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if security == "starttls" {
		if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("starttls: %w", err)
		}
	}
	if user := d.ConfigString("username"); user != "" {
		if err := c.Auth(smtp.PlainAuth("", user, d.Secrets["password"], host)); err != nil {
			return fmt.Errorf("auth: %w", err)
		}
	}
	addrOnly := func(a string) string {
		if i := strings.IndexByte(a, '<'); i >= 0 {
			return strings.Trim(a[i:], "<> ")
		}
		return strings.TrimSpace(a)
	}
	if err := c.Mail(addrOnly(from)); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(addrOnly(rcpt)); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
