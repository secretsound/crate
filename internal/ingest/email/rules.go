package email

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// What a rule imports.
const (
	ConsumeAttachments = "attachments"
	ConsumeEmail       = "email" // the message rendered as PDF
	ConsumeBoth        = "both"
)

// Post-actions applied to a message after a successful import.
const (
	PostNone   = "none"
	PostRead   = "read"
	PostFlag   = "flag"
	PostMove   = "move"
	PostDelete = "delete"
)

// Rule decides which messages of an account are imported and how.
type Rule struct {
	ID        string    `json:"id"`
	AccountID string    `json:"accountId"`
	Position  int       `json:"position"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
	RuleConfig
}

// RuleConfig is the user-editable part of a rule.
type RuleConfig struct {
	Name   string `json:"name"`
	Folder string `json:"folder"`
	// Filters match case-insensitively as substrings. Several alternatives
	// can be separated by commas; "/.../" is a regular expression.
	From       string `json:"from"`
	To         string `json:"to"`
	Subject    string `json:"subject"`
	Body       string `json:"body"`
	MaxAgeDays int    `json:"maxAgeDays"`
	UnreadOnly bool   `json:"unreadOnly"`

	Consume         string   `json:"consume"`
	AttachmentMinKB int      `json:"attachmentMinKb"`
	AttachmentTypes []string `json:"attachmentTypes"` // "pdf", "image", "office", "text" or extensions like ".xml"
	IncludeInline   bool     `json:"includeInline"`

	TagIDs          []string `json:"tagIds"`
	FolderID        *string  `json:"folderId"`
	CorrespondentID *string  `json:"correspondentId"`
	DocumentTypeID  *string  `json:"documentTypeId"`
	// CorrespondentFromSender creates/uses a correspondent named after the
	// sender when no fixed correspondent is set.
	CorrespondentFromSender bool `json:"correspondentFromSender"`

	// PlusTags maps the "+tag" part of recipient addresses (docs+tax@...)
	// to Crate tags: PlusTagMap entries first, then a tag with the same
	// name, creating one when PlusCreateTags is set.
	PlusTags       bool              `json:"plusTags"`
	PlusTagMap     map[string]string `json:"plusTagMap"`
	PlusCreateTags bool              `json:"plusCreateTags"`

	PostAction       string `json:"postAction"`
	PostActionFolder string `json:"postActionFolder"`
}

// Normalize fills defaults and validates the rule.
func (c *RuleConfig) Normalize() error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = "All mail"
	}
	c.Folder = strings.TrimSpace(c.Folder)
	if c.Folder == "" {
		c.Folder = "INBOX"
	}
	switch c.Consume {
	case "":
		c.Consume = ConsumeAttachments
	case ConsumeAttachments, ConsumeEmail, ConsumeBoth:
	default:
		return fmt.Errorf("consume must be attachments, email or both")
	}
	switch c.PostAction {
	case "":
		c.PostAction = PostRead
	case PostNone, PostRead, PostFlag, PostDelete:
	case PostMove:
		if strings.TrimSpace(c.PostActionFolder) == "" {
			return fmt.Errorf("postActionFolder is required when postAction is move")
		}
	default:
		return fmt.Errorf("postAction must be none, read, flag, move or delete")
	}
	if c.MaxAgeDays < 0 || c.AttachmentMinKB < 0 {
		return fmt.Errorf("maxAgeDays and attachmentMinKb cannot be negative")
	}
	if c.MaxAgeDays == 0 {
		c.MaxAgeDays = 30
	}
	for _, f := range []string{c.From, c.To, c.Subject, c.Body} {
		if _, err := compileFilter(f); err != nil {
			return err
		}
	}
	if c.TagIDs == nil {
		c.TagIDs = []string{}
	}
	if c.AttachmentTypes == nil {
		c.AttachmentTypes = []string{}
	}
	return nil
}

type matcher struct {
	subs []string
	re   *regexp.Regexp
}

func compileFilter(f string) (*matcher, error) {
	f = strings.TrimSpace(f)
	if f == "" {
		return nil, nil
	}
	if len(f) > 2 && strings.HasPrefix(f, "/") && strings.HasSuffix(f, "/") {
		re, err := regexp.Compile("(?i)" + f[1:len(f)-1])
		if err != nil {
			return nil, fmt.Errorf("invalid regular expression %s: %v", f, err)
		}
		return &matcher{re: re}, nil
	}
	m := &matcher{}
	for _, p := range strings.Split(f, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			m.subs = append(m.subs, p)
		}
	}
	return m, nil
}

func (m *matcher) match(values ...string) bool {
	if m == nil {
		return true
	}
	for _, v := range values {
		if m.re != nil {
			if m.re.MatchString(v) {
				return true
			}
			continue
		}
		lv := strings.ToLower(v)
		for _, s := range m.subs {
			if strings.Contains(lv, s) {
				return true
			}
		}
	}
	return false
}

func addrStrings(as []Address) []string {
	out := make([]string, 0, len(as)*2)
	for _, a := range as {
		out = append(out, a.String())
	}
	return out
}

// MatchHeaders reports whether the header filters (from, to, subject) match.
func (c *RuleConfig) MatchHeaders(m *Message) bool {
	from, _ := compileFilter(c.From)
	to, _ := compileFilter(c.To)
	subj, _ := compileFilter(c.Subject)
	rcpts := append(addrStrings(m.To), addrStrings(m.Cc)...)
	rcpts = append(rcpts, m.Recipients...)
	return from.match(addrStrings(m.From)...) && to.match(rcpts...) && subj.match(m.Subject)
}

// NeedsBody reports whether matching requires the message body.
func (c *RuleConfig) NeedsBody() bool { return strings.TrimSpace(c.Body) != "" }

// Match reports whether all filters match.
func (c *RuleConfig) Match(m *Message) bool {
	if !c.MatchHeaders(m) {
		return false
	}
	body, _ := compileFilter(c.Body)
	return body.match(m.BodyText())
}

var typeGroups = map[string][]string{
	"pdf":    {".pdf"},
	"image":  {".jpg", ".jpeg", ".png", ".gif", ".tif", ".tiff", ".heic", ".heif", ".webp", ".bmp"},
	"office": {".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".odp", ".rtf"},
	"text":   {".txt", ".csv", ".md", ".xml", ".json", ".html", ".htm"},
}

// skipByDefault are attachment types that are almost never documents.
var skipByDefault = map[string]bool{".ics": true, ".vcf": true, ".p7s": true, ".asc": true, ".sig": true, ".gpg": true}

// SelectAttachments returns the attachments the rule imports.
func (c *RuleConfig) SelectAttachments(m *Message) []Attachment {
	var out []Attachment
	for _, a := range m.Attachments {
		if a.Inline && !c.IncludeInline {
			continue
		}
		if len(a.Data) == 0 || len(a.Data) < c.AttachmentMinKB*1024 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(a.Filename))
		if len(c.AttachmentTypes) == 0 {
			if skipByDefault[ext] || a.ContentType == "application/pkcs7-signature" || a.ContentType == "application/pgp-signature" {
				continue
			}
			out = append(out, a)
			continue
		}
		if attachmentTypeAllowed(c.AttachmentTypes, ext, a.ContentType) {
			out = append(out, a)
		}
	}
	return out
}

func attachmentTypeAllowed(types []string, ext, ctype string) bool {
	for _, t := range types {
		t = strings.ToLower(strings.TrimSpace(t))
		if g, ok := typeGroups[t]; ok {
			for _, e := range g {
				if e == ext {
					return true
				}
			}
			if t == "image" && strings.HasPrefix(ctype, "image/") {
				return true
			}
			continue
		}
		if !strings.HasPrefix(t, ".") {
			t = "." + t
		}
		if t == ext {
			return true
		}
	}
	return false
}

// PlusTags extracts the "+tag" parts of recipient addresses, e.g.
// "docs+tax@example.com" yields "tax". Tags are lower-cased and unique.
func PlusTags(recipients []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range recipients {
		at := strings.LastIndexByte(r, '@')
		if at <= 0 {
			continue
		}
		local := r[:at]
		plus := strings.IndexByte(local, '+')
		if plus < 0 || plus == len(local)-1 {
			continue
		}
		for _, t := range strings.Split(local[plus+1:], "+") {
			t = strings.ToLower(strings.TrimSpace(t))
			if t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}
