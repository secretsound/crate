package store

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/crate-docs/crate/internal/access"
)

// NewID returns a new time-ordered unique identifier.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Role        Role   `json:"role"`
	// FamilyRole is owner, adult, teen or guest (see internal/access). Role
	// is the legacy admin/member flag derived from it.
	FamilyRole    access.Role `json:"familyRole"`
	ActiveSpaceID *string `json:"activeSpaceId"`
	// AIIncludeSensitive lets this user's own AI read sensitive documents they
	// have not explicitly excluded. Default off. Other people, teens, guests,
	// and shared feeds are unaffected.
	AIIncludeSensitive bool      `json:"aiIncludeSensitive,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
	PasswordHash  string      `json:"-"`
	Disabled      bool        `json:"-"`
}

type Session struct {
	ID         string
	UserID     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
	// ReauthAt is when the session last re-entered a password or used a passkey.
	ReauthAt *time.Time
	// Method is how the session was created: password, passkey, sso or guest.
	Method string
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
	// SourceURL is the web page a clipped document came from.
	SourceURL string `json:"sourceUrl"`
	// Location is where the paper copy is kept ("Box 3").
	Location string `json:"location"`
	// PaperStatus is the explicit shred-safety choice (shred_ok, keep_original,
	// unknown) or "" to follow the Kind default; Paper is the effective value.
	PaperStatus string `json:"paperStatus"`
	Paper       string `json:"paper"`
	// NeedsReview is set when processing finishes a document a person still
	// needs to look at, and cleared when they mark it done in the inbox.
	// Uploads from the built-in MCP server stay false.
	NeedsReview bool `json:"needsReview"`
	// ExcludeFromAI skips suggestions, embeddings, and chat context for the
	// acting user. On a sensitive document this is that user's effective
	// choice (explicit exclude, explicit include, or the bulk setting), not a
	// household-wide switch.
	ExcludeFromAI bool `json:"excludeFromAi"`
	// ToCorrespondentID is the legacy addressee, which was chosen from senders.
	// New values are stored in ToEntityID.
	ToCorrespondentID *string `json:"toCorrespondentId,omitempty"`
	// ToEntityID is who the document is addressed to.
	ToEntityID *string  `json:"toEntityId"`
	PersonIDs  []string `json:"personIds"`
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
	OwnerID      *string `json:"ownerId"`
	// SpaceID is the space the document lives in (see internal/access).
	SpaceID *string `json:"spaceId"`
	// Sensitivity is normal, sensitive or secret.
	Sensitivity access.Sensitivity `json:"sensitivity"`
}

type Folder struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	ParentID      *string   `json:"parentId"`
	Path          string    `json:"path"`
	DocumentCount int       `json:"documentCount"`
	CreatedAt     time.Time `json:"createdAt"`
	SpaceID       *string   `json:"spaceId"`
	IDPath        string    `json:"-"`
}

type Tag struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Color         string  `json:"color"`
	ParentID      *string `json:"parentId"`
	DocumentCount int     `json:"documentCount"`
	SpaceID       *string `json:"spaceId"`
}

// NamedEntity is used for correspondents and document types.
type NamedEntity struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	DocumentCount int     `json:"documentCount"`
	SpaceID       *string `json:"spaceId"`
	// DefaultSensitivity (kinds only) is applied to new documents of the kind.
	DefaultSensitivity string `json:"defaultSensitivity,omitempty"`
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
