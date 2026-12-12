package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template"
	"time"
)

// DocView is the document as seen by message templates.
type DocView struct {
	ID            string
	Title         string
	Filename      string
	MimeType      string
	Size          int64
	Pages         int
	Folder        string
	Correspondent string
	DocumentType  string
	Tags          []string
	DocumentDate  string
	Created       string
	ASN           string
	Notes         string
	Source        string
	Link          string
}

// TagList is the comma-separated tag names.
func (d DocView) TagList() string { return strings.Join(d.Tags, ", ") }

// RuleView is the automation rule as seen by templates.
type RuleView struct {
	ID   string
	Name string
}

// TemplateData is the root object for message templates. Go syntax
// ({{.Document.Title}}) and the friendlier {{document.title}} both work.
type TemplateData struct {
	Document    DocView
	HasDocument bool
	Documents   []DocView
	Count       int
	Rule        RuleView
	Event       string
	Error       string
	Today       string
	Now         time.Time
	// ReminderDate and DaysLeft describe the date of a date.reached run.
	ReminderDate string
	DaysLeft     int
	AppURL       string
	Fields       map[string]string
	Data         map[string]any
}

// Field returns a custom field value of the current document.
func (d TemplateData) Field(key string) string { return d.Fields[key] }

// DocumentList renders Documents as one "- Title (link)" line each.
func (d TemplateData) DocumentList() string {
	var b strings.Builder
	for i, doc := range d.Documents {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- ")
		b.WriteString(doc.Title)
		if doc.Link != "" {
			b.WriteString(" (" + doc.Link + ")")
		}
	}
	return b.String()
}

// friendlyVars maps {{friendly.name}} to Go template expressions.
var friendlyVars = map[string]string{
	"document.id":            ".Document.ID",
	"document.title":         ".Document.Title",
	"document.filename":      ".Document.Filename",
	"document.mimeType":      ".Document.MimeType",
	"document.mime_type":     ".Document.MimeType",
	"document.size":          ".Document.Size",
	"document.pages":         ".Document.Pages",
	"document.folder":        ".Document.Folder",
	"document.correspondent": ".Document.Correspondent",
	"document.from":          ".Document.Correspondent",
	"document.documentType":  ".Document.DocumentType",
	"document.document_type": ".Document.DocumentType",
	"document.kind":          ".Document.DocumentType",
	"document.tags":          ".Document.TagList",
	"document.date":          ".Document.DocumentDate",
	"document.documentDate":  ".Document.DocumentDate",
	"document.created":       ".Document.Created",
	"document.asn":           ".Document.ASN",
	"document.notes":         ".Document.Notes",
	"document.source":        ".Document.Source",
	"document.link":          ".Document.Link",
	"link":                   ".Document.Link",
	"title":                  ".Document.Title",
	"rule.name":              ".Rule.Name",
	"rule.id":                ".Rule.ID",
	"event":                  ".Event",
	"trigger":                ".Event",
	"error":                  ".Error",
	"count":                  ".Count",
	"documents":              ".DocumentList",
	"today":                  ".Today",
	"date":                   ".Today",
	"app.url":                ".AppURL",
	"reminder.date":          ".ReminderDate",
	"reminder.daysLeft":      ".DaysLeft",
	"reminder.days_left":     ".DaysLeft",
}

var friendlyRe = regexp.MustCompile(`\{\{\s*([A-Za-z_][\w]*(?:\.[\w-]+)*)\s*\}\}`)

// ErrUnknownVariable is returned for {{names}} that are not template variables.
var ErrUnknownVariable = errors.New("unknown template variable")

// ConvertFriendly rewrites {{document.title}}-style variables into Go
// template syntax. With jsonEscape, values are escaped for use inside JSON
// strings. Go-syntax actions ({{.X}}, {{if ...}}) pass through unchanged.
func ConvertFriendly(src string, jsonEscape bool) (string, error) {
	var firstErr error
	out := friendlyRe.ReplaceAllStringFunc(src, func(m string) string {
		name := friendlyRe.FindStringSubmatch(m)[1]
		var expr string
		switch {
		case friendlyVars[name] != "":
			expr = friendlyVars[name]
		case strings.HasPrefix(name, "field.") || strings.HasPrefix(name, "fields."):
			key := name[strings.IndexByte(name, '.')+1:]
			expr = fmt.Sprintf("(.Field %q)", key)
		case isGoKeyword(name):
			return m
		default:
			if firstErr == nil {
				firstErr = fmt.Errorf("%w {{%s}}", ErrUnknownVariable, name)
			}
			return m
		}
		if jsonEscape {
			return "{{" + expr + " | jsonEsc}}"
		}
		return "{{" + expr + "}}"
	})
	return out, firstErr
}

func isGoKeyword(s string) bool {
	switch s {
	case "end", "else", "break", "continue", "nil":
		return true
	}
	return false
}

var funcs = template.FuncMap{
	"upper": strings.ToUpper,
	"lower": strings.ToLower,
	"trim":  strings.TrimSpace,
	"default": func(def string, v any) string {
		s := fmt.Sprint(v)
		if v == nil || s == "" {
			return def
		}
		return s
	},
	"truncate": func(n int, s string) string {
		r := []rune(s)
		if len(r) <= n {
			return s
		}
		return string(r[:n]) + "…"
	},
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	},
	"jsonEsc": func(v any) string {
		b, _ := json.Marshal(fmt.Sprint(v))
		return string(b[1 : len(b)-1])
	},
}

const maxRenderBytes = 64 << 10

// ErrTooLong is returned when a template renders more than 64 KiB.
var ErrTooLong = errors.New("rendered message is too long")

type limitedBuffer struct {
	bytes.Buffer
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.Len()+len(p) > maxRenderBytes {
		return 0, ErrTooLong
	}
	return l.Buffer.Write(p)
}

// Render executes a message template (friendly or Go syntax) against data.
func Render(src string, data TemplateData) (string, error) {
	return render(src, data, false)
}

// RenderJSON is like Render but escapes friendly variables for JSON strings.
func RenderJSON(src string, data TemplateData) (string, error) {
	return render(src, data, true)
}

// Validate checks that a template parses.
func Validate(src string) error {
	conv, err := ConvertFriendly(src, false)
	if err != nil {
		return err
	}
	_, err = template.New("msg").Funcs(funcs).Option("missingkey=zero").Parse(conv)
	return err
}

func render(src string, data TemplateData, jsonEscape bool) (string, error) {
	if !strings.Contains(src, "{{") {
		return src, nil
	}
	conv, err := ConvertFriendly(src, jsonEscape)
	if err != nil {
		return "", err
	}
	t, err := template.New("msg").Funcs(funcs).Option("missingkey=zero").Parse(conv)
	if err != nil {
		return "", fmt.Errorf("template: %w", err)
	}
	var buf limitedBuffer
	if err := t.Execute(&buf, data); err != nil {
		if errors.Is(err, ErrTooLong) {
			return "", ErrTooLong
		}
		return "", fmt.Errorf("template: %w", err)
	}
	return buf.String(), nil
}
