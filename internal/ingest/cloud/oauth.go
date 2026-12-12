package cloud

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// OAuth flow modes.
const (
	// FlowRedirect sends the browser back to Crate's callback endpoint. Used
	// with the user's own OAuth client.
	FlowRedirect = "redirect"
	// FlowPaste is used with rclone's shared clients, which only accept a
	// localhost redirect: the user copies the address of the page the
	// browser lands on (which fails to load) back into Crate.
	FlowPaste = "paste"
)

// CallbackPath is where FlowRedirect returns to (below the base path).
const CallbackPath = "/api/v1/sources/oauth/callback"

type pendingAuth struct {
	sourceID string
	cfg      oauth2.Config
	expires  time.Time
}

// StartRequest begins connecting a source.
type StartRequest struct {
	SourceID     string `json:"sourceId"`
	RedirectURL  string `json:"redirectUrl"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// StartResult tells the UI where to send the user.
type StartResult struct {
	AuthURL     string `json:"authUrl"`
	State       string `json:"state"`
	Flow        string `json:"flow"`
	RedirectURL string `json:"redirectUrl"`
}

// StartOAuth prepares an authorization URL for an OAuth provider.
func (m *Manager) StartOAuth(ctx context.Context, req StartRequest) (*StartResult, error) {
	src, err := m.Repo.Get(ctx, req.SourceID)
	if err != nil {
		return nil, err
	}
	p := FindProvider(src.Provider)
	if p == nil || !p.OAuth {
		return nil, fmt.Errorf("%s does not use OAuth", src.Provider)
	}
	sec, _ := m.Repo.Secrets(src)
	clientID, clientSecret := strings.TrimSpace(req.ClientID), strings.TrimSpace(req.ClientSecret)
	if clientID == "" && src.Options["client_id"] != "" && req.ClientID == "" {
		clientID, clientSecret = src.Options["client_id"], sec["client_secret"]
	}
	var (
		cfg  oauth2.Config
		flow string
	)
	switch {
	case clientID != "":
		if !strings.HasSuffix(req.RedirectURL, CallbackPath) {
			return nil, fmt.Errorf("redirectUrl must end with %s", CallbackPath)
		}
		u, err := url.Parse(req.RedirectURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, errors.New("redirectUrl must be an absolute http(s) URL")
		}
		cfg = *p.oauth
		cfg.ClientID, cfg.ClientSecret, cfg.RedirectURL = clientID, clientSecret, req.RedirectURL
		flow = FlowRedirect
		src.Options["client_id"] = clientID
		if err := m.Repo.Save(ctx, src, map[string]string{"client_secret": clientSecret}); err != nil {
			return nil, err
		}
	case p.builtin != nil:
		cfg = *p.builtin
		flow = FlowPaste
		if src.Options["client_id"] != "" || sec["client_secret"] != "" {
			delete(src.Options, "client_id")
			if err := m.Repo.Save(ctx, src, map[string]string{"client_secret": ""}); err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("%s needs your own OAuth client ID and secret", p.Name)
	}
	state := randomState()
	var opts []oauth2.AuthCodeOption
	for k, v := range p.authParams {
		opts = append(opts, oauth2.SetAuthURLParam(k, v))
	}
	m.oauthMu.Lock()
	for k, v := range m.pending {
		if time.Now().After(v.expires) {
			delete(m.pending, k)
		}
	}
	m.pending[state] = &pendingAuth{sourceID: src.ID, cfg: cfg, expires: time.Now().Add(20 * time.Minute)}
	m.oauthMu.Unlock()
	return &StartResult{AuthURL: cfg.AuthCodeURL(state, opts...), State: state, Flow: flow, RedirectURL: cfg.RedirectURL}, nil
}

func randomState() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ParseCallback extracts state, code and the full query from a pasted
// redirect address (or a bare query string).
func ParseCallback(input string) (url.Values, error) {
	input = strings.TrimSpace(input)
	if i := strings.IndexByte(input, '?'); i >= 0 {
		input = input[i+1:]
	}
	if i := strings.IndexByte(input, '#'); i >= 0 {
		input = input[:i]
	}
	q, err := url.ParseQuery(input)
	if err != nil {
		return nil, errors.New("that doesn't look like the address from your browser")
	}
	return q, nil
}

var pcloudHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+pcloud\.com$`)

// CompleteOAuth exchanges the authorization code from a callback query and
// stores the token on the source.
func (m *Manager) CompleteOAuth(ctx context.Context, q url.Values) (*Source, error) {
	if e := q.Get("error"); e != "" {
		msg := e
		if d := q.Get("error_description"); d != "" {
			msg += ": " + d
		}
		return nil, fmt.Errorf("the provider refused access (%s)", msg)
	}
	state, code := q.Get("state"), q.Get("code")
	m.oauthMu.Lock()
	p := m.pending[state]
	delete(m.pending, state)
	m.oauthMu.Unlock()
	if p == nil || time.Now().After(p.expires) {
		return nil, errors.New("this sign-in link expired; please start connecting again")
	}
	if code == "" {
		return nil, errors.New("no authorization code in the address")
	}
	src, err := m.Repo.Get(ctx, p.sourceID)
	if err != nil {
		return nil, err
	}
	cfg := p.cfg
	if src.Provider == "pcloud" {
		host := strings.ToLower(q.Get("hostname"))
		if host == "" {
			host = "api.pcloud.com"
		}
		if !pcloudHost.MatchString(host) {
			return nil, errors.New("unexpected pCloud hostname")
		}
		cfg.Endpoint.TokenURL = "https://" + host + "/oauth2_token"
		src.Options["hostname"] = host
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tok, err := cfg.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("could not finish signing in: %w", err)
	}
	return m.storeToken(ctx, src, tok)
}

// SetToken stores a token pasted from `rclone authorize`.
func (m *Manager) SetToken(ctx context.Context, id, raw string) (*Source, error) {
	src, err := m.Repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	start, end := strings.IndexByte(raw, '{'), strings.LastIndexByte(raw, '}')
	if start < 0 || end < start {
		return nil, errors.New("paste the token JSON printed by rclone authorize")
	}
	var tok oauth2.Token
	if err := json.Unmarshal([]byte(raw[start:end+1]), &tok); err != nil || tok.AccessToken == "" {
		return nil, errors.New("that token is not valid JSON with an access_token")
	}
	return m.storeToken(ctx, src, &tok)
}

func (m *Manager) storeToken(ctx context.Context, src *Source, tok *oauth2.Token) (*Source, error) {
	b, err := json.Marshal(tok)
	if err != nil {
		return nil, err
	}
	if src.Provider == "onedrive" && src.Options["drive_id"] == "" {
		id, typ, err := oneDriveDefaultDrive(ctx, tok.AccessToken)
		if err != nil {
			return nil, fmt.Errorf("signed in, but could not find your OneDrive: %w", err)
		}
		src.Options["drive_id"], src.Options["drive_type"] = id, typ
	}
	if err := m.Repo.Save(ctx, src, map[string]string{"token": string(b)}); err != nil {
		return nil, err
	}
	return src, nil
}

var graphURL = "https://graph.microsoft.com/v1.0/me/drive"

func oneDriveDefaultDrive(ctx context.Context, accessToken string) (id, driveType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, graphURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("graph API returned %s", res.Status)
	}
	var body struct {
		ID        string `json:"id"`
		DriveType string `json:"driveType"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", "", err
	}
	if body.ID == "" {
		return "", "", errors.New("no drive found")
	}
	return body.ID, body.DriveType, nil
}
