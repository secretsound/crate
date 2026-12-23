package ai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/gate"
)

func TestLocalQueueSerializes(t *testing.T) {
	q := gate.New(1)
	if q.Cap() != 1 {
		t.Fatalf("slots = %d", q.Cap())
	}
	fake := &overlapFake{start: make(chan int, 2), stop: []chan struct{}{make(chan struct{}), make(chan struct{})}}
	p := queuedProvider{inner: fake, q: q}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		out, err := p.Complete(context.Background(), Completion{})
		if err != nil || out != "ok" {
			t.Errorf("first complete: %q %v", out, err)
		}
	}()
	go func() {
		defer wg.Done()
		vecs, err := p.Embed(context.Background(), "m", []string{"x"})
		if err != nil || len(vecs) != 1 {
			t.Errorf("embed: %v %v", vecs, err)
		}
	}()

	first := <-fake.start
	select {
	case second := <-fake.start:
		t.Fatalf("call %d entered while call %d still held the slot", second, first)
	case <-time.After(200 * time.Millisecond):
	}
	if fake.maxOverlap() != 1 {
		t.Fatalf("overlap = %d", fake.maxOverlap())
	}
	close(fake.stop[first])
	var second int
	select {
	case second = <-fake.start:
	case <-time.After(2 * time.Second):
		t.Fatal("second call was dropped instead of waiting")
	}
	if second == first {
		t.Fatalf("second call reused index %d", first)
	}
	close(fake.stop[second])
	wg.Wait()
	if fake.maxOverlap() != 1 {
		t.Fatalf("overlap after both finished = %d", fake.maxOverlap())
	}
	if fake.calls() != 2 {
		t.Fatalf("calls = %d", fake.calls())
	}
}

func TestLocalQueueReleasesAfterFailure(t *testing.T) {
	q := gate.New(1)
	p := queuedProvider{inner: errProvider{}, q: q}
	if _, err := p.Complete(context.Background(), Completion{}); err == nil {
		t.Fatal("expected error")
	}
	done := make(chan struct{})
	go func() {
		if _, err := (queuedProvider{inner: okProvider{}, q: q}).Complete(context.Background(), Completion{}); err != nil {
			t.Errorf("follow-up: %v", err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("slot still held after a failed call")
	}
}

func TestLocalQueueReleasesOnCancel(t *testing.T) {
	q := gate.New(1)
	entered := make(chan struct{})
	p := queuedProvider{inner: &cancelProvider{entered: entered}, q: q}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := p.Complete(ctx, Completion{})
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("call did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled call did not return the slot")
	}
	next := make(chan struct{})
	go func() {
		if _, err := (queuedProvider{inner: okProvider{}, q: q}).Complete(context.Background(), Completion{}); err != nil {
			t.Errorf("follow-up: %v", err)
		}
		close(next)
	}()
	select {
	case <-next:
	case <-time.After(2 * time.Second):
		t.Fatal("slot still held after cancellation")
	}
}

func TestLocalQueueWaitingCancelDoesNotTakeSlot(t *testing.T) {
	q := gate.New(1)
	hold := make(chan struct{})
	entered := make(chan struct{})
	p := queuedProvider{inner: &holdProvider{entered: entered, hold: hold}, q: q}
	go func() { _, _ = p.Complete(context.Background(), Completion{}) }()
	<-entered

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := p.Complete(ctx, Completion{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("cancelled waiter blocked on the queue")
	}
	close(hold)
}

func TestQueueFollowsTheRoleSwitch(t *testing.T) {
	s := &Service{http: http.DefaultClient, roleSlots: newRoleSlots()}
	roles := []Role{
		{Provider: "ollama", Model: "llama"},
		{Provider: "ollama", BaseURL: "http://127.0.0.1:11434", Model: "llama"},
		{Provider: "ollama", BaseURL: "http://192.168.1.20:11434", Model: "llama"},
		{Provider: "ollama", BaseURL: "http://ollama:11434", Model: "llama"},
		{Provider: "ollama", BaseURL: "http://host.docker.internal:11434", Model: "llama"},
		{Provider: "ollama", BaseURL: "https://ollama.example.com", Model: "llama"},
		{Provider: "openai", BaseURL: "http://127.0.0.1:8080/v1", Model: "m"},
		{Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o"},
		{Provider: "openai", Model: "gpt-4o"},
		{Provider: "anthropic", Model: "claude"},
	}
	var langGate, embGate *gate.Gate
	for _, role := range roles {
		off, err := s.roleProvider(RoleLanguage, role, "k")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := off.(queuedProvider); ok {
			t.Fatalf("switch off queued %+v", role)
		}
		on := role
		on.OneAtATime = true
		queued, err := s.roleProvider(RoleLanguage, on, "k")
		if err != nil {
			t.Fatal(err)
		}
		qp, ok := queued.(queuedProvider)
		if !ok || qp.q != s.roleSlots[RoleLanguage] {
			t.Fatalf("assistant switch did not use the assistant slot for %+v (%T)", on, queued)
		}
		if langGate == nil {
			langGate = qp.q
		} else if qp.q != langGate {
			t.Fatal("assistant calls do not share one slot")
		}
		emb, err := s.roleProvider(RoleEmbedding, on, "k")
		if err != nil {
			t.Fatal(err)
		}
		eq, ok := emb.(queuedProvider)
		if !ok || eq.q != s.roleSlots[RoleEmbedding] || eq.q == qp.q {
			t.Fatalf("matching slot = %v assistant = %v", eq.q, qp.q)
		}
		if embGate == nil {
			embGate = eq.q
		} else if eq.q != embGate {
			t.Fatal("matching calls do not share one slot")
		}
	}
}

func TestRoleSlotsAreIndependent(t *testing.T) {
	slots := newRoleSlots()
	if slots[RoleEmbedding] == nil || slots[RoleLanguage] == nil || slots[RoleEmbedding] == slots[RoleLanguage] || slots[RoleEmbedding].Cap() != 1 {
		t.Fatal("roles need distinct one-wide slots")
	}
	fake := &overlapFake{start: make(chan int, 2), stop: []chan struct{}{make(chan struct{}), make(chan struct{})}}
	emb := queuedProvider{inner: fake, q: slots[RoleEmbedding]}
	lang := queuedProvider{inner: fake, q: slots[RoleLanguage]}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := emb.Embed(context.Background(), "m", []string{"x"}); err != nil {
			t.Errorf("embed: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := lang.Complete(context.Background(), Completion{}); err != nil {
			t.Errorf("complete: %v", err)
		}
	}()
	<-fake.start
	select {
	case <-fake.start:
	case <-time.After(time.Second):
		t.Fatal("assistant call waited on the matching slot")
	}
	if fake.maxOverlap() != 2 {
		t.Fatalf("overlap = %d", fake.maxOverlap())
	}
	close(fake.stop[0])
	close(fake.stop[1])
	wg.Wait()
}

func TestQueueReleasesOnPanic(t *testing.T) {
	q := gate.New(1)
	p := queuedProvider{inner: panicProvider{}, q: q}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected panic")
			}
		}()
		_, _ = p.Complete(context.Background(), Completion{})
	}()
	done := make(chan struct{})
	go func() {
		if _, err := (queuedProvider{inner: okProvider{}, q: q}).Complete(context.Background(), Completion{}); err != nil {
			t.Errorf("follow-up: %v", err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("slot still held after panic")
	}
}

func TestQueueReleasesOnTimeout(t *testing.T) {
	q := gate.New(1)
	entered := make(chan struct{})
	p := queuedProvider{inner: &cancelProvider{entered: entered}, q: q}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.Complete(ctx, Completion{})
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("call did not start")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out call did not return the slot")
	}
	next := make(chan struct{})
	go func() {
		if _, err := (queuedProvider{inner: okProvider{}, q: q}).Complete(context.Background(), Completion{}); err != nil {
			t.Errorf("follow-up: %v", err)
		}
		close(next)
	}()
	select {
	case <-next:
	case <-time.After(2 * time.Second):
		t.Fatal("slot still held after timeout")
	}
}

// holdAI is a provider stand-in reached through TestRole, so the connection
// test uses the same slot as suggestions, chat, and vision.
type holdAI struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	cur     int
	max     int
}

func (h *holdAI) letGo() { h.once.Do(func() { close(h.release) }) }

func (h *holdAI) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	h.cur++
	if h.cur > h.max {
		h.max = h.cur
	}
	h.mu.Unlock()
	h.entered <- struct{}{}
	<-h.release
	h.mu.Lock()
	h.cur--
	h.mu.Unlock()
	if strings.Contains(r.URL.Path, "embed") {
		_, _ = w.Write([]byte(`{"embeddings":[[1,0]]}`))
		return
	}
	_, _ = w.Write([]byte(`{"message":{"content":"ok"}}`))
}

func (h *holdAI) overlap() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.max
}

func newHoldAI(t *testing.T) (*holdAI, *httptest.Server) {
	t.Helper()
	h := &holdAI{entered: make(chan struct{}, 4), release: make(chan struct{})}
	srv := httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(func() {
		h.letGo()
		srv.Close()
	})
	return h, srv
}

func TestConnectionTestHonorsTheRoleSwitch(t *testing.T) {
	svc := newSvc(t)
	h, srv := newHoldAI(t)
	role := &Role{Provider: "ollama", BaseURL: srv.URL, Model: "m", OneAtATime: true}
	errc := make(chan error, 2)
	go func() {
		_, err := svc.TestRole(context.Background(), RoleLanguage, role)
		errc <- err
	}()
	select {
	case <-h.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first connection test did not start")
	}
	go func() {
		_, err := svc.TestRole(context.Background(), RoleLanguage, role)
		errc <- err
	}()
	select {
	case <-h.entered:
		t.Fatal("second assistant test ran beside the first")
	case <-time.After(200 * time.Millisecond):
	}
	h.letGo()
	for i := 0; i < 2; i++ {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}
	if h.overlap() != 1 {
		t.Fatalf("overlap = %d", h.overlap())
	}
}

func TestConnectionTestsOnDifferentRolesOverlap(t *testing.T) {
	svc := newSvc(t)
	h, srv := newHoldAI(t)
	on := &Role{Provider: "ollama", BaseURL: srv.URL, Model: "m", OneAtATime: true}
	errc := make(chan error, 2)
	go func() {
		_, err := svc.TestRole(context.Background(), RoleLanguage, on)
		errc <- err
	}()
	select {
	case <-h.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("assistant test did not start")
	}
	go func() {
		_, err := svc.TestRole(context.Background(), RoleEmbedding, on)
		errc <- err
	}()
	select {
	case <-h.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("matching test waited on the assistant slot")
	}
	h.letGo()
	for i := 0; i < 2; i++ {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}
	if h.overlap() != 2 {
		t.Fatalf("overlap = %d", h.overlap())
	}
}

func TestConnectionTestSkipsTheQueueWhenTheSwitchIsOff(t *testing.T) {
	svc := newSvc(t)
	h, srv := newHoldAI(t)
	// The URL is loopback. The switch, not the address, decides.
	off := &Role{Provider: "ollama", BaseURL: srv.URL, Model: "m"}
	errc := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := svc.TestRole(context.Background(), RoleLanguage, off)
			errc <- err
		}()
	}
	for range 2 {
		select {
		case <-h.entered:
		case <-time.After(2 * time.Second):
			t.Fatal("a call with the switch off waited")
		}
	}
	h.letGo()
	for range 2 {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}
	if h.overlap() != 2 {
		t.Fatalf("overlap = %d", h.overlap())
	}
}

type overlapFake struct {
	mu      sync.Mutex
	n       int
	cur     int
	max     int
	start   chan int
	stop    []chan struct{}
	started int
}

func (f *overlapFake) Name() string { return "fake" }

func (f *overlapFake) Complete(context.Context, Completion) (string, error) {
	f.block()
	return "ok", nil
}

func (f *overlapFake) Embed(context.Context, string, []string) ([][]float32, error) {
	f.block()
	return [][]float32{{1}}, nil
}

func (f *overlapFake) block() {
	f.mu.Lock()
	idx := f.started
	f.started++
	f.n++
	f.cur++
	if f.cur > f.max {
		f.max = f.cur
	}
	f.mu.Unlock()
	f.start <- idx
	<-f.stop[idx]
	f.mu.Lock()
	f.cur--
	f.mu.Unlock()
}

func (f *overlapFake) maxOverlap() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.max
}

func (f *overlapFake) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

type errProvider struct{}

func (errProvider) Name() string { return "err" }
func (errProvider) Complete(context.Context, Completion) (string, error) {
	return "", errors.New("boom")
}
func (errProvider) Embed(context.Context, string, []string) ([][]float32, error) {
	return nil, errors.New("boom")
}

type okProvider struct{}

func (okProvider) Name() string { return "ok" }
func (okProvider) Complete(context.Context, Completion) (string, error) {
	return "ok", nil
}
func (okProvider) Embed(context.Context, string, []string) ([][]float32, error) {
	return [][]float32{{1}}, nil
}

type cancelProvider struct{ entered chan struct{} }

func (p *cancelProvider) Name() string { return "cancel" }
func (p *cancelProvider) Complete(ctx context.Context, _ Completion) (string, error) {
	close(p.entered)
	<-ctx.Done()
	return "", ctx.Err()
}
func (p *cancelProvider) Embed(context.Context, string, []string) ([][]float32, error) {
	return nil, errors.New("unused")
}

type holdProvider struct {
	entered chan struct{}
	hold    chan struct{}
}

func (p *holdProvider) Name() string { return "hold" }
func (p *holdProvider) Complete(context.Context, Completion) (string, error) {
	close(p.entered)
	<-p.hold
	return "ok", nil
}
func (p *holdProvider) Embed(context.Context, string, []string) ([][]float32, error) {
	return nil, errors.New("unused")
}

type panicProvider struct{}

func (panicProvider) Name() string { return "panic" }
func (panicProvider) Complete(context.Context, Completion) (string, error) {
	panic("boom")
}
func (panicProvider) Embed(context.Context, string, []string) ([][]float32, error) {
	panic("boom")
}
