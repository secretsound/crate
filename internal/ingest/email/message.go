// Package email ingests documents from IMAP mailboxes and .eml files:
// account and rule configuration, message parsing, rule matching,
// plus-address tag mapping and rendering message bodies to PDF.
package email

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/mail"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/emersion/go-message/charset" // decode non-UTF-8 charsets
	gomail "github.com/emersion/go-message/mail"
)

// maxPartBytes caps a single decoded MIME part.
const maxPartBytes = 200 << 20

// Address is a parsed mailbox address.
type Address struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func (a Address) String() string {
	if a.Name == "" {
		return a.Address
	}
	return fmt.Sprintf("%s <%s>", a.Name, a.Address)
}

// Attachment is a file part of a message.
type Attachment struct {
	Filename    string
	ContentType string
	Inline      bool
	Data        []byte
}

// Message is a parsed email.
type Message struct {
	Subject   string
	From      []Address
	To        []Address
	Cc        []Address
	Date      time.Time
	MessageID string
	// Recipients holds every address the message was delivered to (To, Cc,
	// Delivered-To, X-Original-To, Envelope-To), lower-cased.
	Recipients  []string
	Text        string
	HTML        string
	Attachments []Attachment
}

// FromAddress returns the first sender address or "".
func (m *Message) FromAddress() string {
	if len(m.From) == 0 {
		return ""
	}
	return m.From[0].Address
}

// ParseMessage reads an RFC 5322 message.
func ParseMessage(r io.Reader) (*Message, error) {
	mr, err := gomail.CreateReader(r)
	if err != nil && mr == nil {
		return nil, fmt.Errorf("parse email: %w", err)
	}
	defer mr.Close()
	h := mr.Header
	m := &Message{}
	m.Subject, _ = h.Subject()
	if m.Subject == "" {
		m.Subject = h.Get("Subject")
	}
	m.Date, _ = h.Date()
	m.MessageID, _ = h.MessageID()
	m.From = addresses(h, "From")
	m.To = addresses(h, "To")
	m.Cc = addresses(h, "Cc")
	seen := map[string]bool{}
	addRcpt := func(a string) {
		a = strings.ToLower(strings.TrimSpace(strings.Trim(a, "<>")))
		if a != "" && !seen[a] {
			seen[a] = true
			m.Recipients = append(m.Recipients, a)
		}
	}
	for _, a := range append(append([]Address{}, m.To...), m.Cc...) {
		addRcpt(a.Address)
	}
	for _, k := range []string{"Delivered-To", "X-Original-To", "Envelope-To", "X-Envelope-To"} {
		for _, v := range h.Values(k) {
			for _, part := range strings.Split(v, ",") {
				if a, err := mail.ParseAddress(strings.TrimSpace(part)); err == nil {
					addRcpt(a.Address)
				} else {
					addRcpt(part)
				}
			}
		}
	}

	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			break // keep the headers and whatever body was readable
		}
		data, err := io.ReadAll(io.LimitReader(p.Body, maxPartBytes))
		if err != nil {
			continue
		}
		switch ph := p.Header.(type) {
		case *gomail.InlineHeader:
			ct, params, _ := ph.ContentType()
			name := params["name"]
			if name == "" {
				if _, dp, err := ph.ContentDisposition(); err == nil {
					name = dp["filename"]
				}
			}
			switch {
			case ct == "text/plain" && name == "":
				if m.Text == "" {
					m.Text = string(data)
				} else {
					m.Text += "\n\n" + string(data)
				}
			case ct == "text/html" && name == "":
				if m.HTML == "" {
					m.HTML = string(data)
				}
			case ct == "message/rfc822":
				m.Attachments = append(m.Attachments, Attachment{Filename: nameOr(name, "forwarded.eml"), ContentType: ct, Data: data})
			default:
				if name == "" {
					name = "inline" + extFor(ct)
				}
				m.Attachments = append(m.Attachments, Attachment{Filename: decodeName(name), ContentType: ct, Inline: true, Data: data})
			}
		case *gomail.AttachmentHeader:
			name, _ := ph.Filename()
			ct, _, _ := ph.ContentType()
			if name == "" {
				name = "attachment" + extFor(ct)
			}
			m.Attachments = append(m.Attachments, Attachment{Filename: decodeName(name), ContentType: ct, Data: data})
		}
	}
	return m, nil
}

func addresses(h gomail.Header, key string) []Address {
	list, err := h.AddressList(key)
	if err != nil || len(list) == 0 {
		raw := strings.TrimSpace(h.Get(key))
		if raw == "" {
			return nil
		}
		return []Address{{Address: raw}}
	}
	out := make([]Address, 0, len(list))
	for _, a := range list {
		out = append(out, Address{Name: a.Name, Address: a.Address})
	}
	return out
}

func nameOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func decodeName(s string) string {
	dec := new(mime.WordDecoder)
	if d, err := dec.DecodeHeader(s); err == nil {
		s = d
	}
	return filepath.Base(strings.ReplaceAll(s, "\\", "/"))
}

func extFor(ct string) string {
	switch ct {
	case "application/pdf":
		return ".pdf"
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "text/plain":
		return ".txt"
	case "text/html":
		return ".html"
	}
	if exts, _ := mime.ExtensionsByType(ct); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// BodyText returns the plain-text body, deriving it from HTML if needed.
func (m *Message) BodyText() string {
	if strings.TrimSpace(m.Text) != "" {
		return m.Text
	}
	if m.HTML != "" {
		return HTMLToText(m.HTML)
	}
	return ""
}

// Summary is a short header block used in document notes.
func (m *Message) Summary() string {
	var b bytes.Buffer
	if len(m.From) > 0 {
		fmt.Fprintf(&b, "From: %s\n", m.From[0])
	}
	if len(m.To) > 0 {
		fmt.Fprintf(&b, "To: %s\n", joinAddrs(m.To))
	}
	if !m.Date.IsZero() {
		fmt.Fprintf(&b, "Date: %s\n", m.Date.Format(time.RFC1123Z))
	}
	if m.Subject != "" {
		fmt.Fprintf(&b, "Subject: %s\n", m.Subject)
	}
	return strings.TrimSpace(b.String())
}

func joinAddrs(as []Address) string {
	parts := make([]string, len(as))
	for i, a := range as {
		parts[i] = a.String()
	}
	return strings.Join(parts, ", ")
}
