package events

import (
	"slices"

	"github.com/crate-docs/crate/internal/store"
)

// Domain event types. Unlike SSE events these are delivered synchronously,
// in-process, to hooks such as the automation engine; producers that do not
// exist yet (backups, storage monitoring) can emit them later.
const (
	DocumentAdded       = "document.added"
	DocumentProcessed   = "document.processed"
	DocumentUpdated     = "document.updated"
	FieldChanged        = "field.changed"
	ProcessingFailed    = "processing.failed"
	BackupFailed        = "backup.failed"
	IntegrityFailed     = "integrity.failed"
	StorageLow          = "storage.low"
	GapDetected         = "gap.detected"
	RetentionDue        = "retention.due"
	FileRequestUploaded = "filerequest.uploaded"
)

// Document sources for DocumentAdded.
const (
	SourceUpload      = "upload"
	SourceEmail       = "email"
	SourceConsume     = "consume"
	SourceFolder      = "folder"
	SourceCloud       = "cloud"
	SourceWebDAV      = "webdav"
	SourceFTP         = "ftp"
	SourceFileRequest = "filerequest"
	SourceAPI         = "api"
)

// DomainEvent describes something that happened to a document or the system.
type DomainEvent struct {
	Type       string
	DocumentID string
	// Source is how a document arrived (DocumentAdded).
	Source  string
	ActorID *string
	// Before and After are snapshots around a DocumentUpdated change.
	Before, After *store.Document
	// Field is the custom field key for FieldChanged.
	Field string
	// Error is the failure message for ProcessingFailed and system events.
	Error string
	Data  map[string]any
	// Depth counts how many automation runs led to this event, and Chain
	// lists their rule IDs; both are used for loop protection.
	Depth int
	Chain []string
}

// OnDomain registers a hook for domain events. Hooks run synchronously in
// the emitting goroutine and must be fast (enqueue work, don't do it).
func (b *Broker) OnDomain(fn func(DomainEvent)) {
	b.mu.Lock()
	b.hooks = append(b.hooks, fn)
	b.mu.Unlock()
}

// Emit delivers a domain event to all hooks.
func (b *Broker) Emit(e DomainEvent) {
	b.mu.Lock()
	hooks := slices.Clone(b.hooks)
	b.mu.Unlock()
	for _, h := range hooks {
		h(e)
	}
}

// DocumentChanged returns the DocumentUpdated event for a change from before
// to after, or false when either snapshot is missing.
func DocumentChanged(before, after *store.Document, actor *string) (DomainEvent, bool) {
	if before == nil || after == nil {
		return DomainEvent{}, false
	}
	return DomainEvent{Type: DocumentUpdated, DocumentID: after.ID, Before: before, After: after, ActorID: actor}, true
}
