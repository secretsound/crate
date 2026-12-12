// Package storage stores document files (originals, archive PDFs and
// thumbnails) behind a backend-neutral interface.
package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	ErrNotFound       = errors.New("storage: object not found")
	ErrNotImplemented = errors.New("storage: not implemented")
)

// Info describes a stored object.
type Info struct {
	Size    int64
	ModTime time.Time
}

// Storage is a flat key/value blob store. Keys use forward slashes, e.g.
// "originals/ab/abcdef...".
type Storage interface {
	// Put writes r under key, replacing any existing object.
	Put(ctx context.Context, key string, r io.Reader) error
	// PutFile moves (or copies) a local file into storage under key.
	PutFile(ctx context.Context, key, path string) error
	// Open returns a seekable reader for key.
	Open(ctx context.Context, key string) (io.ReadSeekCloser, Info, error)
	Stat(ctx context.Context, key string) (Info, error)
	Delete(ctx context.Context, key string) error
}

// LocalPather is implemented by backends that can expose an object as a
// local file path, which lets external tools read it without a copy.
type LocalPather interface {
	LocalPath(key string) (string, error)
}

// OriginalKey returns the content-addressed key for an original file.
func OriginalKey(sha256hex string) string {
	return "originals/" + sha256hex[:2] + "/" + sha256hex
}

// ArchiveKey returns the key of a document's archival PDF.
func ArchiveKey(docID string) string { return "archive/" + docID + ".pdf" }

// ThumbnailKey returns the key of a document's thumbnail.
func ThumbnailKey(docID, ext string) string { return "thumbnails/" + docID + ext }
