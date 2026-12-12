// Package events is an in-process pub/sub broker used to push job progress
// and document changes to SSE clients.
package events

import (
	"encoding/json"
	"sync"
)

// Event names sent over SSE.
const (
	TypeJob      = "job"
	TypeDocument = "document"
)

// Job stages.
const (
	StageQueued     = "queued"
	StageExtracting = "extracting"
	StageOCR        = "ocr"
	StageThumbnail  = "thumbnail"
	StageIndexing   = "indexing"
	StageDone       = "done"
	StageFailed     = "failed"
)

// JobEvent reports pipeline progress for one document.
type JobEvent struct {
	JobID      string `json:"jobId"`
	DocumentID string `json:"documentId"`
	Filename   string `json:"filename"`
	Stage      string `json:"stage"`
	Progress   int    `json:"progress"`
	Error      string `json:"error,omitempty"`
}

// DocumentEvent reports a document change.
type DocumentEvent struct {
	Type string `json:"type"` // created, updated, deleted
	ID   string `json:"id"`
}

// Event is a named, pre-encoded message.
type Event struct {
	Name string
	Data []byte
}

// Broker fans events out to subscribers. Slow subscribers drop events
// rather than blocking publishers.
type Broker struct {
	mu     sync.Mutex
	subs   map[chan Event]struct{}
	closed bool
	hooks  []func(DomainEvent) // see domain.go
}

func NewBroker() *Broker { return &Broker{subs: map[chan Event]struct{}{}} }

// Subscribe returns a channel of events and a cancel function. The channel
// is closed when cancel is called or the broker shuts down.
func (b *Broker) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	b.mu.Lock()
	if b.closed {
		close(ch)
		b.mu.Unlock()
		return ch, func() {}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subs[ch]; ok {
				delete(b.subs, ch)
				close(ch)
			}
			b.mu.Unlock()
		})
	}
}

// Publish encodes data as JSON and delivers it to all subscribers.
func (b *Broker) Publish(name string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	ev := Event{Name: name, Data: raw}
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Job publishes a job progress event.
func (b *Broker) Job(e JobEvent) { b.Publish(TypeJob, e) }

// Document publishes a document change event.
func (b *Broker) Document(typ, id string) { b.Publish(TypeDocument, DocumentEvent{Type: typ, ID: id}) }

// Close disconnects all subscribers.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	for ch := range b.subs {
		close(ch)
		delete(b.subs, ch)
	}
}
