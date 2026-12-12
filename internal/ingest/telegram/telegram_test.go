package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/ingest"
	"github.com/crate-docs/crate/internal/ingest/ingesttest"
	"github.com/crate-docs/crate/internal/store"
)

const testToken = "123456:SECRET-token_abc"

// fakeAPI imitates the Telegram Bot API.
type fakeAPI struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	updates []map[string]any
	files   map[string][]byte
	sent    []sentMessage
	calls   []string
	offsets []int64
}

type sentMessage struct {
	Chat int64
	Text string
}

func newAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{t: t, files: map[string][]byte{}}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, result any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}
	mux.HandleFunc("POST /{bot}/{method}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("bot") != "bot"+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		method := r.PathValue("method")
		f.calls = append(f.calls, method)
		switch method {
		case "getMe":
			reply(w, map[string]any{"id": 99, "is_bot": true, "username": "crate_test_bot"})
		case "getUpdates":
			f.offsets = append(f.offsets, int64(body["offset"].(float64)))
			ups := f.updates
			f.updates = nil
			if ups == nil {
				ups = []map[string]any{}
			}
			reply(w, ups)
		case "getFile":
			id := body["file_id"].(string)
			data, ok := f.files[id]
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 400, "description": "file not found"})
				return
			}
			reply(w, map[string]any{"file_id": id, "file_path": "files/" + id, "file_size": len(data)})
		case "sendMessage":
			f.sent = append(f.sent, sentMessage{Chat: int64(body["chat_id"].(float64)), Text: body["text"].(string)})
			reply(w, map[string]any{"message_id": 1})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	mux.HandleFunc("GET /file/{bot}/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		data, ok := f.files[r.PathValue("id")]
		f.mu.Unlock()
		if !ok || r.PathValue("bot") != "bot"+testToken {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(data)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

var nextUpdate = 100

func (f *fakeAPI) push(msg map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	nextUpdate++
	f.updates = append(f.updates, map[string]any{"update_id": nextUpdate, "message": msg})
}

func (f *fakeAPI) messages() []sentMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sentMessage(nil), f.sent...)
}

func (f *fakeAPI) clearSent() {
	f.mu.Lock()
	f.sent = nil
	f.mu.Unlock()
}

func jpegBytes(t *testing.T, seed int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 48))
	for x := 0; x < 32; x++ {
		for y := 0; y < 48; y++ {
			img.Set(x, y, color.RGBA{uint8(x*7 + seed), uint8(y*5 + seed*3), uint8(seed * 20), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type env struct {
	*ingesttest.Env
	api  *fakeAPI
	svc  *Service
	user *store.User
	now  time.Time
}

const (
	aliceID = 5551
	chatID  = 5551
)

func setup(t *testing.T) *env {
	t.Helper()
	e := &env{Env: ingesttest.New(t), api: newAPI(t), now: time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)}
	e.svc = NewService(NewRepo(e.Store, e.Box), e.Ingest, e.Log)
	e.svc.BaseURL = e.api.srv.URL
	e.svc.PollTimeout = 0
	e.svc.Now = func() time.Time { return e.now }
	e.svc.AppURL = func(context.Context) string { return "https://crate.example/" }
	e.user = &store.User{Username: "alice", DisplayName: "Alice", PasswordHash: "x"}
	if err := e.Store.CreateUser(context.Background(), e.user); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	user, err := e.svc.Verify(ctx, testToken)
	if err != nil || user != "crate_test_bot" {
		t.Fatalf("verify: %q %v", user, err)
	}
	if err := e.svc.Repo.SetToken(ctx, testToken, user); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Repo.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Repo.AddAllowed(ctx, aliceID, "Alice's phone", e.user.ID); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) poll(t *testing.T) {
	t.Helper()
	if err := e.svc.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) tick() {
	e.svc.Tick(context.Background())
}

func textMsg(from, chat int64, text string) map[string]any {
	return map[string]any{
		"message_id": 1, "from": map[string]any{"id": from, "username": "alice_t"},
		"chat": map[string]any{"id": chat, "type": "private"}, "text": text,
	}
}

func photoMsg(from, chat int64, id int, caption string) map[string]any {
	m := map[string]any{
		"message_id": id, "from": map[string]any{"id": from},
		"chat": map[string]any{"id": chat, "type": "private"},
		"photo": []map[string]any{
			{"file_id": fmt.Sprintf("small-%d", id), "width": 90, "height": 120},
			{"file_id": fmt.Sprintf("big-%d", id), "width": 960, "height": 1280},
		},
	}
	if caption != "" {
		m["caption"] = caption
	}
	return m
}

func TestVerifyRejectsBadTokens(t *testing.T) {
	e := setup(t)
	for _, tok := range []string{"", "has space:abc", "999:WRONG"} {
		if _, err := e.svc.Verify(context.Background(), tok); err == nil || !strings.Contains(err.Error(), store.ErrInvalidInput.Error()) {
			t.Errorf("Verify(%q) err = %v", tok, err)
		}
	}
	// The token never appears in errors, even when the connection fails.
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	e.svc.BaseURL = dead.URL
	_, err := e.svc.Verify(context.Background(), testToken)
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("unreachable err should hide the token: %v", err)
	}
}

func TestTokenIsSealedAtRest(t *testing.T) {
	e := setup(t)
	var sealed string
	if err := e.Store.QueryRow(context.Background(), `SELECT token_sealed FROM telegram_config`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if sealed == "" || strings.Contains(sealed, "SECRET") {
		t.Fatalf("token stored as %q", sealed)
	}
	cfg, err := e.svc.Repo.Config(context.Background())
	if err != nil || !cfg.HasToken || cfg.BotUsername != "crate_test_bot" || !cfg.Enabled {
		t.Fatalf("config = %+v %v", cfg, err)
	}
	b, _ := json.Marshal(cfg)
	if strings.Contains(string(b), "SECRET") {
		t.Fatalf("config JSON leaks the token: %s", b)
	}
}

func TestDocumentUploadFilesAndRepliesWhenProcessed(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	e.api.files["doc1"] = pdf
	e.api.push(map[string]any{
		"message_id": 7, "from": map[string]any{"id": aliceID}, "chat": map[string]any{"id": chatID, "type": "private"},
		"document": map[string]any{"file_id": "doc1", "file_name": "Invoice March.pdf", "mime_type": "application/pdf", "file_size": len(pdf)},
		"caption":  "March invoice",
	})
	e.poll(t)

	docs := e.Docs(t)
	if len(docs) != 1 {
		t.Fatalf("docs = %d", len(docs))
	}
	d := docs[0]
	if d.Source != "telegram" || d.SourceDetail != "Alice's phone" || d.Title != "March invoice" || d.OwnerID == nil || *d.OwnerID != e.user.ID || d.OriginalFilename != "Invoice March.pdf" {
		t.Fatalf("doc = %+v", d)
	}
	if got := e.api.messages(); len(got) != 1 || !strings.Contains(got[0].Text, "message you when it is filed") {
		t.Fatalf("ack = %+v", got)
	}
	// Still processing: no completion reply yet.
	e.api.clearSent()
	e.tick()
	if len(e.api.messages()) != 0 {
		t.Fatalf("replied too early: %+v", e.api.messages())
	}
	// The pipeline finishes (and may retitle the document).
	title := "March electricity invoice"
	if err := e.Store.UpdateDocument(ctx, d.ID, store.DocumentPatch{Title: store.Optional[string]{Set: true, Value: &title}}); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SetDocumentStatus(ctx, d.ID, store.StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	e.tick()
	got := e.api.messages()
	if len(got) != 1 || got[0].Chat != chatID || !strings.Contains(got[0].Text, "Filed: March electricity invoice") || !strings.Contains(got[0].Text, "https://crate.example/documents/"+d.ID) {
		t.Fatalf("completion reply = %+v", got)
	}
	e.api.clearSent()
	e.tick()
	if len(e.api.messages()) != 0 {
		t.Fatalf("a reply must be sent once: %+v", e.api.messages())
	}

	// Sending the same file again is recognised.
	e.api.push(map[string]any{
		"message_id": 8, "from": map[string]any{"id": aliceID}, "chat": map[string]any{"id": chatID, "type": "private"},
		"document": map[string]any{"file_id": "doc1", "file_name": "Invoice March.pdf"},
	})
	e.poll(t)
	got = e.api.messages()
	if len(e.Docs(t)) != 1 || len(got) != 1 || !strings.Contains(got[0].Text, "already in Crate") {
		t.Fatalf("duplicate handling: docs=%d msgs=%+v", len(e.Docs(t)), got)
	}
}

func TestFailedProcessingIsReported(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.api.files["bad"] = []byte("%PDF-1.4 broken")
	e.api.push(map[string]any{
		"message_id": 7, "from": map[string]any{"id": aliceID}, "chat": map[string]any{"id": chatID, "type": "private"},
		"document": map[string]any{"file_id": "bad", "file_name": "broken.pdf"},
	})
	e.poll(t)
	d := e.Docs(t)[0]
	msg := "boom"
	if err := e.Store.SetDocumentStatus(ctx, d.ID, store.StatusFailed, &msg); err != nil {
		t.Fatal(err)
	}
	e.api.clearSent()
	e.tick()
	got := e.api.messages()
	if len(got) != 1 || !strings.Contains(got[0].Text, "could not process") {
		t.Fatalf("failure reply = %+v", got)
	}
}

func TestPhotosWithinWindowBecomeOnePDF(t *testing.T) {
	e := setup(t)
	for i := 1; i <= 3; i++ {
		e.api.files[fmt.Sprintf("big-%d", i)] = jpegBytes(t, i)
		e.api.files[fmt.Sprintf("small-%d", i)] = []byte("thumb")
		e.api.push(photoMsg(aliceID, chatID, i, map[bool]string{true: "Receipts", false: ""}[i == 1]))
		e.poll(t)
		e.now = e.now.Add(8 * time.Second) // each photo arrives within 20s of the last
		e.tick()
		if len(e.Docs(t)) != 0 {
			t.Fatalf("batch closed early after photo %d", i)
		}
	}
	if len(e.api.messages()) != 0 {
		t.Fatalf("no acknowledgement until the batch closes: %+v", e.api.messages())
	}
	e.now = e.now.Add(20 * time.Second)
	e.tick()
	docs := e.Docs(t)
	if len(docs) != 1 {
		t.Fatalf("docs = %d", len(docs))
	}
	d := docs[0]
	if d.MimeType != "application/pdf" || d.Title != "Receipts" || d.Source != "telegram" {
		t.Fatalf("doc = %+v", d)
	}
	if got := e.api.messages(); len(got) != 1 || !strings.Contains(got[0].Text, "3 photos as one document") {
		t.Fatalf("ack = %+v", got)
	}
	// A later photo starts a new document.
	e.api.files["big-9"] = jpegBytes(t, 9)
	e.api.push(photoMsg(aliceID, chatID, 9, ""))
	e.poll(t)
	e.now = e.now.Add(21 * time.Second)
	e.tick()
	docs = e.Docs(t)
	if len(docs) != 2 {
		t.Fatalf("docs = %d", len(docs))
	}
	if single := docs[1]; single.MimeType != "image/jpeg" || !strings.HasPrefix(single.Title, "Telegram photo ") {
		t.Fatalf("single photo doc = %+v", single)
	}
}

func TestCommands(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// Give search something to find.
	e.api.files["inv"] = []byte("%PDF-1.4\n%%EOF\n")
	doc, err := e.Ingest.IngestReader(ctx, strings.NewReader("%PDF-1.4 electricity\n%%EOF"), "power.pdf", ingestOpts(e.user.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"one", "two", "three", "four"} {
		d, err := e.Ingest.IngestReader(ctx, strings.NewReader("%PDF-1.4 "+n+"\n%%EOF"), n+".pdf", ingestOpts(e.user.ID))
		if err != nil {
			t.Fatal(err)
		}
		if err := e.Store.Search.Index(ctx, d.ID, "Electricity bill "+n, "kilowatt hours "+n); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.Store.Search.Index(ctx, doc.ID, "Electricity bill power", "kilowatt"); err != nil {
		t.Fatal(err)
	}

	e.api.push(textMsg(aliceID, chatID, "/start"))
	e.api.push(textMsg(aliceID, chatID, "/status"))
	e.api.push(textMsg(aliceID, chatID, "/search@crate_test_bot electricity"))
	e.api.push(textMsg(aliceID, chatID, "/search"))
	e.api.push(textMsg(aliceID, chatID, "/search zzzznothing"))
	e.api.push(textMsg(aliceID, chatID, "/bogus"))
	e.api.push(textMsg(aliceID, chatID, "hello"))
	e.poll(t)
	got := e.api.messages()
	if len(got) != 7 {
		t.Fatalf("replies = %+v", got)
	}
	if !strings.Contains(got[0].Text, "Hi Alice's phone") || !strings.Contains(got[0].Text, "20 seconds") {
		t.Errorf("/start = %q", got[0].Text)
	}
	if !strings.Contains(got[1].Text, "5 documents") {
		t.Errorf("/status = %q", got[1].Text)
	}
	search := got[2].Text
	if strings.Count(search, "https://crate.example/documents/") != 3 || !strings.Contains(search, "Top 3") || !strings.Contains(search, "1. ") {
		t.Errorf("/search should list the top 3 with links: %q", search)
	}
	if !strings.Contains(got[3].Text, "Tell me what to look for") {
		t.Errorf("/search without words = %q", got[3].Text)
	}
	if !strings.Contains(got[4].Text, "Nothing found") {
		t.Errorf("empty search = %q", got[4].Text)
	}
	if !strings.Contains(got[5].Text, "do not know that command") || !strings.Contains(got[6].Text, "Send me a photo") {
		t.Errorf("fallbacks = %q / %q", got[5].Text, got[6].Text)
	}
	// Commands never create documents or pending replies.
	if len(e.Docs(t)) != 5 {
		t.Fatalf("docs = %d", len(e.Docs(t)))
	}
}

func TestUnknownSendersAndGroupAllowList(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.api.files["big-1"] = jpegBytes(t, 1)

	// A stranger in a private chat is told how to get access; nothing is stored.
	stranger := photoMsg(777, 777, 1, "")
	e.api.push(stranger)
	e.api.push(textMsg(777, 777, "/search tax"))
	e.poll(t)
	got := e.api.messages()
	if len(got) != 2 || !strings.Contains(got[0].Text, "Telegram ID 777") {
		t.Fatalf("stranger replies = %+v", got)
	}
	e.now = e.now.Add(time.Minute)
	e.tick()
	if len(e.Docs(t)) != 0 {
		t.Fatal("a stranger's photo must not be stored")
	}

	// Strangers in groups are ignored silently, even for /start commands of other bots.
	e.api.clearSent()
	g := textMsg(777, -1001, "/search tax")
	g["chat"] = map[string]any{"id": -1001, "type": "group"}
	e.api.push(g)
	e.poll(t)
	if len(e.api.messages()) != 0 {
		t.Fatalf("group stranger got replies: %+v", e.api.messages())
	}

	// Allowing the group chat lets any member upload as the mapped user.
	if _, err := e.svc.Repo.AddAllowed(ctx, -1001, "Family group", e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Repo.AddAllowed(ctx, -1001, "dup", e.user.ID); err == nil {
		t.Fatal("duplicate Telegram IDs are rejected")
	}
	e.api.files["gdoc"] = []byte("%PDF-1.4 group\n%%EOF")
	gm := map[string]any{
		"message_id": 3, "from": map[string]any{"id": 888}, "chat": map[string]any{"id": -1001, "type": "group"},
		"document": map[string]any{"file_id": "gdoc", "file_name": "g.pdf"},
	}
	e.api.push(gm)
	e.poll(t)
	docs := e.Docs(t)
	if len(docs) != 1 || docs[0].SourceDetail != "Family group" {
		t.Fatalf("group upload: %+v", docs)
	}

	// Disabled Crate users lose access.
	if _, err := e.Store.Exec(ctx, `UPDATE users SET disabled = ? WHERE id = ?`, true, e.user.ID); err != nil {
		t.Fatal(err)
	}
	e.api.clearSent()
	e.api.push(textMsg(aliceID, chatID, "/status"))
	e.poll(t)
	if got := e.api.messages(); len(got) != 1 || !strings.Contains(got[0].Text, "not linked") {
		t.Fatalf("disabled user replies = %+v", got)
	}
}

func TestOffsetAdvancesAndRepeatedPollDoesNotReplay(t *testing.T) {
	e := setup(t)
	e.api.push(textMsg(aliceID, chatID, "/status"))
	e.poll(t)
	e.poll(t)
	e.api.mu.Lock()
	offs := append([]int64(nil), e.api.offsets...)
	e.api.mu.Unlock()
	if len(offs) != 2 || offs[0] != 0 || offs[1] <= 100 {
		t.Fatalf("offsets = %v", offs)
	}
	if len(e.api.messages()) != 1 {
		t.Fatalf("replies = %+v", e.api.messages())
	}
}

func TestOversizeFileIsRefused(t *testing.T) {
	e := setup(t)
	e.api.push(map[string]any{
		"message_id": 7, "from": map[string]any{"id": aliceID}, "chat": map[string]any{"id": chatID, "type": "private"},
		"document": map[string]any{"file_id": "huge", "file_name": "huge.pdf", "file_size": 30 << 20},
	})
	e.poll(t)
	got := e.api.messages()
	if len(got) != 1 || !strings.Contains(got[0].Text, "20 MB") || len(e.Docs(t)) != 0 {
		t.Fatalf("replies = %+v", got)
	}
}

func TestPollErrorsAreRedactedAndRunHonoursDisabled(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// An API that rejects the token returns a clean error.
	if err := e.svc.Repo.SetToken(ctx, "1:WRONG", "x"); err != nil {
		t.Fatal(err)
	}
	err := e.svc.Poll(ctx)
	if err == nil || strings.Contains(err.Error(), "WRONG") {
		t.Fatalf("poll err = %v", err)
	}
	// Run exits with its context and does not call the API while disabled.
	if err := e.svc.Repo.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	e.api.mu.Lock()
	before := len(e.api.calls)
	e.api.mu.Unlock()
	rctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() { e.svc.Run(rctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	e.api.mu.Lock()
	after := len(e.api.calls)
	e.api.mu.Unlock()
	if after != before {
		t.Fatalf("disabled bot called the API %d times", after-before)
	}
}

func TestParseCommand(t *testing.T) {
	for in, want := range map[string][2]string{
		"/start":                  {"start", ""},
		"/Search@MyBot  tax 2026": {"search", "tax 2026"},
		"hello":                   {"", ""},
		"  /status ":              {"status", ""},
	} {
		c, a := parseCommand(in)
		if c != want[0] || a != want[1] {
			t.Errorf("parseCommand(%q) = %q, %q", in, c, a)
		}
	}
}

var _ = io.Discard

func ingestOpts(owner string) ingest.Options {
	return ingest.Options{OwnerID: &owner, Source: "upload"}
}
