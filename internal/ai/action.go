package ai

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/automation"
	"github.com/crate-docs/crate/internal/store"
)

func init() {
	automation.RegisterAction(applySuggestions{})
}

type applyFunc func(ctx context.Context, docID string, fields []string) (ApplyResult, error)

var (
	applierMu sync.RWMutex
	applier   applyFunc
)

func setApplier(fn applyFunc) {
	applierMu.Lock()
	applier = fn
	applierMu.Unlock()
}

// applySuggestions writes pending AI suggestions when a rule says so.
// Suggestions are not applied on ingest unless a rule includes this action.
type applySuggestions struct{}

func (applySuggestions) Type() string        { return "applySuggestions" }
func (applySuggestions) NeedsDocument() bool { return true }

func (applySuggestions) Validate(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var p struct {
		Fields []string `json:"fields"`
	}
	return json.Unmarshal(raw, &p)
}

func (applySuggestions) Run(ctx context.Context, rc *automation.RunContext, params json.RawMessage) (automation.ActionResult, error) {
	var p struct {
		Fields []string `json:"fields"`
	}
	if len(params) > 0 && string(params) != "null" {
		if err := json.Unmarshal(params, &p); err != nil {
			return automation.ActionResult{}, err
		}
	}
	if rc != nil && rc.DryRun {
		return automation.ActionResult{Summary: "would apply AI suggestions"}, nil
	}
	if rc == nil || rc.Doc == nil {
		return automation.ActionResult{Skipped: true, Summary: "needs a document"}, nil
	}
	applierMu.RLock()
	fn := applier
	applierMu.RUnlock()
	if fn == nil {
		return automation.ActionResult{}, errAINotReady
	}
	res, err := fn(ctx, rc.Doc.ID, p.Fields)
	if err != nil {
		return automation.ActionResult{}, err
	}
	if len(res.Applied) == 0 {
		return automation.ActionResult{Skipped: true, Summary: "no pending suggestions"}, nil
	}
	if res.Document != nil {
		rc.Doc.Title = res.Document.Title
		rc.Doc.CorrespondentID = res.Document.CorrespondentID
		rc.Doc.DocumentTypeID = res.Document.DocumentTypeID
		rc.Doc.DocumentDate = res.Document.DocumentDate
		rc.Doc.TagIDs = res.Document.TagIDs
	}
	return automation.ActionResult{
		Summary: "applied " + strings.Join(res.Applied, ", "),
		Changed: true,
		Detail:  map[string]any{"fields": res.Applied},
	}, nil
}

var errAINotReady = errString("ai is not configured")

type errString string

func (e errString) Error() string { return string(e) }

// keep store referenced for the document fields copied above.
var _ = store.Document{}
