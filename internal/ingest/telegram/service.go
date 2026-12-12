package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/pdfops"
	"github.com/crate-docs/crate/internal/search"
	"github.com/crate-docs/crate/internal/store"
)

// Source is the document source recorded for Telegram uploads.
const Source = "telegram"

// maxBatchPhotos caps one multi-page document.
const maxBatchPhotos = 40

// Service runs the bot: it long-polls Telegram, files uploads and answers
// commands.
type Service struct {
	Repo *Repo
	ing  *ingest.Service
	log  *slog.Logger

	// BaseURL is the Bot API root; tests point it at a fake server.
	BaseURL string
	HTTP    *http.Client
	// AppURL returns the public base URL for links, or "" when unknown.
	AppURL func(ctx context.Context) string
	// GroupWindow is how long after the last photo a batch is closed. Photos
	// sent within this window become one multi-page document.
	GroupWindow time.Duration
	// PollTimeout is the getUpdates long-poll length in seconds.
	PollTimeout int
	Now         func() time.Time

	mu      sync.Mutex
	batches map[int64]*batch
	lastErr string
}

type batch struct {
	chatID    int64
	messageID int64
	user      *store.User
	label     string
	caption   string
	dir       string
	files     []string
	deadline  time.Time
	// busy counts photo downloads in progress; such a batch is not closed.
	busy int
}

// NewService returns a bot service.
func NewService(repo *Repo, ing *ingest.Service, log *slog.Logger) *Service {
	return &Service{
		Repo: repo, ing: ing, log: log, BaseURL: DefaultBaseURL,
		HTTP:        &http.Client{Timeout: 45 * time.Second},
		GroupWindow: 20 * time.Second, PollTimeout: 25, Now: time.Now,
		batches: map[int64]*batch{},
	}
}

func (s *Service) bot(token string) *bot {
	return &bot{base: strings.TrimRight(s.BaseURL, "/"), token: token, http: s.HTTP}
}

// Verify checks a token with getMe and returns the bot's username.
func (s *Service) Verify(ctx context.Context, token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n/") {
		return "", fmt.Errorf("%w: that does not look like a bot token (it looks like 123456:ABC-DEF...)", store.ErrInvalidInput)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	me, err := s.bot(token).getMe(ctx)
	if err != nil {
		var ae *apiError
		if errors.As(err, &ae) && (ae.Code == 401 || ae.Code == 404) {
			return "", fmt.Errorf("%w: Telegram does not accept that token; copy it again from @BotFather", store.ErrInvalidInput)
		}
		return "", fmt.Errorf("%w: could not reach Telegram: %s", store.ErrInvalidInput, err.Error())
	}
	return me.Username, nil
}

// Run polls until ctx ends. It re-reads the configuration on every cycle, so
// enabling, disabling or changing the token takes effect without a restart.
func (s *Service) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.Tick(ctx)
			}
		}
	}()
	defer wg.Wait()
	backoff := time.Duration(0)
	for ctx.Err() == nil {
		cfg, token, err := s.Repo.Credentials(ctx)
		if err == nil && (!cfg.Enabled || token == "") {
			sleep(ctx, 5*time.Second)
			continue
		}
		if err == nil {
			err = s.Poll(ctx)
		}
		if err == nil {
			backoff = 0
			continue
		}
		if ctx.Err() != nil {
			return
		}
		s.log.Warn("telegram polling failed", "err", err)
		_ = s.Repo.SetError(ctx, err.Error())
		backoff = min(max(backoff*2, 5*time.Second), time.Minute)
		sleep(ctx, backoff)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// Poll fetches one batch of updates and handles each of them.
func (s *Service) Poll(ctx context.Context) error {
	cfg, token, err := s.Repo.Credentials(ctx)
	if err != nil {
		return err
	}
	if token == "" {
		return nil
	}
	b := s.bot(token)
	ups, err := b.getUpdates(ctx, cfg.Offset, s.PollTimeout)
	if err != nil {
		return err
	}
	if cfg.LastError != "" {
		_ = s.Repo.SetError(ctx, "")
	}
	for _, u := range ups {
		if u.Message != nil {
			s.handle(ctx, b, u.Message)
		}
		if err := s.Repo.SetOffset(ctx, u.UpdateID+1); err != nil {
			return err
		}
	}
	return nil
}

// Tick closes photo batches that have gone quiet and sends the replies owed
// for documents that finished processing.
func (s *Service) Tick(ctx context.Context) {
	_, token, err := s.Repo.Credentials(ctx)
	if err != nil || token == "" {
		return
	}
	b := s.bot(token)
	s.flushDue(ctx, b, s.Now())
	s.sweepPending(ctx, b)
}

func (s *Service) link(ctx context.Context, docID string) string {
	if s.AppURL == nil {
		return ""
	}
	base := strings.TrimRight(s.AppURL(ctx), "/")
	if base == "" {
		return ""
	}
	return base + "/documents/" + docID
}

func (s *Service) reply(ctx context.Context, b *bot, chat int64, text string) {
	if err := b.sendMessage(ctx, chat, text); err != nil {
		s.log.Warn("telegram reply failed", "err", err)
	}
}

// authorize finds the Crate user for a message: by sender ID first, then by
// chat ID (a group that was allowed as a whole).
func (s *Service) authorize(ctx context.Context, m *tgMessage) (*store.User, string) {
	ids := []int64{}
	if m.From != nil {
		ids = append(ids, m.From.ID)
	}
	ids = append(ids, m.Chat.ID)
	for _, id := range ids {
		a, err := s.Repo.AllowedByTelegramID(ctx, id)
		if err != nil {
			continue
		}
		u, err := s.Repo.st.GetUser(ctx, a.UserID)
		if err != nil || u.Disabled {
			continue
		}
		label := a.Label
		if label == "" {
			label = u.DisplayName
		}
		if label == "" {
			label = u.Username
		}
		return u, label
	}
	return nil, ""
}

func parseCommand(text string) (cmd, args string) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", ""
	}
	first, rest, _ := strings.Cut(text, " ")
	cmd = strings.ToLower(strings.TrimPrefix(first, "/"))
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i]
	}
	return cmd, strings.TrimSpace(rest)
}

func (s *Service) handle(ctx context.Context, b *bot, m *tgMessage) {
	if m.From != nil && m.From.IsBot {
		return
	}
	cmd, args := parseCommand(m.Text)
	user, label := s.authorize(ctx, m)
	if user == nil {
		// Never answer strangers in groups; in private chats say how to get in.
		if m.Chat.Type == "private" || cmd == "start" {
			id := m.Chat.ID
			if m.From != nil {
				id = m.From.ID
			}
			s.reply(ctx, b, m.Chat.ID, fmt.Sprintf("This Telegram account is not linked to Crate yet. Ask your Crate admin to allow Telegram ID %d.", id))
		}
		return
	}
	// Act as the mapped user: searches only see what they may see.
	if v, err := s.Repo.st.LoadViewer(ctx, user); err == nil {
		ctx = access.WithViewer(ctx, v)
	}
	switch cmd {
	case "start", "help":
		s.reply(ctx, b, m.Chat.ID, fmt.Sprintf("Hi %s! Send me photos or files and I will file them in Crate.\n\nPhotos sent within %d seconds of each other become one multi-page document.\n\n/status - how Crate is doing\n/search <words> - find documents",
			label, int(s.GroupWindow.Seconds())))
	case "status":
		s.status(ctx, b, m.Chat.ID)
	case "search":
		s.search(ctx, b, m.Chat.ID, args)
	case "":
		switch {
		case len(m.Photo) > 0:
			s.addPhoto(ctx, b, m, user, label)
		case m.Document != nil:
			s.addDocument(ctx, b, m, user, label)
		default:
			s.reply(ctx, b, m.Chat.ID, "Send me a photo or a file to add it to Crate, or use /search.")
		}
	default:
		s.reply(ctx, b, m.Chat.ID, "I do not know that command. Try /search, /status or just send a file.")
	}
}

func (s *Service) status(ctx context.Context, b *bot, chat int64) {
	st, err := s.Repo.st.GetStats(ctx)
	if err != nil {
		s.reply(ctx, b, chat, "I could not read Crate's status right now.")
		return
	}
	s.reply(ctx, b, chat, fmt.Sprintf("Crate is running.\n%d documents, %d in the Inbox, %d being processed.", st.Documents, st.Inbox, st.Processing))
}

func (s *Service) search(ctx context.Context, b *bot, chat int64, q string) {
	if q == "" {
		s.reply(ctx, b, chat, "Tell me what to look for, for example: /search electricity bill")
		return
	}
	if len(q) > 200 {
		q = q[:200]
	}
	hits, _, err := s.Repo.st.Search.Search(ctx, store.SearchParams{Query: search.Parse(q), Limit: 3})
	if err != nil {
		s.reply(ctx, b, chat, "Search failed. Please try again later.")
		return
	}
	if len(hits) == 0 {
		s.reply(ctx, b, chat, fmt.Sprintf("Nothing found for \"%s\".", q))
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Top %d for \"%s\":", len(hits), q)
	for i, h := range hits {
		fmt.Fprintf(&sb, "\n\n%d. %s", i+1, h.Document.Title)
		if link := s.link(ctx, h.Document.ID); link != "" {
			sb.WriteString("\n" + link)
		}
	}
	s.reply(ctx, b, chat, sb.String())
}

func displayName(m *tgMessage, label string) string {
	if label != "" {
		return label
	}
	if m.From != nil && m.From.Username != "" {
		return "@" + m.From.Username
	}
	return "Telegram"
}

func (s *Service) addDocument(ctx context.Context, b *bot, m *tgMessage, user *store.User, label string) {
	d := m.Document
	if d.FileSize > maxBotFile {
		s.reply(ctx, b, m.Chat.ID, "That file is over 20 MB, which is the most Telegram lets bots download. Upload it in Crate directly instead.")
		return
	}
	name := d.FileName
	if name == "" {
		name = "telegram-file"
	}
	sp, err := s.spool(ctx, b, d.FileID, name)
	if err != nil {
		s.downloadFailed(ctx, b, m.Chat.ID, err)
		return
	}
	opts := ingest.Options{
		Title: strings.TrimSpace(m.Caption), OwnerID: &user.ID, Source: Source,
		SourceDetail: displayName(m, label),
	}
	s.finish(ctx, b, m.Chat.ID, m.MessageID, 1, func() (*store.Document, error) { return s.ing.Ingest(ctx, sp, opts) }, sp.Cleanup)
}

func (s *Service) spool(ctx context.Context, b *bot, fileID, name string) (*ingest.Spooled, error) {
	pr, pw := io.Pipe()
	errc := make(chan error, 1)
	go func() {
		err := b.download(ctx, fileID, pw, maxBotFile)
		pw.CloseWithError(err)
		errc <- err
	}()
	sp, serr := s.ing.Spool(pr, name)
	_ = pr.Close()
	derr := <-errc
	if derr != nil {
		if sp != nil {
			sp.Cleanup()
		}
		return nil, derr
	}
	return sp, serr
}

func (s *Service) downloadFailed(ctx context.Context, b *bot, chat int64, err error) {
	if errors.Is(err, errTooBig) {
		s.reply(ctx, b, chat, "That file is over 20 MB, which is the most Telegram lets bots download. Upload it in Crate directly instead.")
		return
	}
	s.log.Warn("telegram download failed", "err", err)
	s.reply(ctx, b, chat, "I could not download that file from Telegram. Please try sending it again.")
}

// finish ingests, remembers who to tell when processing completes, and
// acknowledges receipt.
func (s *Service) finish(ctx context.Context, b *bot, chat, msgID int64, pages int, do func() (*store.Document, error), cleanup func()) {
	defer cleanup()
	doc, err := do()
	switch {
	case errors.Is(err, ingest.ErrEmptyFile):
		s.reply(ctx, b, chat, "That file is empty, so I skipped it.")
		return
	case err != nil:
		s.log.Warn("telegram ingest failed", "err", err)
		s.reply(ctx, b, chat, "Crate could not store that file. Please try again.")
		return
	}
	if doc.Duplicate {
		msg := fmt.Sprintf("That is already in Crate: %s", doc.Title)
		if l := s.link(ctx, doc.ID); l != "" {
			msg += "\n" + l
		}
		s.reply(ctx, b, chat, msg)
		return
	}
	if err := s.Repo.addPending(ctx, doc.ID, chat, msgID); err != nil {
		s.log.Warn("telegram pending reply", "err", err)
	}
	what := "your file"
	if pages > 1 {
		what = fmt.Sprintf("your %d photos as one document", pages)
	}
	s.reply(ctx, b, chat, "Got "+what+". I will message you when it is filed.")
}

func (s *Service) addPhoto(ctx context.Context, b *bot, m *tgMessage, user *store.User, label string) {
	largest := m.Photo[len(m.Photo)-1]
	for _, p := range m.Photo {
		if p.Width*p.Height > largest.Width*largest.Height {
			largest = p
		}
	}
	s.mu.Lock()
	bt := s.batches[m.Chat.ID]
	if bt == nil {
		_ = os.MkdirAll(s.ing.TmpDir(), 0o755)
		dir, err := os.MkdirTemp(s.ing.TmpDir(), "telegram-")
		if err != nil {
			s.mu.Unlock()
			s.reply(ctx, b, m.Chat.ID, "Crate could not store that photo. Please try again.")
			return
		}
		bt = &batch{chatID: m.Chat.ID, messageID: m.MessageID, user: user, label: displayName(m, label), dir: dir}
		s.batches[m.Chat.ID] = bt
	}
	// Photos from another Crate user in the same chat must not be merged.
	if bt.user.ID != user.ID {
		s.mu.Unlock()
		s.closeBatch(ctx, b, m.Chat.ID)
		s.addPhoto(ctx, b, m, user, label)
		return
	}
	path := filepath.Join(bt.dir, fmt.Sprintf("photo-%03d.jpg", len(bt.files)+1))
	bt.busy++
	s.mu.Unlock()

	f, err := os.Create(path)
	if err == nil {
		err = b.download(ctx, largest.FileID, f, maxBotFile)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		_ = os.Remove(path)
		s.mu.Lock()
		bt.busy--
		if len(bt.files) == 0 && bt.busy == 0 && s.batches[m.Chat.ID] == bt {
			delete(s.batches, m.Chat.ID)
			_ = os.RemoveAll(bt.dir)
		}
		s.mu.Unlock()
		s.downloadFailed(ctx, b, m.Chat.ID, err)
		return
	}
	s.mu.Lock()
	bt.busy--
	bt.files = append(bt.files, path)
	if bt.caption == "" {
		bt.caption = strings.TrimSpace(m.Caption)
	}
	bt.deadline = s.Now().Add(s.GroupWindow)
	full := len(bt.files) >= maxBatchPhotos
	s.mu.Unlock()
	if full {
		s.closeBatch(ctx, b, m.Chat.ID)
	}
}

// flushDue files every batch whose quiet period has passed.
func (s *Service) flushDue(ctx context.Context, b *bot, now time.Time) {
	s.mu.Lock()
	var due []int64
	for chat, bt := range s.batches {
		if len(bt.files) > 0 && bt.busy == 0 && !now.Before(bt.deadline) {
			due = append(due, chat)
		}
	}
	s.mu.Unlock()
	for _, chat := range due {
		s.closeBatch(ctx, b, chat)
	}
}

// closeBatch ingests a chat's photos as one document.
func (s *Service) closeBatch(ctx context.Context, b *bot, chat int64) {
	s.mu.Lock()
	bt := s.batches[chat]
	delete(s.batches, chat)
	s.mu.Unlock()
	if bt == nil {
		return
	}
	defer os.RemoveAll(bt.dir)
	if len(bt.files) == 0 {
		return
	}
	if v, err := s.Repo.st.LoadViewer(ctx, bt.user); err == nil {
		ctx = access.WithViewer(ctx, v)
	}
	stamp := s.Now().Format("2006-01-02 15:04")
	opts := ingest.Options{
		Title: bt.caption, OwnerID: &bt.user.ID, Source: Source, SourceDetail: bt.label,
	}
	path, name := bt.files[0], "telegram-photo-"+s.Now().Format("20060102-1504")+".jpg"
	if len(bt.files) > 1 {
		pdf := filepath.Join(bt.dir, "photos.pdf")
		if err := pdfops.ImagesToPDF(ctx, pdf, bt.files...); err != nil {
			s.log.Warn("telegram photos to pdf", "err", err)
			s.reply(ctx, b, chat, "I could not combine those photos into one document. Please try again.")
			return
		}
		path, name = pdf, "telegram-photos-"+s.Now().Format("20060102-1504")+".pdf"
		if opts.Title == "" {
			opts.Title = "Telegram photos " + stamp
		}
	} else if opts.Title == "" {
		opts.Title = "Telegram photo " + stamp
	}
	f, err := os.Open(path)
	if err != nil {
		s.reply(ctx, b, chat, "Crate could not store those photos. Please try again.")
		return
	}
	defer f.Close()
	s.finish(ctx, b, chat, bt.messageID, len(bt.files), func() (*store.Document, error) {
		return s.ing.IngestReader(ctx, f, name, opts)
	}, func() {})
}

// sweepPending tells people their document is filed (or could not be).
func (s *Service) sweepPending(ctx context.Context, b *bot) {
	_ = s.Repo.expirePending(ctx, s.Now().Add(-48*time.Hour))
	list, err := s.Repo.finished(ctx)
	if err != nil {
		s.log.Warn("telegram pending replies", "err", err)
		return
	}
	for _, p := range list {
		var msg string
		if p.Status == string(store.StatusFailed) {
			msg = fmt.Sprintf("Crate could not process \"%s\". You can retry it from the document page.", p.Title)
		} else {
			msg = fmt.Sprintf("Filed: %s", p.Title)
		}
		if l := s.link(ctx, p.DocumentID); l != "" {
			msg += "\n" + l
		}
		s.reply(ctx, b, p.ChatID, msg)
		_ = s.Repo.deletePending(ctx, p.DocumentID)
	}
}
