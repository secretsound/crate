package email

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/store"
)

var fakePDF = append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 3000)...)

// buildEML returns a multipart message with a text body, an HTML body and
// optional attachments.
func buildEML(from, to, subject, body string, attachments map[string][]byte, extraHeaders ...string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: Mon, 02 Mar 2026 10:00:00 +0000\r\nMessage-ID: <%d@test>\r\nMIME-Version: 1.0\r\n",
		from, to, subject, time.Now().UnixNano())
	for _, h := range extraHeaders {
		b.WriteString(h + "\r\n")
	}
	b.WriteString("Content-Type: multipart/mixed; boundary=\"MIX\"\r\n\r\n")
	b.WriteString("--MIX\r\nContent-Type: multipart/alternative; boundary=\"ALT\"\r\n\r\n")
	fmt.Fprintf(&b, "--ALT\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", body)
	fmt.Fprintf(&b, "--ALT\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<html><body><p>%s</p><script>alert(1)</script></body></html>\r\n", body)
	b.WriteString("--ALT--\r\n")
	names := make([]string, 0, len(attachments))
	for n := range attachments {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, name := range names {
		ct := "application/pdf"
		if strings.HasSuffix(name, ".ics") {
			ct = "text/calendar"
		}
		fmt.Fprintf(&b, "--MIX\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n",
			ct, name, name, base64.StdEncoding.EncodeToString(attachments[name]))
	}
	b.WriteString("--MIX--\r\n")
	return b.Bytes()
}

func TestParseMessage(t *testing.T) {
	raw := buildEML(`"ACME Billing" <billing@acme.test>`, "docs+tax@home.test", "=?utf-8?q?Invoice_=E2=84=96_42?=", "Your invoice is attached.",
		map[string][]byte{"invoice.pdf": fakePDF}, "Delivered-To: docs+bills@home.test")
	m, err := ParseMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Subject != "Invoice № 42" {
		t.Errorf("subject = %q", m.Subject)
	}
	if m.FromAddress() != "billing@acme.test" || m.From[0].Name != "ACME Billing" {
		t.Errorf("from = %+v", m.From)
	}
	if !strings.Contains(m.Text, "Your invoice is attached.") || !strings.Contains(m.HTML, "<p>") {
		t.Errorf("bodies: text=%q html=%q", m.Text, m.HTML)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Filename != "invoice.pdf" || !bytes.Equal(m.Attachments[0].Data, fakePDF) {
		t.Fatalf("attachments = %+v", m.Attachments)
	}
	if !slices.Contains(m.Recipients, "docs+tax@home.test") || !slices.Contains(m.Recipients, "docs+bills@home.test") {
		t.Errorf("recipients = %v", m.Recipients)
	}
	if got := HTMLToText(m.HTML); strings.Contains(got, "alert") || !strings.Contains(got, "Your invoice") {
		t.Errorf("HTMLToText = %q", got)
	}
	if s := sanitizeHTML(m.HTML); strings.Contains(s, "script") {
		t.Errorf("sanitizeHTML kept script: %q", s)
	}
}

func TestRuleMatching(t *testing.T) {
	m := &Message{
		Subject:    "Your March statement",
		From:       []Address{{Name: "Big Bank", Address: "noreply@bigbank.test"}},
		To:         []Address{{Address: "me@home.test"}},
		Recipients: []string{"me@home.test"},
		Text:       "Account ending 1234. Balance due.",
	}
	cases := []struct {
		name string
		cfg  RuleConfig
		want bool
	}{
		{"empty matches all", RuleConfig{}, true},
		{"from substring", RuleConfig{From: "bigbank"}, true},
		{"from name", RuleConfig{From: "big bank"}, true},
		{"from alternatives", RuleConfig{From: "other.test, bigbank.test"}, true},
		{"from mismatch", RuleConfig{From: "acme"}, false},
		{"subject regex", RuleConfig{Subject: `/(january|march) statement/`}, true},
		{"subject regex mismatch", RuleConfig{Subject: `/^invoice/`}, false},
		{"to", RuleConfig{To: "me@home"}, true},
		{"body", RuleConfig{Body: "balance due"}, true},
		{"body mismatch", RuleConfig{Body: "overdraft"}, false},
		{"all", RuleConfig{From: "bigbank", Subject: "statement", Body: "1234"}, true},
	}
	for _, tc := range cases {
		cfg := tc.cfg
		if err := cfg.Normalize(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := cfg.Match(m); got != tc.want {
			t.Errorf("%s: Match = %v, want %v", tc.name, got, tc.want)
		}
	}
	bad := RuleConfig{Subject: "/[/"}
	if err := bad.Normalize(); err == nil {
		t.Error("expected invalid regex error")
	}
	mv := RuleConfig{PostAction: PostMove}
	if err := mv.Normalize(); err == nil {
		t.Error("expected error for move without folder")
	}
}

func TestSelectAttachments(t *testing.T) {
	m := &Message{Attachments: []Attachment{
		{Filename: "big.pdf", Data: make([]byte, 50*1024)},
		{Filename: "small.pdf", Data: make([]byte, 2*1024)},
		{Filename: "photo.JPG", Data: make([]byte, 40*1024)},
		{Filename: "logo.png", Inline: true, Data: make([]byte, 40*1024)},
		{Filename: "invite.ics", Data: make([]byte, 40*1024)},
		{Filename: "sheet.xlsx", Data: make([]byte, 40*1024)},
	}}
	names := func(as []Attachment) []string {
		var out []string
		for _, a := range as {
			out = append(out, a.Filename)
		}
		return out
	}
	all := RuleConfig{}
	if got := names(all.SelectAttachments(m)); !slices.Equal(got, []string{"big.pdf", "small.pdf", "photo.JPG", "sheet.xlsx"}) {
		t.Errorf("default = %v", got)
	}
	sized := RuleConfig{AttachmentMinKB: 10, AttachmentTypes: []string{"pdf", "image"}}
	if got := names(sized.SelectAttachments(m)); !slices.Equal(got, []string{"big.pdf", "photo.JPG"}) {
		t.Errorf("pdf+image >=10KB = %v", got)
	}
	inline := RuleConfig{IncludeInline: true, AttachmentTypes: []string{"png"}}
	if got := names(inline.SelectAttachments(m)); !slices.Equal(got, []string{"logo.png"}) {
		t.Errorf("inline png = %v", got)
	}
}

func TestPlusTags(t *testing.T) {
	got := PlusTags([]string{"docs+Tax@home.test", "docs+tax@home.test", "me@home.test", "a+b+c@x.test", "trailing+@x.test", "nodomain+x"})
	if want := []string{"tax", "b", "c"}; !slices.Equal(got, want) {
		t.Fatalf("PlusTags = %v, want %v", got, want)
	}
}

func TestRenderText(t *testing.T) {
	m := &Message{Subject: "Grüße (test)", From: []Address{{Name: "A", Address: "a@x.test"}}, Text: strings.Repeat("word ", 3000)}
	pdf := RenderText(m)
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.Contains(pdf, []byte("%%EOF")) {
		t.Fatal("not a PDF")
	}
	if !bytes.Equal(pdf, RenderText(m)) {
		t.Fatal("render is not deterministic")
	}
	if !bytes.Contains(pdf, []byte("/Count ")) || bytes.Contains(pdf, []byte("/Count 1 ")) {
		t.Fatal("expected multiple pages")
	}
	if pdftotext, err := exec.LookPath("pdftotext"); err == nil {
		cmd := exec.Command(pdftotext, "-", "-")
		cmd.Stdin = bytes.NewReader(pdf)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("pdftotext: %v", err)
		}
		if !strings.Contains(string(out), "Grüße (test)") || !strings.Contains(string(out), "a@x.test") {
			t.Fatalf("pdftotext output: %.200q", out)
		}
	}
}

type memMail struct {
	user *imapmemserver.User
	addr string
}

type literal struct{ *bytes.Reader }

func (l literal) Size() int64 { return int64(l.Len()) }

func (mm *memMail) add(t *testing.T, mailbox string, raw []byte, flags ...imap.Flag) {
	t.Helper()
	if _, err := mm.user.Append(mailbox, literal{bytes.NewReader(raw)}, &imap.AppendOptions{Flags: flags, Time: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func startIMAP(t *testing.T) *memMail {
	t.Helper()
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("me", "app-pass")
	_ = user.Create("INBOX", nil)
	_ = user.Create("Receipts", nil)
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:         imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIMAP4rev2: {}},
		InsecureAuth: true,
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return &memMail{user: user, addr: ln.Addr().String()}
}

func (mm *memMail) config() AccountConfig {
	host, port, _ := net.SplitHostPort(mm.addr)
	var p int
	fmt.Sscan(port, &p)
	return AccountConfig{Host: host, Port: p, Security: SecurityNone, Username: "me", PollMinutes: 5}
}

func (mm *memMail) mailbox(t *testing.T, name string) []*imapclient.FetchMessageBuffer {
	t.Helper()
	c, err := Dial(context.Background(), mm.config(), Credentials{Password: "app-pass"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	sel, err := c.Select(name, nil).Wait()
	if err != nil {
		t.Fatal(err)
	}
	if sel.NumMessages == 0 {
		return nil
	}
	msgs, err := c.Fetch(imap.SeqSet{{Start: 1, Stop: 0}}, &imap.FetchOptions{UID: true, Flags: true, Envelope: true}).Collect()
	if err != nil {
		t.Fatal(err)
	}
	return msgs
}

func newManager(t *testing.T) (*Manager, *ingesttest.Env) {
	env := ingesttest.New(t)
	repo := NewRepo(env.Store, env.Box)
	m := NewManager(repo, env.Ingest, runs.New(env.Store), &Renderer{TmpDir: t.TempDir()}, env.Log)
	return m, env
}

func TestPollAccount(t *testing.T) {
	ctx := context.Background()
	mm := startIMAP(t)
	m, env := newManager(t)

	tax, err := env.Store.CreateTag(ctx, "Tax", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	bills, err := env.Store.CreateTag(ctx, "Bills", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	mm.add(t, "INBOX", buildEML("billing@acme.test", "docs+tax@home.test", "Invoice 1", "see attached", map[string][]byte{"inv1.pdf": fakePDF, "invite.ics": []byte("BEGIN:VCALENDAR")}))
	mm.add(t, "INBOX", buildEML("friend@social.test", "me@home.test", "Party", "hi", nil))
	mm.add(t, "INBOX", buildEML("billing@acme.test", "docs+receipts@home.test", "Receipt 2", "thanks", nil))
	mm.add(t, "INBOX", buildEML("billing@acme.test", "me@home.test", "Old seen", "x", map[string][]byte{"old.pdf": append(fakePDF, 'o')}), imap.FlagSeen)

	acc := &Account{Name: "Home", Enabled: true, AccountConfig: mm.config()}
	if err := acc.AccountConfig.Normalize(); err != nil {
		t.Fatal(err)
	}
	if err := m.Repo.SaveAccount(ctx, acc, &Credentials{Password: "app-pass"}); err != nil {
		t.Fatal(err)
	}
	attach := RuleConfig{Name: "ACME attachments", From: "acme.test", UnreadOnly: true, Consume: ConsumeAttachments,
		TagIDs: []string{bills.ID}, PlusTags: true, PlusCreateTags: true, PostAction: PostMove, PostActionFolder: "Crate/Done"}
	asPDF := RuleConfig{Name: "Receipts as PDF", Subject: "receipt", Consume: ConsumeEmail, PostAction: PostFlag}
	for _, c := range []*RuleConfig{&attach, &asPDF} {
		if err := c.Normalize(); err != nil {
			t.Fatal(err)
		}
	}
	// The first matching rule wins, so the receipt rule must come first.
	rules := []*Rule{{Enabled: true, RuleConfig: asPDF}, {Enabled: true, RuleConfig: attach}}
	if err := m.Repo.ReplaceRules(ctx, acc.ID, rules); err != nil {
		t.Fatal(err)
	}

	run, err := m.RunAccount(ctx, acc.ID)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if run.Imported != 2 || run.Failed != 0 {
		t.Fatalf("run = %+v", run)
	}
	docs := env.Docs(t)
	if len(docs) != 2 {
		t.Fatalf("got %d docs", len(docs))
	}
	byTitle := map[string]*store.Document{}
	for _, d := range docs {
		byTitle[d.Title] = d
		if d.Source != "email" || !strings.HasPrefix(d.SourceDetail, "Home · billing@acme.test") {
			t.Errorf("source = %q / %q", d.Source, d.SourceDetail)
		}
	}
	inv := byTitle["inv1"]
	if inv == nil {
		t.Fatalf("no attachment doc in %v", byTitle)
	}
	if !bytes.Equal(env.Content(t, inv), fakePDF) {
		t.Error("attachment content mismatch")
	}
	if !slices.Contains(inv.TagIDs, bills.ID) || !slices.Contains(inv.TagIDs, tax.ID) {
		t.Errorf("tags = %v, want Bills + Tax (from docs+tax@)", inv.TagIDs)
	}
	if !strings.Contains(inv.Notes, "Subject: Invoice 1") {
		t.Errorf("notes = %q", inv.Notes)
	}
	rcpt := byTitle["Receipt 2"]
	if rcpt == nil || rcpt.MimeType != "application/pdf" {
		t.Fatalf("receipt doc = %+v", rcpt)
	}
	if !bytes.HasPrefix(env.Content(t, rcpt), []byte("%PDF")) {
		t.Error("rendered email is not a PDF")
	}

	// Post-actions: the invoice moved, the receipt is flagged, the others
	// stay untouched.
	inbox := mm.mailbox(t, "INBOX")
	var subjects []string
	for _, msg := range inbox {
		subjects = append(subjects, msg.Envelope.Subject)
		if msg.Envelope.Subject == "Receipt 2" && !slices.Contains(msg.Flags, imap.FlagFlagged) {
			t.Error("receipt not flagged")
		}
	}
	if slices.Contains(subjects, "Invoice 1") || len(inbox) != 3 {
		t.Errorf("INBOX subjects = %v", subjects)
	}
	if done := mm.mailbox(t, "Crate/Done"); len(done) != 1 || done[0].Envelope.Subject != "Invoice 1" {
		t.Errorf("Crate/Done = %d messages", len(done))
	}

	// A second poll imports nothing new: UIDs are remembered.
	run, err = m.RunAccount(ctx, acc.ID)
	if err != nil || run.Imported != 0 {
		t.Fatalf("second run = %+v, %v", run, err)
	}
	if n := len(env.Docs(t)); n != 2 {
		t.Fatalf("docs after second run = %d", n)
	}

	// New mail is picked up.
	mm.add(t, "INBOX", buildEML("billing@acme.test", "me@home.test", "Invoice 3", "x", map[string][]byte{"inv3.pdf": append(fakePDF, '3')}))
	run, err = m.RunAccount(ctx, acc.ID)
	if err != nil || run.Imported != 1 {
		t.Fatalf("third run = %+v, %v", run, err)
	}
	// Forgetting UIDs re-evaluates messages; content dedupe prevents copies.
	if err := m.Repo.ForgetProcessed(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RunAccount(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(env.Docs(t)); n != 3 {
		t.Fatalf("docs after re-scan = %d, want 3", n)
	}
}

func TestTestConnection(t *testing.T) {
	mm := startIMAP(t)
	m, _ := newManager(t)
	res := m.Test(context.Background(), mm.config(), Credentials{Password: "app-pass"})
	if !res.OK || !slices.Equal(res.Folders, []string{"INBOX", "Receipts"}) {
		t.Fatalf("test = %+v", res)
	}
	res = m.Test(context.Background(), mm.config(), Credentials{Password: "wrong"})
	if res.OK || !strings.Contains(res.Error, "sign-in failed") {
		t.Fatalf("bad password test = %+v", res)
	}
}

func TestExpandEML(t *testing.T) {
	ctx := context.Background()
	m, env := newManager(t)
	env.Ingest.RegisterExpander("message/rfc822", m.ExpandEML)
	raw := buildEML("landlord@rent.test", "me@home.test", "Lease renewal", "Please sign.", map[string][]byte{"lease.pdf": fakePDF})
	doc, err := env.Ingest.IngestReader(ctx, bytes.NewReader(raw), "lease.eml", ingestOpts())
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "Lease renewal" || doc.MimeType != "application/pdf" || doc.OriginalFilename != "lease.pdf" {
		t.Fatalf("body doc = %+v", doc)
	}
	docs := env.Docs(t)
	if len(docs) != 2 {
		t.Fatalf("docs = %d", len(docs))
	}
	var child *store.Document
	for _, d := range docs {
		if d.ID != doc.ID {
			child = d
		}
	}
	if child.Title != "lease" || !strings.Contains(child.Notes, doc.ID) {
		t.Fatalf("child = %+v", child)
	}
	parent, _ := env.Store.GetDocument(ctx, doc.ID)
	if !strings.Contains(parent.Notes, child.ID) || !strings.Contains(parent.Notes, "From: landlord@rent.test") {
		t.Fatalf("parent notes = %q", parent.Notes)
	}
}
