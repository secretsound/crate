package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-sasl"
)

// Dialer opens an authenticated IMAP connection.
type Dialer func(ctx context.Context, cfg AccountConfig, creds Credentials) (*imapclient.Client, error)

// Dial connects and logs in using the account settings.
func Dial(ctx context.Context, cfg AccountConfig, creds Credentials) (*imapclient.Client, error) {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	d := &net.Dialer{Timeout: 20 * time.Second}
	if dl, ok := ctx.Deadline(); ok {
		d.Deadline = dl
	}
	opts := &imapclient.Options{Dialer: d, TLSConfig: &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}}
	var (
		c   *imapclient.Client
		err error
	)
	switch cfg.Security {
	case SecurityStartTLS:
		c, err = imapclient.DialStartTLS(addr, opts)
	case SecurityNone:
		c, err = imapclient.DialInsecure(addr, opts)
	default:
		c, err = imapclient.DialTLS(addr, opts)
	}
	if err != nil {
		return nil, friendlyDialError(err)
	}
	if err := login(c, cfg, creds); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func login(c *imapclient.Client, cfg AccountConfig, creds Credentials) error {
	if cfg.AuthType == AuthOAuth2 {
		if creds.AccessToken == "" {
			return errors.New("no OAuth2 access token configured")
		}
		if err := c.Authenticate(&xoauth2{user: cfg.Username, token: creds.AccessToken}); err != nil {
			return fmt.Errorf("sign-in failed: %w", err)
		}
		return nil
	}
	if creds.Password == "" {
		return errors.New("no password configured")
	}
	if err := c.Login(cfg.Username, creds.Password).Wait(); err != nil {
		return fmt.Errorf("sign-in failed (check the username and app password): %w", err)
	}
	return nil
}

func friendlyDialError(err error) error {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Errorf("could not reach the server (timed out): %w", err)
	}
	var tlsErr *tls.RecordHeaderError
	if errors.As(err, &tlsErr) {
		return fmt.Errorf("the server did not answer with TLS; try STARTTLS or a different port: %w", err)
	}
	return fmt.Errorf("could not connect: %w", err)
}

// xoauth2 implements the XOAUTH2 SASL mechanism used by Gmail and Outlook.
type xoauth2 struct{ user, token string }

func (x *xoauth2) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + x.user + "\x01auth=Bearer " + x.token + "\x01\x01"), nil
}

func (x *xoauth2) Next(challenge []byte) ([]byte, error) {
	// The server sends an error JSON as a challenge; answer empty to get
	// the final failure response.
	return []byte{}, nil
}

var _ sasl.Client = (*xoauth2)(nil)

// ListFolders returns all selectable mailbox names, INBOX first.
func ListFolders(c *imapclient.Client) ([]string, error) {
	list, err := c.List("", "*", nil).Collect()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range list {
		skip := false
		for _, a := range l.Attrs {
			if a == imap.MailboxAttrNoSelect || a == imap.MailboxAttrNonExistent {
				skip = true
			}
		}
		if !skip {
			out = append(out, l.Mailbox)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i] == "INBOX" {
			return true
		}
		if out[j] == "INBOX" {
			return false
		}
		return out[i] < out[j]
	})
	return out, nil
}

// applyPostAction runs the rule's post-action on one message.
func applyPostAction(c *imapclient.Client, rule *RuleConfig, uid imap.UID) error {
	set := imap.UIDSetNum(uid)
	switch rule.PostAction {
	case PostRead:
		return c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close()
	case PostFlag:
		return c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagFlagged}}, nil).Close()
	case PostMove:
		_, err := c.Move(set, rule.PostActionFolder).Wait()
		if err != nil {
			// The target may not exist yet.
			if cerr := c.Create(rule.PostActionFolder, nil).Wait(); cerr == nil {
				_, err = c.Move(set, rule.PostActionFolder).Wait()
			}
		}
		return err
	case PostDelete:
		if err := c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Close(); err != nil {
			return err
		}
		if c.Caps().Has(imap.CapUIDPlus) {
			return c.UIDExpunge(set).Close()
		}
		return c.Expunge().Close()
	}
	return nil
}
