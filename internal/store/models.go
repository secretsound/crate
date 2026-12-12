package store

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// NewID returns a new time-ordered unique identifier.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	DisplayName  string    `json:"displayName"`
	Email        string    `json:"email"`
	Role         Role      `json:"role"`
	CreatedAt    time.Time `json:"createdAt"`
	PasswordHash string    `json:"-"`
	Disabled     bool      `json:"-"`
}

type Session struct {
	ID         string
	UserID     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
}

type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	// Scope is read or write. Write tokens may update and upload through MCP.
	Scope  string `json:"scope"`
	UserID string `json:"-"`
}

type DocumentStatus string

const (
	StatusPending    DocumentStatus = "pending"
	StatusProcessing DocumentStatus = "processing"
	StatusReady      DocumentStatus = "ready"
	StatusFailed     DocumentStatus = "failed"
)

type Document struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	OriginalFilename string         `json:"originalFilename"`
	MimeType         string         `json:"mimeType"`
	Size             int64          `json:"size"`
	PageCount        *int           `json:"pageCount"`
	Checksum         string         `json:"checksum"`
	Status           DocumentStatus `json:"status"`
	Error            *string        `json:"error"`
	FolderID         *string        `json:"folderId"`
	CorrespondentID  *string        `json:"correspondentId"`
	DocumentTypeID   *string        `json:"documentTypeId"`
	TagIDs           []string       `json:"tagIds"`
	ASN              *int64         `json:"asn"`
	DocumentDate     *string        `json:"documentDate"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	HasArchive       bool           `json:"hasArchive"`
	Notes            string         `json:"notes"`
	DeletedAt        *time.Time     `json:"deletedAt,omitempty"`
	Duplicate        bool           `json:"duplicate,omitempty"`
	// Source is how the document arrived: upload, consume, email, cloud,
	// webdav, ftp, filerequest or api. SourceDetail names the account,
	// rule, sender or request.
	Source       string          `json:"source"`
	SourceDetail string          `json:"sourceDetail"`
	PaymentInfo  json.RawMessage `json:"paymentInfo,omitempty"`
	// NeedsReview is set on ingest and cleared when the user marks the
	// document done in the inbox review queue.
	NeedsReview bool `json:"needsReview"`
	// ExcludeFromAI skips suggestions, embeddings, and chat context.
	ExcludeFromAI     bool     `json:"excludeFromAi"`
	ToCorrespondentID *string  `json:"toCorrespondentId"`
	PersonIDs         []string `json:"personIds"`
	// EntityIDs mirrors PersonIDs under the entity name.
	EntityIDs           []string `json:"entityIds"`
	PossibleDuplicateOf *string  `json:"possibleDuplicateOf"`
	CurrentVersion      int      `json:"currentVersion"`
	// Fields maps custom field IDs to typed values (see FieldValue).
	Fields map[string]any `json:"fields"`
	// MissingFields lists required field IDs (from the Kind) without a value.
	MissingFields []string `json:"missingFields"`
	// SupersededBy is the newest document that supersedes this one.
	SupersededBy *string `json:"supersededBy"`
	VersionKey   *string `json:"-"`

	OriginalKey  string  `json:"-"`
	ArchiveKey   *string `json:"-"`
	ThumbnailKey *string `json:"-"`
	OwnerID      *string `json:"-"`
}

type Folder struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	ParentID      *string   `json:"parentId"`
	Path          string    `json:"path"`
	DocumentCount int       `json:"documentCount"`
	CreatedAt     time.Time `json:"createdAt"`
	IDPath        string    `json:"-"`
}

type Tag struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Color         string  `json:"color"`
	ParentID      *string `json:"parentId"`
	DocumentCount int     `json:"documentCount"`
}

// NamedEntity is used for correspondents and document types.
type NamedEntity struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DocumentCount int    `json:"documentCount"`
}

type JobStatus string

const (
	JobPending JobStatus = "pending"
	JobRunning JobStatus = "running"
	JobDone    JobStatus = "done"
	JobFailed  JobStatus = "failed"
)

type Job struct {
	ID          string
	Type        string
	Payload     []byte
	Status      JobStatus
	DocumentID  *string
	Attempts    int
	MaxAttempts int
	LastError   *string
	RunAt       time.Time
}

type Stats struct {
	Documents    int   `json:"documents"`
	Inbox        int   `json:"inbox"`
	NeedsReview  int   `json:"needsReview"`
	Processing   int   `json:"processing"`
	StorageBytes int64 `json:"storageBytes"`
	Tags         int   `json:"tags"`
	Folders      int   `json:"folders"`
}

type QueueCounts struct {
	Pending int `json:"pending"`
	Running int `json:"running"`
	Failed  int `json:"failed"`
}
