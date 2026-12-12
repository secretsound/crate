package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/crate-docs/crate/internal/notify"
	"github.com/crate-docs/crate/internal/store"
)

// ActionType implements one kind of rule action. Packages can add their own
// (AI extraction, export, ...) with RegisterAction from an init function.
type ActionType interface {
	Type() string
	// NeedsDocument reports whether the action only makes sense for a
	// document (it is skipped in document-less runs).
	NeedsDocument() bool
	Validate(params json.RawMessage) error
	// Run performs the action, or describes it without side effects when
	// rc.DryRun is set.
	Run(ctx context.Context, rc *RunContext, params json.RawMessage) (ActionResult, error)
}

var (
	registryMu sync.RWMutex
	registry   = map[string]ActionType{}
)

// RegisterAction adds an action type. It panics on duplicates.
func RegisterAction(a ActionType) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[a.Type()]; dup {
		panic("automation: duplicate action type " + a.Type())
	}
	registry[a.Type()] = a
}

func actionType(t string) (ActionType, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	a, ok := registry[t]
	return a, ok
}

// ActionInfo describes a registered action type.
type ActionInfo struct {
	Type          string `json:"type"`
	NeedsDocument bool   `json:"needsDocument"`
	BuiltIn       bool   `json:"builtIn"`
}

// ActionTypes lists registered action types, built-ins first.
func ActionTypes() []ActionInfo {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]ActionInfo, 0, len(registry))
	for t, a := range registry {
		out = append(out, ActionInfo{Type: t, NeedsDocument: a.NeedsDocument(), BuiltIn: slices.Contains(builtinOrder, t)})
	}
	sort.Slice(out, func(i, j int) bool {
		ii, jj := slices.Index(builtinOrder, out[i].Type), slices.Index(builtinOrder, out[j].Type)
		if ii < 0 {
			ii = 1000
		}
		if jj < 0 {
			jj = 1000
		}
		if ii != jj {
			return ii < jj
		}
		return out[i].Type < out[j].Type
	})
	return out
}

// Built-in action types.
const (
	ActionAddTags          = "addTags"
	ActionRemoveTags       = "removeTags"
	ActionSetFolder        = "setFolder"
	ActionSetCorrespondent = "setCorrespondent"
	ActionSetDocumentType  = "setDocumentType"
	ActionSetTitle         = "setTitle"
	ActionAddNote          = "addNote"
	ActionNotify           = "notify"
	ActionWebhook          = "webhook"
)

var builtinOrder = []string{ActionAddTags, ActionRemoveTags, ActionSetFolder, ActionSetCorrespondent, ActionSetDocumentType,
	ActionSetTitle, ActionAddNote, ActionNotify, ActionWebhook}

// RunContext is shared by the actions of one rule run.
type RunContext struct {
	Engine  *Engine
	Rule    *Rule
	Trigger string
	DryRun  bool
	// Doc is the working copy of the document (nil for document-less runs);
	// document actions update it and Patch, which is saved after the run.
	Doc   *store.Document
	Patch store.DocumentPatch
	Data  *notify.TemplateData
	look  *lookups
}

// names returns name tables for tags, folders, correspondents and types.
func (rc *RunContext) names() *lookups { return rc.look }

func decodeParams[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, fmt.Errorf("invalid parameters: %v", err)
	}
	return v, nil
}

// ---- tags

type tagParams struct {
	TagIDs []string `json:"tagIds"`
}

type tagsAction struct{ add bool }

func (a tagsAction) Type() string {
	if a.add {
		return ActionAddTags
	}
	return ActionRemoveTags
}
func (tagsAction) NeedsDocument() bool { return true }
func (tagsAction) Validate(raw json.RawMessage) error {
	p, err := decodeParams[tagParams](raw)
	if err != nil {
		return err
	}
	if len(p.TagIDs) == 0 {
		return errors.New("choose at least one tag")
	}
	return nil
}

func (a tagsAction) Run(_ context.Context, rc *RunContext, raw json.RawMessage) (ActionResult, error) {
	p, _ := decodeParams[tagParams](raw)
	res := ActionResult{Type: a.Type()}
	tags := slices.Clone(rc.Doc.TagIDs)
	var changed []string
	for _, id := range p.TagIDs {
		if _, ok := rc.names().tags[id]; !ok {
			return res, fmt.Errorf("tag %s no longer exists", id)
		}
		has := slices.Contains(tags, id)
		switch {
		case a.add && !has:
			tags = append(tags, id)
			changed = append(changed, id)
		case !a.add && has:
			tags = slices.DeleteFunc(tags, func(x string) bool { return x == id })
			changed = append(changed, id)
		}
	}
	names := rc.names().tagNames(p.TagIDs)
	res.Detail = map[string]any{"tags": names}
	res.Changed = len(changed) > 0
	sign := "+"
	if !a.add {
		sign = "-"
	}
	res.Summary = "tags " + sign + strings.Join(names, ", "+sign)
	if res.Changed {
		rc.Doc.TagIDs = tags
		rc.Patch.TagIDs = store.Optional[[]string]{Set: true, Value: &tags}
	}
	return res, nil
}

// ---- references (folder, correspondent, document type)

type refAction struct {
	typ   string
	param string
}

func (a refAction) Type() string      { return a.typ }
func (refAction) NeedsDocument() bool { return true }
func (a refAction) Validate(raw json.RawMessage) error {
	var m map[string]*string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("invalid parameters: %v", err)
		}
	}
	if _, ok := m[a.param]; !ok {
		return fmt.Errorf("%s is required (null clears it)", a.param)
	}
	return nil
}

func (a refAction) Run(_ context.Context, rc *RunContext, raw json.RawMessage) (ActionResult, error) {
	var m map[string]*string
	_ = json.Unmarshal(raw, &m)
	id := m[a.param]
	if id != nil && *id == "" {
		id = nil
	}
	res := ActionResult{Type: a.typ}
	l := rc.names()
	var (
		cur   **string
		opt   *store.Optional[string]
		table map[string]string
	)
	switch a.typ {
	case ActionSetFolder:
		cur, opt, table = &rc.Doc.FolderID, &rc.Patch.FolderID, l.folders
	case ActionSetCorrespondent:
		cur, opt, table = &rc.Doc.CorrespondentID, &rc.Patch.CorrespondentID, l.correspondents
	default:
		cur, opt, table = &rc.Doc.DocumentTypeID, &rc.Patch.DocumentTypeID, l.documentTypes
	}
	name := ""
	if id != nil {
		var ok bool
		if name, ok = table[*id]; !ok {
			return res, fmt.Errorf("%s %s no longer exists", strings.TrimSuffix(a.param, "Id"), *id)
		}
	}
	res.Detail = map[string]any{"name": name}
	res.Summary = strings.TrimPrefix(a.typ, "set") + " = " + name
	same := (*cur == nil && id == nil) || (*cur != nil && id != nil && **cur == *id)
	if !same {
		res.Changed = true
		*cur = id
		*opt = store.Optional[string]{Set: true, Value: id}
	}
	return res, nil
}

// ---- title and note

type templateParams struct {
	Template string `json:"template"`
}

type setTitleAction struct{}

func (setTitleAction) Type() string        { return ActionSetTitle }
func (setTitleAction) NeedsDocument() bool { return true }
func (setTitleAction) Validate(raw json.RawMessage) error {
	p, err := decodeParams[templateParams](raw)
	if err != nil {
		return err
	}
	if strings.TrimSpace(p.Template) == "" {
		return errors.New("title template is empty")
	}
	return notify.Validate(p.Template)
}

func (setTitleAction) Run(_ context.Context, rc *RunContext, raw json.RawMessage) (ActionResult, error) {
	p, _ := decodeParams[templateParams](raw)
	res := ActionResult{Type: ActionSetTitle}
	title, err := notify.Render(p.Template, *rc.Data)
	if err != nil {
		return res, err
	}
	title = strings.TrimSpace(strings.ReplaceAll(title, "\n", " "))
	if title == "" {
		return res, errors.New("title template rendered empty")
	}
	if r := []rune(title); len(r) > 500 {
		title = string(r[:500])
	}
	res.Summary = "title = " + title
	res.Detail = map[string]any{"title": title}
	if title != rc.Doc.Title {
		res.Changed = true
		rc.Doc.Title = title
		rc.Patch.Title = store.Optional[string]{Set: true, Value: &title}
	}
	return res, nil
}

type addNoteAction struct{}

func (addNoteAction) Type() string        { return ActionAddNote }
func (addNoteAction) NeedsDocument() bool { return true }
func (addNoteAction) Validate(raw json.RawMessage) error {
	p, err := decodeParams[templateParams](raw)
	if err != nil {
		return err
	}
	if strings.TrimSpace(p.Template) == "" {
		return errors.New("note is empty")
	}
	return notify.Validate(p.Template)
}

func (addNoteAction) Run(_ context.Context, rc *RunContext, raw json.RawMessage) (ActionResult, error) {
	p, _ := decodeParams[templateParams](raw)
	res := ActionResult{Type: ActionAddNote}
	note, err := notify.Render(p.Template, *rc.Data)
	if err != nil {
		return res, err
	}
	note = strings.TrimSpace(note)
	res.Summary = "note: " + note
	res.Detail = map[string]any{"note": note}
	if note == "" || strings.Contains(rc.Doc.Notes, note) {
		return res, nil
	}
	notes := note
	if strings.TrimSpace(rc.Doc.Notes) != "" {
		notes = strings.TrimRight(rc.Doc.Notes, "\n") + "\n\n" + note
	}
	res.Changed = true
	rc.Doc.Notes = notes
	rc.Patch.Notes = store.Optional[string]{Set: true, Value: &notes}
	return res, nil
}

// ---- notify

type notifyParams struct {
	DestinationID string   `json:"destinationId"`
	UserIDs       []string `json:"userIds"`
	AllUsers      bool     `json:"allUsers"`
	Title         string   `json:"title"`
	Message       string   `json:"message"`
	Priority      string   `json:"priority"`
}

type notifyAction struct{}

func (notifyAction) Type() string        { return ActionNotify }
func (notifyAction) NeedsDocument() bool { return false }
func (notifyAction) Validate(raw json.RawMessage) error {
	p, err := decodeParams[notifyParams](raw)
	if err != nil {
		return err
	}
	if p.DestinationID == "" && len(p.UserIDs) == 0 && !p.AllUsers {
		return errors.New("choose who to notify")
	}
	switch p.Priority {
	case "", "low", "normal", "high":
	default:
		return errors.New("priority must be low, normal or high")
	}
	if err := notify.Validate(p.Title); err != nil {
		return fmt.Errorf("title: %w", err)
	}
	if err := notify.Validate(p.Message); err != nil {
		return fmt.Errorf("message: %w", err)
	}
	return nil
}

func defaultTitle(rc *RunContext) string {
	if rc.Data.HasDocument {
		return rc.Rule.Name + ": " + rc.Data.Document.Title
	}
	return rc.Rule.Name
}

func (notifyAction) Run(ctx context.Context, rc *RunContext, raw json.RawMessage) (ActionResult, error) {
	p, _ := decodeParams[notifyParams](raw)
	res := ActionResult{Type: ActionNotify}
	title, err := notify.Render(p.Title, *rc.Data)
	if err != nil {
		return res, fmt.Errorf("title: %w", err)
	}
	if strings.TrimSpace(title) == "" {
		title = defaultTitle(rc)
	}
	body, err := notify.Render(p.Message, *rc.Data)
	if err != nil {
		return res, fmt.Errorf("message: %w", err)
	}
	if strings.TrimSpace(body) == "" && len(rc.Data.Documents) > 0 {
		body = rc.Data.DocumentList()
	}
	msg := notify.Message{Title: strings.TrimSpace(title), Body: strings.TrimSpace(body), Link: rc.Data.Document.Link,
		Priority: p.Priority, Event: rc.Trigger, Data: rc.Data}
	ref := notify.Ref{RuleID: rc.Rule.ID, DocumentID: rc.Data.Document.ID}
	if rc.Trigger == TriggerProcessingFailed || rc.Trigger == TriggerBackupFailed || rc.Trigger == TriggerStorageLow || rc.Trigger == TriggerIntegrityFailed {
		ref.Level = "warning"
	}

	target := ""
	n := rc.Engine.notify
	switch {
	case p.DestinationID != "":
		if n != nil {
			if d, err := n.GetDestination(ctx, p.DestinationID); err == nil {
				target = d.Name
			} else if errors.Is(err, store.ErrNotFound) {
				return res, errors.New("notification destination no longer exists")
			}
		}
	case p.AllUsers:
		target = "everyone"
	default:
		target = strings.Join(rc.names().userNames(p.UserIDs), ", ")
	}
	res.Summary = "notify " + target
	res.Detail = map[string]any{"to": target, "title": msg.Title, "message": msg.Body}
	if rc.DryRun {
		return res, nil
	}
	if n == nil {
		return res, errors.New("notifications are not available")
	}
	switch {
	case p.DestinationID != "":
		err = n.DeliverTo(ctx, p.DestinationID, msg, ref)
	case p.AllUsers:
		err = n.NotifyUsers(ctx, nil, msg, ref)
	default:
		err = n.NotifyUsers(ctx, p.UserIDs, msg, ref)
	}
	if err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

// ---- direct webhook

type webhookParams struct {
	URL          string            `json:"url"`
	Method       string            `json:"method"`
	Headers      map[string]string `json:"headers"`
	BodyTemplate string            `json:"bodyTemplate"`
}

type webhookAction struct{}

func (webhookAction) Type() string        { return ActionWebhook }
func (webhookAction) NeedsDocument() bool { return false }
func (webhookAction) Validate(raw json.RawMessage) error {
	p, err := decodeParams[webhookParams](raw)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://") {
		return errors.New("webhook URL must start with http:// or https://")
	}
	if p.BodyTemplate != "" {
		return notify.Validate(p.BodyTemplate)
	}
	return nil
}

func (webhookAction) Run(ctx context.Context, rc *RunContext, raw json.RawMessage) (ActionResult, error) {
	p, _ := decodeParams[webhookParams](raw)
	res := ActionResult{Type: ActionWebhook, Summary: "webhook " + p.URL}
	headers := map[string]any{}
	for k, v := range p.Headers {
		headers[k] = v
	}
	d := &notify.Destination{Name: "webhook", Provider: notify.ProviderWebhook, Enabled: true, Secrets: map[string]string{},
		Config: map[string]any{"url": p.URL, "method": p.Method, "headers": headers, "bodyTemplate": p.BodyTemplate}}
	title := defaultTitle(rc)
	msg := notify.Message{Title: title, Link: rc.Data.Document.Link, Event: rc.Trigger, Data: rc.Data}
	if rc.DryRun {
		if p.BodyTemplate != "" {
			body, err := notify.RenderJSON(p.BodyTemplate, *rc.Data)
			if err != nil {
				return res, err
			}
			res.Detail = map[string]any{"body": body}
		}
		return res, nil
	}
	sender := notify.NewSender()
	if rc.Engine.notify != nil {
		sender = rc.Engine.notify.Sender
	}
	if err := sender.Send(ctx, d, msg); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}

func init() {
	RegisterAction(tagsAction{add: true})
	RegisterAction(tagsAction{add: false})
	RegisterAction(refAction{typ: ActionSetFolder, param: "folderId"})
	RegisterAction(refAction{typ: ActionSetCorrespondent, param: "correspondentId"})
	RegisterAction(refAction{typ: ActionSetDocumentType, param: "documentTypeId"})
	RegisterAction(setTitleAction{})
	RegisterAction(addNoteAction{})
	RegisterAction(notifyAction{})
	RegisterAction(webhookAction{})
}
