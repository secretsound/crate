package automation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/crate-docs/crate/internal/events"
)

// Trigger types.
const (
	TriggerDocumentAdded     = events.DocumentAdded
	TriggerDocumentProcessed = events.DocumentProcessed
	TriggerDocumentUpdated   = events.DocumentUpdated
	TriggerDocumentTagged    = "document.tagged"
	TriggerDocumentMoved     = "document.moved"
	TriggerFieldChanged      = events.FieldChanged
	TriggerDateReached       = "date.reached"
	TriggerSchedule          = "schedule"
	TriggerProcessingFailed  = events.ProcessingFailed
	TriggerBackupFailed      = events.BackupFailed
	TriggerStorageLow        = events.StorageLow
	TriggerGapDetected       = events.GapDetected
	TriggerRetentionDue      = events.RetentionDue
	TriggerIntegrityFailed   = events.IntegrityFailed
)

// TriggerTypes lists all trigger types in UI order.
var TriggerTypes = []string{
	TriggerDocumentAdded, TriggerDocumentProcessed, TriggerDocumentUpdated, TriggerDocumentTagged, TriggerDocumentMoved,
	TriggerFieldChanged, TriggerDateReached, TriggerSchedule, TriggerProcessingFailed, TriggerBackupFailed, TriggerStorageLow,
	TriggerIntegrityFailed, TriggerGapDetected, TriggerRetentionDue,
}

// Sources a document can arrive from (document.added filter).
var Sources = []string{events.SourceUpload, events.SourceEmail, events.SourceConsume, events.SourceFolder, events.SourceCloud, events.SourceWebDAV, events.SourceAPI, "scanner", "telegram", "clip"}

// Schedule modes.
const (
	ModeOnce   = "once"   // run the actions once, without a document
	ModeDigest = "digest" // one run listing documents added since the last run
	ModeEach   = "each"   // run the actions for every matching document
)

// DateFieldDocumentDate selects the built-in document date for date.reached.
const DateFieldDocumentDate = "documentDate"

// Trigger says when a rule runs. Only the fields relevant to Type are used.
type Trigger struct {
	Type string `json:"type"`
	// Sources limits document.added to some sources (empty: any).
	Sources []string `json:"sources,omitempty"`
	// TagIDs limits document.tagged to these tags being added (empty: any).
	TagIDs []string `json:"tagIds,omitempty"`
	// FolderID limits document.moved to moves into this folder.
	FolderID          string `json:"folderId,omitempty"`
	IncludeSubfolders bool   `json:"includeSubfolders,omitempty"`
	// Field is the custom field key (field.changed, date.reached).
	Field string `json:"field,omitempty"`
	// Offset shifts date.reached, e.g. "-30d" (30 days before), "+1w".
	Offset string `json:"offset,omitempty"`
	// Cron is a 5-field cron expression or @daily/@weekly (schedule).
	Cron string `json:"cron,omitempty"`
	// Mode is once, digest or each (schedule).
	Mode string `json:"mode,omitempty"`
}

// DocumentScoped reports whether runs of this trigger concern one document.
func (t Trigger) DocumentScoped() bool {
	switch t.Type {
	case TriggerBackupFailed, TriggerStorageLow, TriggerIntegrityFailed, TriggerGapDetected:
		return false
	case TriggerSchedule:
		return t.Mode == ModeEach
	}
	return true
}

var offsetRe = regexp.MustCompile(`^([+-]?)(\d{1,4})([dwmy]?)$`)

// OffsetDays parses an offset like "-30d", "2w", "+1m" into days.
func OffsetDays(s string) (int, error) {
	s = strings.ReplaceAll(strings.TrimSpace(strings.ToLower(s)), " ", "")
	if s == "" {
		return 0, nil
	}
	m := offsetRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("offset %q must look like -30d, 2w or +1m", s)
	}
	n, _ := strconv.Atoi(m[2])
	switch m[3] {
	case "w":
		n *= 7
	case "m":
		n *= 30
	case "y":
		n *= 365
	}
	if m[1] == "-" {
		n = -n
	}
	return n, nil
}

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// ParseCron validates a schedule expression.
func ParseCron(expr string) (cron.Schedule, error) {
	return cronParser.Parse(strings.TrimSpace(expr))
}

// Node is a condition tree. A node with Op ("and"/"or") is a group of
// Items; otherwise it is a single condition on Field.
type Node struct {
	Op    string `json:"op,omitempty"`
	Items []Node `json:"items,omitempty"`

	Field    string          `json:"field,omitempty"`
	Operator string          `json:"operator,omitempty"`
	Value    json.RawMessage `json:"value,omitempty"`
	// Key is the custom field key when Field is "customField".
	Key string `json:"key,omitempty"`
}

// IsGroup reports whether n is an AND/OR group.
func (n Node) IsGroup() bool { return n.Op != "" || (n.Field == "" && len(n.Items) > 0) }

// Empty reports whether n has no conditions at all.
func (n Node) Empty() bool {
	if !n.IsGroup() {
		return n.Field == ""
	}
	for _, it := range n.Items {
		if !it.Empty() {
			return false
		}
	}
	return true
}

// Action is one step of a rule. Params depend on Type.
type Action struct {
	ID     string          `json:"id,omitempty"`
	Type   string          `json:"type"`
	Params json.RawMessage `json:"params,omitempty"`
}

// Rule is an automation: when Trigger fires and Conditions match, run
// Actions in order.
type Rule struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Enabled       bool       `json:"enabled"`
	Trigger       Trigger    `json:"trigger"`
	Conditions    Node       `json:"conditions"`
	Actions       []Action   `json:"actions"`
	CreatedBy     *string    `json:"createdBy"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	LastRunAt     *time.Time `json:"lastRunAt"`
	LastRunStatus string     `json:"lastRunStatus"`
}

// Run statuses.
const (
	StatusSuccess = "success"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Run is one execution of a rule.
type Run struct {
	ID         string         `json:"id"`
	RuleID     string         `json:"ruleId"`
	DocumentID *string        `json:"documentId"`
	Trigger    string         `json:"trigger"`
	Status     string         `json:"status"`
	Error      string         `json:"error"`
	Actions    []ActionResult `json:"actions"`
	DurationMs int64          `json:"durationMs"`
	Depth      int            `json:"depth"`
	CreatedAt  time.Time      `json:"createdAt"`
	// DocumentTitle is filled in for listings.
	DocumentTitle string `json:"documentTitle,omitempty"`
}

// ActionResult reports what an action did (or would do in a dry run).
type ActionResult struct {
	ActionID string `json:"actionId,omitempty"`
	Type     string `json:"type"`
	// Summary is a short machine-friendly description, e.g. "tags +Bills".
	Summary string         `json:"summary"`
	Detail  map[string]any `json:"detail,omitempty"`
	Changed bool           `json:"changed"`
	Skipped bool           `json:"skipped,omitempty"`
	Error   string         `json:"error,omitempty"`
}
