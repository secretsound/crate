package email

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/runs"
	"github.com/crate-docs/crate/internal/store"
)

// SourceType is the source_runs type and document source for email.
const SourceType = "email"

// maxPerFolder caps how many new messages one poll handles per folder, so a
// first sync of a large mailbox happens in manageable steps.
const maxPerFolder = 200

// ErrRunning is returned when an account is already being polled.
var ErrRunning = errors.New("this account is already being checked")

// Manager polls accounts and imports matching messages.
type Manager struct {
	Repo     *Repo
	ing      *ingest.Service
	st       *store.Store
	runs     *runs.Tracker
	renderer *Renderer
	log      *slog.Logger
	// Dial is replaceable in tests.
	Dial Dialer

	mu      sync.Mutex
	running map[string]bool
	tagMu   sync.Mutex
}

func NewManager(repo *Repo, ing *ingest.Service, tracker *runs.Tracker, renderer *Renderer, log *slog.Logger) *Manager {
	return &Manager{Repo: repo, ing: ing, st: ing.Store(), runs: tracker, renderer: renderer, log: log, Dial: Dial, running: map[string]bool{}}
}

// Renderer returns the PDF renderer in use.
func (m *Manager) Renderer() *Renderer { return m.renderer }

// Run polls due accounts until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		m.pollDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Manager) pollDue(ctx context.Context) {
	accounts, err := m.Repo.ListAccounts(ctx)
	if err != nil {
		return
	}
	sums, _ := m.runs.Summaries(ctx)
	for _, a := range accounts {
		if !a.Enabled || len(a.Rules) == 0 || ctx.Err() != nil {
			continue
		}
		if s := sums[SourceType+":"+a.ID]; s != nil && s.Last != nil &&
			time.Since(s.Last.StartedAt) < time.Duration(a.PollMinutes)*time.Minute {
			continue
		}
		if _, err := m.RunAccount(ctx, a.ID); err != nil && !errors.Is(err, ErrRunning) {
			m.log.Warn("email poll failed", "account", a.Name, "err", err)
		}
	}
}

// RunAccount polls one account now and returns the finished run.
func (m *Manager) RunAccount(ctx context.Context, id string) (*runs.Run, error) {
	m.mu.Lock()
	if m.running[id] {
		m.mu.Unlock()
		return nil, ErrRunning
	}
	m.running[id] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.running, id)
		m.mu.Unlock()
	}()
	acc, err := m.Repo.GetAccount(ctx, id)
	if err != nil {
		return nil, err
	}
	run := m.runs.Start(ctx, SourceType, id)
	err = m.poll(ctx, acc, run)
	m.runs.Finish(ctx, run, err)
	return run, err
}

// IsRunning reports whether an account poll is in progress.
func (m *Manager) IsRunning(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running[id]
}

// TestResult is returned by Test.
type TestResult struct {
	OK      bool     `json:"ok"`
	Error   string   `json:"error,omitempty"`
	Folders []string `json:"folders"`
}

// Test connects with the given settings and lists folders.
func (m *Manager) Test(ctx context.Context, cfg AccountConfig, creds Credentials) TestResult {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, err := m.Dial(ctx, cfg, creds)
	if err != nil {
		return TestResult{Error: err.Error(), Folders: []string{}}
	}
	defer c.Close()
	folders, err := ListFolders(c)
	if err != nil {
		return TestResult{Error: err.Error(), Folders: []string{}}
	}
	_ = c.Logout().Wait()
	return TestResult{OK: true, Folders: folders}
}

func (m *Manager) poll(ctx context.Context, acc *Account, run *runs.Run) error {
	creds, err := m.Repo.Credentials(acc)
	if err != nil {
		return err
	}
	var rules []*Rule
	for _, r := range acc.Rules {
		if r.Enabled {
			rules = append(rules, r)
		}
	}
	if len(rules) == 0 {
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	c, err := m.Dial(dctx, acc.AccountConfig, creds)
	cancel()
	if err != nil {
		return err
	}
	defer c.Close()

	var folders []string
	byFolder := map[string][]*Rule{}
	for _, r := range rules {
		if _, ok := byFolder[r.Folder]; !ok {
			folders = append(folders, r.Folder)
		}
		byFolder[r.Folder] = append(byFolder[r.Folder], r)
	}
	var errs []error
	for _, f := range folders {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := m.pollFolder(ctx, c, acc, f, byFolder[f], run); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f, err))
		}
	}
	_ = c.Logout().Wait()
	return errors.Join(errs...)
}

func (m *Manager) pollFolder(ctx context.Context, c *imapclient.Client, acc *Account, folder string, rules []*Rule, run *runs.Run) error {
	sel, err := c.Select(folder, nil).Wait()
	if err != nil {
		return fmt.Errorf("open folder: %w", err)
	}
	maxAge, unreadOnly := 0, true
	for _, r := range rules {
		maxAge = max(maxAge, r.MaxAgeDays)
		unreadOnly = unreadOnly && r.UnreadOnly
	}
	crit := &imap.SearchCriteria{NotFlag: []imap.Flag{imap.FlagDeleted}}
	if maxAge > 0 {
		crit.Since = time.Now().AddDate(0, 0, -maxAge)
	}
	if unreadOnly {
		crit.NotFlag = append(crit.NotFlag, imap.FlagSeen)
	}
	data, err := c.UIDSearch(crit, nil).Wait()
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	done, err := m.Repo.ProcessedUIDs(ctx, acc.ID, folder, sel.UIDValidity)
	if err != nil {
		return err
	}
	var todo []imap.UID
	for _, u := range data.AllUIDs() {
		if !done[uint32(u)] {
			todo = append(todo, u)
		}
	}
	slices.Sort(todo)
	if len(todo) > maxPerFolder {
		todo = todo[:maxPerFolder]
	}
	if len(todo) == 0 {
		return nil
	}

	headerSec := &imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, Peek: true}
	msgs, err := c.Fetch(imap.UIDSetNum(todo...), &imap.FetchOptions{UID: true, Flags: true, BodySection: []*imap.FetchItemBodySection{headerSec}}).Collect()
	if err != nil {
		return fmt.Errorf("fetch headers: %w", err)
	}
	slices.SortFunc(msgs, func(a, b *imapclient.FetchMessageBuffer) int { return int(a.UID) - int(b.UID) })
	var errs []error
	for _, fm := range msgs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hdr, err := ParseMessage(bytes.NewReader(fm.FindBodySection(headerSec)))
		if err != nil {
			continue
		}
		seen := slices.Contains(fm.Flags, imap.FlagSeen)
		var full *Message
		var matched *Rule
		for _, r := range rules {
			if (r.UnreadOnly && seen) || !r.MatchHeaders(hdr) {
				continue
			}
			if full == nil {
				if full, err = fetchFull(c, fm.UID); err != nil {
					errs = append(errs, err)
					break
				}
			}
			if r.Match(full) {
				matched = r
				break
			}
		}
		if matched == nil {
			continue
		}
		n, err := m.consume(ctx, acc, matched, full)
		run.AddImported(n)
		if err != nil {
			run.AddFailed(1)
			errs = append(errs, fmt.Errorf("message %q: %w", full.Subject, err))
			continue // retried on the next poll
		}
		if n == 0 {
			run.AddSkipped(1)
		}
		if err := m.Repo.MarkProcessed(ctx, acc.ID, folder, sel.UIDValidity, uint32(fm.UID)); err != nil {
			return err
		}
		if n > 0 || matched.Consume != ConsumeAttachments {
			if err := applyPostAction(c, &matched.RuleConfig, fm.UID); err != nil {
				m.log.Warn("email post-action failed", "account", acc.Name, "action", matched.PostAction, "err", err)
			}
		}
	}
	return errors.Join(errs...)
}

func fetchFull(c *imapclient.Client, uid imap.UID) (*Message, error) {
	sec := &imap.FetchItemBodySection{Peek: true}
	msgs, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{sec}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("fetch message: %w", err)
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("message %d disappeared", uid)
	}
	return ParseMessage(bytes.NewReader(msgs[0].FindBodySection(sec)))
}

// consume imports a matched message according to the rule and returns how
// many documents were created (duplicates count as imported).
func (m *Manager) consume(ctx context.Context, acc *Account, rule *Rule, msg *Message) (int, error) {
	opts := ingest.Options{
		Source:          SourceType,
		SourceDetail:    strings.TrimSpace(acc.Name + " · " + msg.FromAddress()),
		OwnerID:         acc.OwnerID,
		FolderID:        rule.FolderID,
		CorrespondentID: rule.CorrespondentID,
		DocumentTypeID:  rule.DocumentTypeID,
		Notes:           msg.Summary(),
	}
	if owner, space := m.ing.Store().SourceAccess(ctx, "email_accounts", acc.ID); space != nil {
		opts.SpaceID = space
		if owner != nil {
			opts.OwnerID = owner
		}
	}
	opts.TagIDs = m.resolveTags(ctx, &rule.RuleConfig, msg)
	if opts.CorrespondentID == nil && rule.CorrespondentFromSender {
		opts.CorrespondentID = m.senderCorrespondent(ctx, msg)
	}
	n := 0
	if rule.Consume == ConsumeAttachments || rule.Consume == ConsumeBoth {
		for _, a := range rule.SelectAttachments(msg) {
			o := opts
			if _, err := m.ing.IngestReader(ctx, bytes.NewReader(a.Data), a.Filename, o); err != nil {
				if errors.Is(err, ingest.ErrEmptyFile) {
					continue
				}
				return n, err
			}
			n++
		}
	}
	if rule.Consume == ConsumeEmail || rule.Consume == ConsumeBoth {
		pdf := m.renderer.Render(ctx, msg)
		o := opts
		o.Title = nameOr(strings.TrimSpace(msg.Subject), "Email from "+msg.FromAddress())
		if _, err := m.ing.IngestReader(ctx, bytes.NewReader(pdf), safeFilename(o.Title)+".pdf", o); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// resolveTags combines the rule's tags with tags mapped from plus-addresses.
func (m *Manager) resolveTags(ctx context.Context, rule *RuleConfig, msg *Message) []string {
	tags := slices.Clone(rule.TagIDs)
	if !rule.PlusTags {
		return tags
	}
	plus := PlusTags(msg.Recipients)
	if len(plus) == 0 {
		return tags
	}
	m.tagMu.Lock()
	defer m.tagMu.Unlock()
	all, err := m.st.ListTags(ctx)
	if err != nil {
		return tags
	}
	byName := map[string]string{}
	for _, t := range all {
		byName[strings.ToLower(t.Name)] = t.ID
	}
	for _, p := range plus {
		id := ""
		for k, v := range rule.PlusTagMap {
			if strings.EqualFold(k, p) {
				id = v
			}
		}
		if id == "" {
			id = byName[p]
		}
		if id == "" && rule.PlusCreateTags {
			if t, err := m.st.CreateTag(ctx, p, "", nil); err == nil {
				id = t.ID
				byName[p] = id
			}
		}
		if id != "" && !slices.Contains(tags, id) {
			tags = append(tags, id)
		}
	}
	return tags
}

func (m *Manager) senderCorrespondent(ctx context.Context, msg *Message) *string {
	if len(msg.From) == 0 {
		return nil
	}
	name := strings.TrimSpace(msg.From[0].Name)
	if name == "" {
		name = msg.From[0].Address
	}
	if name == "" {
		return nil
	}
	m.tagMu.Lock()
	defer m.tagMu.Unlock()
	list, err := m.st.ListEntities(ctx, store.Correspondents)
	if err != nil {
		return nil
	}
	for _, e := range list {
		if strings.EqualFold(e.Name, name) {
			return &e.ID
		}
	}
	e, err := m.st.CreateEntity(ctx, store.Correspondents, name)
	if err != nil {
		return nil
	}
	return &e.ID
}

func safeFilename(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 0x20 {
			return '_'
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120])
	}
	return strings.TrimSpace(s)
}

// ExpandEML is an ingest.Expander for message/rfc822 uploads: the message
// body becomes the document (rendered to PDF) and each attachment becomes
// its own document linked to it.
func (m *Manager) ExpandEML(ctx context.Context, sp *ingest.Spooled, opts ingest.Options) (*store.Document, error) {
	f, err := os.Open(sp.Path)
	if err != nil {
		sp.Cleanup()
		return nil, err
	}
	msg, perr := ParseMessage(f)
	f.Close()
	opts.SkipExpand = true
	if perr != nil {
		m.log.Warn("could not parse email file; storing as-is", "file", sp.Filename, "err", perr)
		return m.ing.Ingest(ctx, sp, opts)
	}
	defer sp.Cleanup()

	body := opts
	if strings.TrimSpace(body.Title) == "" {
		body.Title = nameOr(strings.TrimSpace(msg.Subject), ingest.TitleFromFilename(sp.Filename))
	}
	body.Notes = strings.TrimSpace(strings.TrimSpace(opts.Notes+"\n\n"+msg.Summary()) + "\n\nImported from " + sp.Filename)
	if body.SourceDetail == "" {
		body.SourceDetail = msg.FromAddress()
	}
	pdf := m.renderer.Render(ctx, msg)
	name := strings.TrimSuffix(sp.Filename, filepath.Ext(sp.Filename)) + ".pdf"
	parent, err := m.ing.IngestReader(ctx, bytes.NewReader(pdf), name, body)
	if err != nil {
		return nil, err
	}
	var children []string
	for _, a := range (&RuleConfig{}).SelectAttachments(msg) {
		child := opts
		child.Title = ""
		child.Notes = fmt.Sprintf("Attachment of the email “%s” (document %s).", nameOr(msg.Subject, sp.Filename), parent.ID)
		doc, err := m.ing.IngestReader(ctx, bytes.NewReader(a.Data), a.Filename, child)
		if err != nil {
			m.log.Warn("could not import email attachment", "file", a.Filename, "err", err)
			continue
		}
		children = append(children, fmt.Sprintf("%s (document %s)", a.Filename, doc.ID))
		m.linkAttachment(ctx, doc.ID, parent.ID, opts.OwnerID)
	}
	if len(children) > 0 && !parent.Duplicate {
		notes := body.Notes + "\n\nAttachments: " + strings.Join(children, ", ")
		_ = m.st.UpdateDocument(ctx, parent.ID, store.DocumentPatch{Notes: store.Optional[string]{Set: true, Value: &notes}})
		parent.Notes = notes
	}
	return parent, nil
}

// linkAttachment records an attachment-of relation when the document
// relations table exists; the note on the child is the fallback.
func (m *Manager) linkAttachment(ctx context.Context, childID, parentID string, actor *string) {
	if childID == parentID {
		return
	}
	_, _ = m.st.Exec(ctx, `INSERT INTO document_relations (id, from_id, to_id, type, created_by, created_at) VALUES (?, ?, ?, 'attachment-of', ?, ?)`,
		store.NewID(), childID, parentID, actor, m.st.TS(time.Now()))
}
