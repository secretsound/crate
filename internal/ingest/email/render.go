package email

import (
	"context"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/crate-docs/crate/internal/ingest/textpdf"
)

// Renderer turns a message into a PDF. It uses a headless Chromium or
// wkhtmltopdf for HTML mail when installed and falls back to a built-in
// text renderer.
type Renderer struct {
	Chromium    string
	WKHTMLToPDF string
	TmpDir      string
}

// DetectRenderer looks up optional HTML-to-PDF engines on PATH.
func DetectRenderer(tmpDir string) *Renderer {
	r := &Renderer{TmpDir: tmpDir}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "headless-shell"} {
		if p, err := exec.LookPath(name); err == nil {
			r.Chromium = p
			break
		}
	}
	if p, err := exec.LookPath("wkhtmltopdf"); err == nil {
		r.WKHTMLToPDF = p
	}
	return r
}

// Engine names the renderer that will be used for HTML mail.
func (r *Renderer) Engine() string {
	switch {
	case r == nil:
		return "builtin"
	case r.Chromium != "":
		return "chromium"
	case r.WKHTMLToPDF != "":
		return "wkhtmltopdf"
	}
	return "builtin"
}

// Render returns PDF bytes for m. Browser engine failures fall back to the
// text renderer so a message is never lost.
func (r *Renderer) Render(ctx context.Context, m *Message) []byte {
	if r != nil && m.HTML != "" && (r.Chromium != "" || r.WKHTMLToPDF != "") {
		if b, err := r.renderHTML(ctx, m); err == nil && len(b) > 0 {
			return b
		}
	}
	return RenderText(m)
}

// RenderText renders the message with the built-in text renderer.
func RenderText(m *Message) []byte {
	d := textpdf.Doc{Title: m.Subject, Body: m.BodyText()}
	if d.Title == "" {
		d.Title = "(no subject)"
	}
	if len(m.From) > 0 {
		d.Fields = append(d.Fields, textpdf.Field{Label: "From", Value: joinAddrs(m.From)})
	}
	if len(m.To) > 0 {
		d.Fields = append(d.Fields, textpdf.Field{Label: "To", Value: joinAddrs(m.To)})
	}
	if len(m.Cc) > 0 {
		d.Fields = append(d.Fields, textpdf.Field{Label: "Cc", Value: joinAddrs(m.Cc)})
	}
	if !m.Date.IsZero() {
		d.Fields = append(d.Fields, textpdf.Field{Label: "Date", Value: m.Date.Format("Mon, 2 Jan 2006 15:04 MST")})
	}
	if names := attachmentNames(m); names != "" {
		d.Fields = append(d.Fields, textpdf.Field{Label: "Attachments", Value: names})
	}
	return textpdf.Render(d)
}

func attachmentNames(m *Message) string {
	var names []string
	for _, a := range m.Attachments {
		if !a.Inline {
			names = append(names, a.Filename)
		}
	}
	return strings.Join(names, ", ")
}

// renderHTML prints a sanitized HTML page. Remote content is blocked with a
// CSP so tracking pixels are never fetched.
func (r *Renderer) renderHTML(ctx context.Context, m *Message) ([]byte, error) {
	dir, err := os.MkdirTemp(r.TmpDir, "mail-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "mail.html")
	out := filepath.Join(dir, "mail.pdf")
	if err := os.WriteFile(in, []byte(htmlPage(m)), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if r.Chromium != "" {
		cmd = exec.CommandContext(ctx, r.Chromium, "--headless", "--disable-gpu", "--no-sandbox", "--no-pdf-header-footer",
			"--disable-extensions", "--user-data-dir="+filepath.Join(dir, "profile"), "--print-to-pdf="+out, "file://"+in)
	} else {
		cmd = exec.CommandContext(ctx, r.WKHTMLToPDF, "--quiet", "--disable-javascript", "--disable-local-file-access",
			"--no-images", "--encoding", "utf-8", in, out)
	}
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", filepath.Base(cmd.Path), err, strings.TrimSpace(string(b)))
	}
	return os.ReadFile(out)
}

func htmlPage(m *Message) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8">`)
	b.WriteString(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">`)
	b.WriteString(`<style>body{font-family:system-ui,sans-serif;font-size:12px;margin:24px}.hdr{border-bottom:1px solid #ccc;margin-bottom:16px;padding-bottom:8px}.hdr h1{font-size:18px;margin:0 0 8px}.hdr div{color:#444}</style></head><body><div class="hdr">`)
	fmt.Fprintf(&b, "<h1>%s</h1>", html.EscapeString(nameOr(m.Subject, "(no subject)")))
	row := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "<div><b>%s:</b> %s</div>", k, html.EscapeString(v))
		}
	}
	row("From", joinAddrs(m.From))
	row("To", joinAddrs(m.To))
	row("Cc", joinAddrs(m.Cc))
	if !m.Date.IsZero() {
		row("Date", m.Date.Format("Mon, 2 Jan 2006 15:04 MST"))
	}
	row("Attachments", attachmentNames(m))
	b.WriteString("</div>")
	b.WriteString(sanitizeHTML(m.HTML))
	b.WriteString("</body></html>")
	return b.String()
}

var dangerous = map[atom.Atom]bool{
	atom.Script: true, atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Frame: true,
	atom.Frameset: true, atom.Link: true, atom.Meta: true, atom.Base: true, atom.Form: true,
}

// sanitizeHTML drops scripts, frames and event handlers and returns the body
// content. The CSP is the real guard; this keeps the output tidy.
func sanitizeHTML(src string) string {
	doc, err := nethtml.Parse(strings.NewReader(src))
	if err != nil {
		return "<pre>" + html.EscapeString(HTMLToText(src)) + "</pre>"
	}
	var clean func(n *nethtml.Node)
	clean = func(n *nethtml.Node) {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == nethtml.ElementNode && dangerous[c.DataAtom] {
				n.RemoveChild(c)
			} else {
				if c.Type == nethtml.ElementNode {
					attrs := c.Attr[:0]
					for _, a := range c.Attr {
						k := strings.ToLower(a.Key)
						if strings.HasPrefix(k, "on") || (k == "href" || k == "src") && strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.Val)), "javascript:") {
							continue
						}
						attrs = append(attrs, a)
					}
					c.Attr = attrs
				}
				clean(c)
			}
			c = next
		}
	}
	clean(doc)
	var body *nethtml.Node
	var find func(n *nethtml.Node)
	find = func(n *nethtml.Node) {
		if body != nil {
			return
		}
		if n.Type == nethtml.ElementNode && n.DataAtom == atom.Body {
			body = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if body == nil {
		body = doc
	}
	var sb strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		_ = nethtml.Render(&sb, c)
	}
	return sb.String()
}

var multiBlank = regexp.MustCompile(`\n{3,}`)

// HTMLToText extracts readable text from HTML.
func HTMLToText(src string) string {
	z := nethtml.NewTokenizer(strings.NewReader(src))
	var b strings.Builder
	skip := 0
	for {
		tt := z.Next()
		switch tt {
		case nethtml.ErrorToken:
			out := multiBlank.ReplaceAllString(b.String(), "\n\n")
			lines := strings.Split(out, "\n")
			for i, l := range lines {
				lines[i] = strings.TrimSpace(strings.Join(strings.Fields(l), " "))
			}
			return strings.TrimSpace(multiBlank.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
		case nethtml.StartTagToken, nethtml.EndTagToken, nethtml.SelfClosingTagToken:
			name, _ := z.TagName()
			a := atom.Lookup(name)
			switch a {
			case atom.Script, atom.Style, atom.Head, atom.Title:
				if tt == nethtml.StartTagToken {
					skip++
				} else if tt == nethtml.EndTagToken && skip > 0 {
					skip--
				}
			case atom.Br:
				b.WriteString("\n")
			case atom.P, atom.Div, atom.Tr, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Li, atom.Table, atom.Blockquote:
				b.WriteString("\n")
				if a == atom.Li && tt == nethtml.StartTagToken {
					b.WriteString("- ")
				}
			case atom.Td, atom.Th:
				b.WriteString(" ")
			}
		case nethtml.TextToken:
			if skip == 0 {
				b.WriteString(string(z.Text()))
			}
		}
	}
}
