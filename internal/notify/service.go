// Package notify delivers notifications: reusable destinations (email,
// webhooks, chat and push services), in-app notifications and Web Push, with
// per-user preferences and quiet hours. Destination secrets are encrypted at
// rest.
package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/events"
	"github.com/crate-docs/crate/internal/store"
)

// EventNotification is the SSE event published when a user gets an in-app
// notification.
const EventNotification = "notification"

// Service is the notification hub.
type Service struct {
	st     *store.Store
	keys   Sealer
	Sender *Sender
	broker *events.Broker
	log    *slog.Logger
	Now    func() time.Time

	mu     sync.Mutex
	origin string
	vapid  *VAPIDKeys
}

// New creates the service.
func New(st *store.Store, keys Sealer, broker *events.Broker, log *slog.Logger) *Service {
	return &Service{st: st, keys: keys, Sender: NewSender(), broker: broker, log: log, Now: time.Now}
}

// ErrInvalid wraps validation errors.
var ErrInvalid = store.ErrInvalidInput

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// ---- links

// ObserveOrigin remembers where the UI is reachable (scheme://host/base),
// used for links when no publicUrl setting exists.
func (s *Service) ObserveOrigin(origin string) {
	s.mu.Lock()
	s.origin = strings.TrimRight(origin, "/")
	s.mu.Unlock()
}

// AppURL returns the base URL for links in notifications.
func (s *Service) AppURL(ctx context.Context) string {
	if settings, err := s.st.GetSettings(ctx); err == nil {
		var u string
		if raw, ok := settings["publicUrl"]; ok && json.Unmarshal(raw, &u) == nil && u != "" {
			return strings.TrimRight(u, "/")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.origin
}

// DocumentLink returns an absolute link to a document, or "" if the app URL
// is unknown.
func (s *Service) DocumentLink(ctx context.Context, id string) string {
	base := s.AppURL(ctx)
	if base == "" || id == "" {
		return ""
	}
	return base + "/documents/" + url.PathEscape(id)
}

// ---- destinations

const destCols = `id, name, provider, config, secrets, enabled, created_by, created_at, updated_at, last_used_at, last_error`

func (s *Service) scanDestination(row interface{ Scan(...any) error }) (*Destination, error) {
	var (
		d                  Destination
		cfg, sealed        string
		ct, ut, lastUsedAt store.NullTime
	)
	if err := row.Scan(&d.ID, &d.Name, &d.Provider, &cfg, &sealed, &d.Enabled, &d.CreatedBy, &ct, &ut, &lastUsedAt, &d.LastError); err != nil {
		return nil, store.MapErr(err)
	}
	d.CreatedAt, d.UpdatedAt, d.LastUsedAt = ct.Time, ut.Time, lastUsedAt.Ptr()
	d.Config = map[string]any{}
	_ = json.Unmarshal([]byte(cfg), &d.Config)
	d.Secrets = map[string]string{}
	if pt, err := s.keys.Open(sealed); err != nil {
		d.LastError = err.Error()
	} else if len(pt) > 0 {
		_ = json.Unmarshal(pt, &d.Secrets)
	}
	d.SecretFields = []string{}
	for k, v := range d.Secrets {
		if v != "" {
			d.SecretFields = append(d.SecretFields, k)
		}
	}
	sort.Strings(d.SecretFields)
	return &d, nil
}

// ListDestinations returns all destinations by name.
func (s *Service) ListDestinations(ctx context.Context) ([]*Destination, error) {
	rows, err := s.st.Query(ctx, `SELECT `+destCols+` FROM notification_destinations ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Destination{}
	for rows.Next() {
		d, err := s.scanDestination(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDestination returns a destination including decrypted secrets.
func (s *Service) GetDestination(ctx context.Context, id string) (*Destination, error) {
	return s.scanDestination(s.st.QueryRow(ctx, `SELECT `+destCols+` FROM notification_destinations WHERE id = ?`, id))
}

// DestinationInput creates or patches a destination. Absent fields are kept
// on update. Secrets: a non-empty string sets, "" or absent keeps, null clears.
type DestinationInput struct {
	Name     *string            `json:"name"`
	Provider *string            `json:"provider"`
	Config   map[string]any     `json:"config"`
	Secrets  map[string]*string `json:"secrets"`
	Enabled  *bool              `json:"enabled"`
}

func (s *Service) apply(d *Destination, in DestinationInput) error {
	if in.Name != nil {
		d.Name = strings.TrimSpace(*in.Name)
	}
	if in.Provider != nil {
		d.Provider = *in.Provider
	}
	if in.Config != nil {
		d.Config = in.Config
	}
	if in.Enabled != nil {
		d.Enabled = *in.Enabled
	}
	spec, ok := Provider(d.Provider)
	if !ok {
		return invalid("unknown provider %q", d.Provider)
	}
	for k, v := range in.Secrets {
		if !slices.Contains(spec.Secrets, k) {
			return invalid("unknown secret %q for %s", k, d.Provider)
		}
		switch {
		case v == nil:
			delete(d.Secrets, k)
		case *v != "":
			d.Secrets[k] = *v
		}
	}
	// Secrets for another provider would linger after a provider change.
	for k := range d.Secrets {
		if !slices.Contains(spec.Secrets, k) {
			delete(d.Secrets, k)
		}
	}
	return validateDestination(d, spec)
}

func validateDestination(d *Destination, spec *ProviderSpec) error {
	if d.Name == "" {
		return invalid("name is required")
	}
	if len(d.Name) > 100 {
		return invalid("name is too long")
	}
	for _, k := range spec.RequiredConfig {
		if d.ConfigString(k) == "" && len(d.ConfigStringList(k)) == 0 {
			return invalid("%s is required", k)
		}
	}
	for _, k := range spec.RequiredSecrets {
		if d.Secrets[k] == "" {
			return invalid("%s is required", k)
		}
	}
	for _, k := range []string{"url", "server", "homeserver"} {
		if v := d.ConfigString(k); v != "" && !validHTTPURL(v) {
			return invalid("%s must be an http(s) URL", k)
		}
	}
	if v := d.Secrets["webhookUrl"]; v != "" && !validHTTPURL(v) {
		return invalid("webhookUrl must be an http(s) URL")
	}
	if t := d.ConfigString("bodyTemplate"); t != "" {
		if err := Validate(t); err != nil {
			return invalid("bodyTemplate: %v", err)
		}
	}
	if d.Provider == ProviderSMTP {
		if sec := d.ConfigString("security"); sec != "" && sec != "starttls" && sec != "tls" && sec != "none" {
			return invalid("security must be starttls, tls or none")
		}
	}
	return nil
}

func validHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (s *Service) sealSecrets(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return s.keys.Seal(b)
}

// CreateDestination validates and stores a new destination.
func (s *Service) CreateDestination(ctx context.Context, in DestinationInput, createdBy *string) (*Destination, error) {
	d := &Destination{ID: store.NewID(), Enabled: true, Config: map[string]any{}, Secrets: map[string]string{}}
	if err := s.apply(d, in); err != nil {
		return nil, err
	}
	sealed, err := s.sealSecrets(d.Secrets)
	if err != nil {
		return nil, err
	}
	cfg, _ := json.Marshal(d.Config)
	t := s.Now().UTC()
	if _, err := s.st.Exec(ctx, `INSERT INTO notification_destinations (id, name, provider, config, secrets, enabled, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, d.ID, d.Name, d.Provider, string(cfg), sealed, d.Enabled, createdBy, s.st.TS(t), s.st.TS(t)); err != nil {
		return nil, err
	}
	return s.GetDestination(ctx, d.ID)
}

// UpdateDestination patches a destination.
func (s *Service) UpdateDestination(ctx context.Context, id string, in DestinationInput) (*Destination, error) {
	d, err := s.GetDestination(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.apply(d, in); err != nil {
		return nil, err
	}
	sealed, err := s.sealSecrets(d.Secrets)
	if err != nil {
		return nil, err
	}
	cfg, _ := json.Marshal(d.Config)
	if err := store.Affected(s.st.Exec(ctx, `UPDATE notification_destinations SET name = ?, provider = ?, config = ?, secrets = ?, enabled = ?, updated_at = ?
		WHERE id = ?`, d.Name, d.Provider, string(cfg), sealed, d.Enabled, s.st.TS(s.Now()), id)); err != nil {
		return nil, err
	}
	return s.GetDestination(ctx, id)
}

// PreviewDestination validates in without saving it, starting from the
// saved destination id when given (so masked secrets can stay unset).
func (s *Service) PreviewDestination(ctx context.Context, id string, in DestinationInput) (*Destination, error) {
	d := &Destination{Config: map[string]any{}, Secrets: map[string]string{}}
	if id != "" {
		saved, err := s.GetDestination(ctx, id)
		if err != nil {
			return nil, err
		}
		d = saved
	}
	if err := s.apply(d, in); err != nil {
		return nil, err
	}
	d.Enabled = true
	return d, nil
}

// DeleteDestination removes a destination.
func (s *Service) DeleteDestination(ctx context.Context, id string) error {
	return store.Affected(s.st.Exec(ctx, `DELETE FROM notification_destinations WHERE id = ?`, id))
}

// Deliver sends m to destination d and records the outcome.
func (s *Service) Deliver(ctx context.Context, d *Destination, m Message, ref Ref) error {
	if !d.Enabled {
		return fmt.Errorf("destination %q is turned off", d.Name)
	}
	m = s.redact(ctx, m, ref)
	var err error
	if d.Provider == ProviderCrate {
		err = s.NotifyUsers(ctx, d.ConfigStringList("userIds"), m, ref)
	} else {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err = s.Sender.Send(sendCtx, d, m)
		cancel()
	}
	msg := ""
	if err != nil {
		msg = truncateRunes(err.Error(), 500)
	}
	if _, uerr := s.st.Exec(context.WithoutCancel(ctx), `UPDATE notification_destinations SET last_used_at = ?, last_error = ? WHERE id = ?`,
		s.st.TS(s.Now()), msg, d.ID); uerr != nil {
		s.log.Warn("record destination result", "err", uerr)
	}
	return err
}

// DeliverTo loads a destination by ID and delivers m.
func (s *Service) DeliverTo(ctx context.Context, destinationID string, m Message, ref Ref) error {
	d, err := s.GetDestination(ctx, destinationID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("notification destination no longer exists")
		}
		return err
	}
	return s.Deliver(ctx, d, m, ref)
}

// TestMessage is sent by the "Send test" button.
func (s *Service) TestMessage(ctx context.Context) Message {
	link := s.AppURL(ctx)
	data := TemplateData{Event: "test", Today: s.Now().Format("2006-01-02"), Now: s.Now(), AppURL: link}
	return Message{
		Title: "Test notification from Crate",
		Body:  "If you can read this, this destination works.",
		Link:  link, Event: "test", Data: &data,
	}
}

// ---- in-app notifications and users

// activeUserIDs returns IDs of enabled users, or the given IDs filtered to
// existing enabled users.
func (s *Service) activeUsers(ctx context.Context, ids []string) ([]store.User, error) {
	all, err := s.st.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	var out []store.User
	for _, u := range all {
		if u.Disabled {
			continue
		}
		if len(ids) == 0 || slices.Contains(ids, u.ID) {
			out = append(out, u)
		}
	}
	return out, nil
}

// NotifyUsers stores an in-app notification for each user (all users when
// userIDs is empty) and sends push/email according to their preferences.
func (s *Service) NotifyUsers(ctx context.Context, userIDs []string, m Message, ref Ref) error {
	users, err := s.activeUsers(ctx, userIDs)
	if err != nil {
		return err
	}
	users = s.whoCanSee(ctx, users, ref)
	m = s.redact(ctx, m, ref)
	if len(users) == 0 {
		return errors.New("no matching users")
	}
	level := ref.Level
	if level == "" {
		level = "info"
	}
	now := s.Now().UTC()
	var firstErr error
	for _, u := range users {
		link := m.Link
		if ref.DocumentID != "" {
			link = "/documents/" + ref.DocumentID // in-app links are app-relative
		}
		if _, err := s.st.Exec(ctx, `INSERT INTO notifications (id, user_id, title, body, link, level, rule_id, document_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, store.NewID(), u.ID, truncateRunes(m.Title, 300), truncateRunes(m.Body, 4000), link, level,
			nullable(ref.RuleID), nullable(ref.DocumentID), s.st.TS(now)); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if s.broker != nil {
			s.broker.Publish(EventNotification, map[string]string{"userId": u.ID})
		}
		prefs, err := s.Preferences(ctx, u.ID)
		if err != nil {
			continue
		}
		until, quiet := prefs.QuietHours.Until(now)
		if prefs.Push {
			p := PushPayload{Title: m.Title, Body: m.Body, URL: m.Link, Tag: ref.RuleID}
			if quiet {
				s.enqueue(ctx, u.ID, "push", p, until)
			} else {
				s.pushToUser(ctx, u.ID, p)
			}
		}
		if prefs.Email && u.Email != "" {
			if quiet {
				s.enqueue(ctx, u.ID, "email", m, until)
			} else if err := s.emailUser(ctx, u.Email, m); err != nil {
				s.log.Warn("email notification", "user", u.ID, "err", err)
			}
		}
	}
	return firstErr
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ListNotifications returns a user's newest notifications and the unread count.
func (s *Service) ListNotifications(ctx context.Context, userID string, unreadOnly bool, limit int) ([]Notification, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, title, body, link, level, rule_id, document_id, read_at, created_at FROM notifications WHERE user_id = ?`
	if unreadOnly {
		q += ` AND read_at IS NULL`
	}
	rows, err := s.st.Query(ctx, q+` ORDER BY created_at DESC, id DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Notification{}
	for rows.Next() {
		var (
			n      Notification
			ra, ct store.NullTime
		)
		if err := rows.Scan(&n.ID, &n.Title, &n.Body, &n.Link, &n.Level, &n.RuleID, &n.DocumentID, &ra, &ct); err != nil {
			return nil, 0, err
		}
		n.ReadAt, n.CreatedAt = ra.Ptr(), ct.Time
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var unread int
	err = s.st.QueryRow(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND read_at IS NULL`, userID).Scan(&unread)
	return out, unread, err
}

// MarkRead marks the given notifications (or all when ids is empty) read
// or unread.
func (s *Service) MarkRead(ctx context.Context, userID string, ids []string, read bool) error {
	var readAt any
	if read {
		readAt = s.st.TS(s.Now())
	}
	q := `UPDATE notifications SET read_at = ? WHERE user_id = ?`
	args := []any{readAt, userID}
	if len(ids) > 0 {
		q += ` AND id IN (` + store.Placeholders(len(ids)) + `)`
		for _, id := range ids {
			args = append(args, id)
		}
	}
	_, err := s.st.Exec(ctx, q, args...)
	return err
}

// ---- preferences

// Preferences returns a user's settings (defaults if never saved).
func (s *Service) Preferences(ctx context.Context, userID string) (Preferences, error) {
	var raw string
	err := s.st.QueryRow(ctx, `SELECT prefs FROM notification_preferences WHERE user_id = ?`, userID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPreferences(), nil
	}
	if err != nil {
		return Preferences{}, err
	}
	return decodePrefs(raw), nil
}

// SetPreferences validates and saves a user's settings.
func (s *Service) SetPreferences(ctx context.Context, userID string, p Preferences) error {
	if err := p.QuietHours.Validate(); err != nil {
		return invalid("%v", err)
	}
	b, _ := json.Marshal(p)
	_, err := s.st.Exec(ctx, `INSERT INTO notification_preferences (user_id, prefs, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET prefs = EXCLUDED.prefs, updated_at = EXCLUDED.updated_at`, userID, string(b), s.st.TS(s.Now()))
	return err
}

// ---- email for users

// userMailer returns the SMTP destination marked for personal emails.
func (s *Service) userMailer(ctx context.Context) (*Destination, error) {
	list, err := s.ListDestinations(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		if d.Provider == ProviderSMTP && d.Enabled && d.ConfigBool("useForUsers") {
			return d, nil
		}
	}
	return nil, errors.New("no email server is set up for personal notifications")
}

func (s *Service) emailUser(ctx context.Context, to string, m Message) error {
	d, err := s.userMailer(ctx)
	if err != nil {
		return err
	}
	return s.Sender.SendEmail(ctx, d, []string{to}, m)
}

// EmailAddress sends m to any address through the email server marked for
// personal emails. It errors when none is set up.
func (s *Service) EmailAddress(ctx context.Context, to string, m Message) error {
	return s.emailUser(ctx, to, m)
}

// CanEmail reports whether an email server is set up for personal emails.
func (s *Service) CanEmail(ctx context.Context) bool {
	_, err := s.userMailer(ctx)
	return err == nil
}

// ---- web push

// VAPIDPublicKey returns the server's push key, generating it on first use.
func (s *Service) VAPIDPublicKey(ctx context.Context) (string, error) {
	k, err := s.vapidKeys(ctx)
	if err != nil {
		return "", err
	}
	return k.Public, nil
}

func (s *Service) vapidKeys(ctx context.Context) (*VAPIDKeys, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vapid != nil {
		return s.vapid, nil
	}
	load := func() (*VAPIDKeys, error) {
		var sealed string
		if err := s.st.QueryRow(ctx, `SELECT value FROM notify_keys WHERE name = 'vapid'`).Scan(&sealed); err != nil {
			return nil, err
		}
		der, err := s.keys.Open(sealed)
		if err != nil {
			return nil, err
		}
		return ParseVAPID(der)
	}
	k, err := load()
	if errors.Is(err, sql.ErrNoRows) {
		gen, gerr := GenerateVAPID()
		if gerr != nil {
			return nil, gerr
		}
		der, _ := MarshalVAPID(gen)
		sealed, serr := s.keys.Seal(der)
		if serr != nil {
			return nil, serr
		}
		if _, err := s.st.Exec(ctx, `INSERT INTO notify_keys (name, value, created_at) VALUES ('vapid', ?, ?) ON CONFLICT (name) DO NOTHING`,
			sealed, s.st.TS(s.Now())); err != nil {
			return nil, err
		}
		k, err = load()
	}
	if err != nil {
		return nil, err
	}
	s.vapid = k
	return k, nil
}

// Subscribe stores (or re-assigns) a browser push subscription.
func (s *Service) Subscribe(ctx context.Context, userID string, sub PushSubscription, userAgent string) error {
	if !validHTTPURL(sub.Endpoint) || !strings.HasPrefix(sub.Endpoint, "https://") {
		return invalid("endpoint must be an https URL")
	}
	if p, err := decodeB64(sub.P256dh); err != nil || len(p) != 65 {
		return invalid("keys.p256dh is invalid")
	}
	if a, err := decodeB64(sub.Auth); err != nil || len(a) < 16 {
		return invalid("keys.auth is invalid")
	}
	_, err := s.st.Exec(ctx, `INSERT INTO push_subscriptions (id, user_id, endpoint, p256dh, auth, user_agent, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, user_agent = EXCLUDED.user_agent`,
		store.NewID(), userID, sub.Endpoint, sub.P256dh, sub.Auth, truncateRunes(userAgent, 300), s.st.TS(s.Now()))
	return err
}

// Unsubscribe removes a user's subscription by endpoint.
func (s *Service) Unsubscribe(ctx context.Context, userID, endpoint string) error {
	_, err := s.st.Exec(ctx, `DELETE FROM push_subscriptions WHERE user_id = ? AND endpoint = ?`, userID, endpoint)
	return err
}

// CountSubscriptions returns how many devices a user has subscribed.
func (s *Service) CountSubscriptions(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.st.QueryRow(ctx, `SELECT COUNT(*) FROM push_subscriptions WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

func (s *Service) pushSubject(ctx context.Context) string {
	if u := s.AppURL(ctx); strings.HasPrefix(u, "https://") {
		return u
	}
	return "mailto:notifications@crate.invalid"
}

func (s *Service) pushToUser(ctx context.Context, userID string, p PushPayload) {
	rows, err := s.st.Query(ctx, `SELECT endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = ?`, userID)
	if err != nil {
		return
	}
	var subs []PushSubscription
	for rows.Next() {
		var sub PushSubscription
		if rows.Scan(&sub.Endpoint, &sub.P256dh, &sub.Auth) == nil {
			subs = append(subs, sub)
		}
	}
	rows.Close()
	if len(subs) == 0 {
		return
	}
	keys, err := s.vapidKeys(ctx)
	if err != nil {
		s.log.Warn("web push keys", "err", err)
		return
	}
	if strings.HasPrefix(p.URL, "/") {
		p.URL = s.AppURL(ctx) + p.URL
	}
	subject := s.pushSubject(ctx)
	for _, sub := range subs {
		sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := s.Sender.SendPush(sendCtx, keys, subject, sub, p)
		cancel()
		if errors.Is(err, ErrSubscriptionGone) {
			_, _ = s.st.Exec(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ?`, sub.Endpoint)
		} else if err != nil {
			s.log.Warn("web push", "user", userID, "err", err)
		}
	}
}

// ---- outbox (quiet hours)

func (s *Service) enqueue(ctx context.Context, userID, channel string, payload any, after time.Time) {
	b, _ := json.Marshal(payload)
	if _, err := s.st.Exec(ctx, `INSERT INTO notification_outbox (id, user_id, channel, payload, deliver_after, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		store.NewID(), userID, channel, string(b), s.st.TS(after), s.st.TS(s.Now())); err != nil {
		s.log.Warn("defer notification", "err", err)
	}
}

// FlushOutbox delivers deferred notifications that are due and returns how
// many were sent.
func (s *Service) FlushOutbox(ctx context.Context) (int, error) {
	rows, err := s.st.Query(ctx, `SELECT o.id, o.user_id, o.channel, o.payload, u.email FROM notification_outbox o
		JOIN users u ON u.id = o.user_id WHERE o.deliver_after <= ? ORDER BY o.deliver_after LIMIT 200`, s.st.TS(s.Now()))
	if err != nil {
		return 0, err
	}
	type item struct{ id, user, channel, payload, email string }
	var due []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.user, &it.channel, &it.payload, &it.email); err == nil {
			due = append(due, it)
		}
	}
	rows.Close()
	n := 0
	for _, it := range due {
		res, err := s.st.Exec(ctx, `DELETE FROM notification_outbox WHERE id = ?`, it.id)
		if err != nil {
			continue
		}
		if c, _ := res.RowsAffected(); c == 0 {
			continue // claimed elsewhere
		}
		switch it.channel {
		case "push":
			var p PushPayload
			if json.Unmarshal([]byte(it.payload), &p) == nil {
				s.pushToUser(ctx, it.user, p)
			}
		case "email":
			var m Message
			if json.Unmarshal([]byte(it.payload), &m) == nil && it.email != "" {
				if err := s.emailUser(ctx, it.email, m); err != nil {
					s.log.Warn("deferred email", "user", it.user, "err", err)
				}
			}
		}
		n++
	}
	return n, nil
}

// Run flushes the outbox every minute and prunes old read notifications.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	lastPrune := time.Time{}
	for {
		if _, err := s.FlushOutbox(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("flush notification outbox", "err", err)
		}
		if time.Since(lastPrune) > 6*time.Hour {
			lastPrune = time.Now()
			_, _ = s.st.Exec(ctx, `DELETE FROM notifications WHERE read_at IS NOT NULL AND created_at < ?`,
				s.st.TS(s.Now().AddDate(0, 0, -90)))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// redact removes the content from messages about secret documents: nobody
// gets a preview of those in a notification, push or email.
func (s *Service) redact(ctx context.Context, m Message, ref Ref) Message {
	if ref.DocumentID == "" || s.st.DocumentSensitivity(ctx, ref.DocumentID) != access.Secret {
		return m
	}
	m.Title, m.Body, m.Data = "A secret document changed", "Open Crate to see it.", nil
	return m
}

// whoCanSee keeps the users who may see the document a notification is
// about, so a teen or guest never learns about documents they cannot open.
func (s *Service) whoCanSee(ctx context.Context, users []store.User, ref Ref) []store.User {
	if ref.DocumentID == "" {
		return users
	}
	out := users[:0:0]
	for i := range users {
		if s.st.UserCanSeeDocument(ctx, &users[i], ref.DocumentID) {
			out = append(out, users[i])
		}
	}
	return out
}
