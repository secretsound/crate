package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// Condition fields.
const (
	FieldSource        = "source"
	FieldFolder        = "folder"
	FieldTags          = "tags"
	FieldCorrespondent = "correspondent"
	FieldDocumentType  = "documentType"
	FieldCustom        = "customField"
	FieldContent       = "content"
	FieldFilename      = "filename"
	FieldTitle         = "title"
	FieldMimeType      = "mimeType"
	FieldSize          = "size"
	FieldDocumentDate  = "documentDate"
)

var textOps = []string{"contains", "notContains", "matches", "startsWith", "endsWith", "equals"}
var dateOps = []string{"before", "after", "withinNext", "withinLast", "isSet", "isEmpty"}

// operators lists the valid operators per condition field.
var operators = map[string][]string{
	FieldSource:        {"is", "isNot"},
	FieldFolder:        {"is", "isNot", "within", "notWithin", "isEmpty", "isSet"},
	FieldTags:          {"any", "all", "none", "isEmpty", "isSet"},
	FieldCorrespondent: {"is", "isNot", "isEmpty", "isSet"},
	FieldDocumentType:  {"is", "isNot", "isEmpty", "isSet"},
	FieldCustom:        append([]string{"equals", "notEquals", "contains", "gt", "lt"}, dateOps...),
	FieldContent:       textOps,
	FieldFilename:      textOps,
	FieldTitle:         textOps,
	FieldMimeType:      {"is", "isNot", "startsWith"},
	FieldSize:          {"gt", "lt"},
	FieldDocumentDate:  dateOps,
}

// Subject is what conditions are evaluated against. Expensive parts
// (content, custom fields, folder ancestry) load lazily.
type Subject struct {
	Doc    *store.Document
	Source string
	Now    time.Time

	content     func() (string, error)
	fields      func() (map[string]string, error)
	folderIDPth func() (string, error)
}

// TraceItem records how one condition evaluated (dry runs).
type TraceItem struct {
	Depth    int    `json:"depth"`
	Op       string `json:"op,omitempty"`
	Field    string `json:"field,omitempty"`
	Operator string `json:"operator,omitempty"`
	Key      string `json:"key,omitempty"`
	Matched  bool   `json:"matched"`
	Actual   string `json:"actual,omitempty"`
	Error    string `json:"error,omitempty"`
}

const maxNesting = 5

// ValidateConditions checks fields, operators and values of a tree.
func ValidateConditions(n Node) error { return validateNode(n, 0) }

func validateNode(n Node, depth int) error {
	if depth > maxNesting {
		return fmt.Errorf("conditions are nested too deeply (max %d levels)", maxNesting)
	}
	if n.IsGroup() {
		if n.Op != "" && n.Op != "and" && n.Op != "or" {
			return fmt.Errorf("group op must be \"and\" or \"or\"")
		}
		if len(n.Items) > 50 {
			return fmt.Errorf("too many conditions in one group (max 50)")
		}
		for _, it := range n.Items {
			if err := validateNode(it, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if n.Field == "" {
		return nil // empty placeholder row
	}
	ops, ok := operators[n.Field]
	if !ok {
		return fmt.Errorf("unknown condition field %q", n.Field)
	}
	if !slices.Contains(ops, n.Operator) {
		return fmt.Errorf("operator %q is not valid for %s", n.Operator, n.Field)
	}
	if n.Field == FieldCustom && strings.TrimSpace(n.Key) == "" {
		return fmt.Errorf("custom field condition needs a field key")
	}
	if n.Operator == "matches" {
		pat := valueString(n.Value)
		if len(pat) > 500 {
			return fmt.Errorf("regular expression is too long")
		}
		if _, err := regexp.Compile("(?i)" + pat); err != nil {
			return fmt.Errorf("invalid regular expression: %v", err)
		}
	}
	switch n.Operator {
	case "before", "after", "withinNext", "withinLast":
		if _, err := resolveDate(valueString(n.Value), time.Now(), n.Operator); err != nil {
			return err
		}
	}
	return nil
}

// Evaluate reports whether the subject matches the tree. An empty tree
// matches everything.
func Evaluate(ctx context.Context, n Node, s *Subject) (bool, []TraceItem, error) {
	var trace []TraceItem
	ok, err := evalNode(ctx, n, s, 0, &trace)
	return ok, trace, err
}

func evalNode(ctx context.Context, n Node, s *Subject, depth int, trace *[]TraceItem) (bool, error) {
	if n.IsGroup() {
		op := n.Op
		if op == "" {
			op = "and"
		}
		idx := len(*trace)
		*trace = append(*trace, TraceItem{Depth: depth, Op: op})
		result := op == "and"
		hasItems := false
		for _, it := range n.Items {
			if it.Empty() {
				continue
			}
			hasItems = true
			ok, err := evalNode(ctx, it, s, depth+1, trace)
			if err != nil {
				return false, err
			}
			if op == "and" {
				result = result && ok
			} else {
				result = result || ok
			}
		}
		if !hasItems {
			result = true
		}
		(*trace)[idx].Matched = result
		return result, nil
	}
	if n.Field == "" {
		return true, nil
	}
	ok, actual, err := evalCondition(ctx, n, s)
	item := TraceItem{Depth: depth, Field: n.Field, Operator: n.Operator, Key: n.Key, Matched: ok, Actual: actual}
	if err != nil {
		item.Error = err.Error()
	}
	*trace = append(*trace, item)
	return ok, err
}

func valueString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
		return list[0]
	}
	return ""
}

func valueStrings(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	if s := valueString(raw); s != "" {
		return []string{s}
	}
	return nil
}

func valueNumber(raw json.RawMessage) (float64, bool) {
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f, true
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(valueString(raw)), 64); err == nil {
		return v, true
	}
	return 0, false
}

func ptrIn(p *string, ids []string) bool { return p != nil && slices.Contains(ids, *p) }

func evalCondition(ctx context.Context, n Node, s *Subject) (bool, string, error) {
	d := s.Doc
	if d == nil {
		return false, "", fmt.Errorf("no document")
	}
	switch n.Field {
	case FieldSource:
		in := slices.Contains(valueStrings(n.Value), s.Source)
		return in == (n.Operator == "is"), s.Source, nil

	case FieldFolder:
		target := valueString(n.Value)
		switch n.Operator {
		case "isEmpty":
			return d.FolderID == nil, "", nil
		case "isSet":
			return d.FolderID != nil, "", nil
		case "is":
			return d.FolderID != nil && *d.FolderID == target, "", nil
		case "isNot":
			return d.FolderID == nil || *d.FolderID != target, "", nil
		case "within", "notWithin":
			within := false
			if d.FolderID != nil {
				if *d.FolderID == target {
					within = true
				} else if s.folderIDPth != nil {
					p, err := s.folderIDPth()
					if err != nil {
						return false, "", err
					}
					within = strings.Contains(p, "/"+target+"/")
				}
			}
			return within == (n.Operator == "within"), "", nil
		}

	case FieldTags:
		want := valueStrings(n.Value)
		have := d.TagIDs
		switch n.Operator {
		case "isEmpty":
			return len(have) == 0, "", nil
		case "isSet":
			return len(have) > 0, "", nil
		case "any":
			for _, t := range want {
				if slices.Contains(have, t) {
					return true, "", nil
				}
			}
			return len(want) == 0, "", nil
		case "all":
			for _, t := range want {
				if !slices.Contains(have, t) {
					return false, "", nil
				}
			}
			return true, "", nil
		case "none":
			for _, t := range want {
				if slices.Contains(have, t) {
					return false, "", nil
				}
			}
			return true, "", nil
		}

	case FieldCorrespondent, FieldDocumentType:
		p := d.CorrespondentID
		if n.Field == FieldDocumentType {
			p = d.DocumentTypeID
		}
		switch n.Operator {
		case "isEmpty":
			return p == nil, "", nil
		case "isSet":
			return p != nil, "", nil
		case "is":
			return ptrIn(p, valueStrings(n.Value)), "", nil
		case "isNot":
			return !ptrIn(p, valueStrings(n.Value)), "", nil
		}

	case FieldContent, FieldFilename, FieldTitle:
		var text string
		switch n.Field {
		case FieldFilename:
			text = d.OriginalFilename
		case FieldTitle:
			text = d.Title
		default:
			if s.content != nil {
				c, err := s.content()
				if err != nil {
					return false, "", err
				}
				text = c
			}
		}
		ok, err := matchText(n.Operator, text, valueString(n.Value))
		actual := text
		if n.Field == FieldContent {
			actual = ""
		}
		return ok, actual, err

	case FieldMimeType:
		v := strings.ToLower(valueString(n.Value))
		switch n.Operator {
		case "is":
			return slices.ContainsFunc(valueStrings(n.Value), func(x string) bool { return strings.EqualFold(x, d.MimeType) }), d.MimeType, nil
		case "isNot":
			return !slices.ContainsFunc(valueStrings(n.Value), func(x string) bool { return strings.EqualFold(x, d.MimeType) }), d.MimeType, nil
		case "startsWith":
			return strings.HasPrefix(strings.ToLower(d.MimeType), v), d.MimeType, nil
		}

	case FieldSize:
		limit, ok := valueNumber(n.Value)
		if !ok {
			return false, "", fmt.Errorf("size needs a number of bytes")
		}
		actual := strconv.FormatInt(d.Size, 10)
		if n.Operator == "gt" {
			return float64(d.Size) > limit, actual, nil
		}
		return float64(d.Size) < limit, actual, nil

	case FieldDocumentDate:
		v := ""
		if d.DocumentDate != nil {
			v = *d.DocumentDate
		}
		ok, err := matchDate(n.Operator, v, valueString(n.Value), s.Now)
		return ok, v, err

	case FieldCustom:
		var values map[string]string
		if s.fields != nil {
			var err error
			if values, err = s.fields(); err != nil {
				return false, "", err
			}
		}
		v, set := values[n.Key]
		set = set && v != ""
		switch n.Operator {
		case "isSet":
			return set, v, nil
		case "isEmpty":
			return !set, v, nil
		case "before", "after", "withinNext", "withinLast":
			ok, err := matchDate(n.Operator, v, valueString(n.Value), s.Now)
			return ok, v, err
		case "gt", "lt":
			a, err1 := strconv.ParseFloat(strings.TrimSpace(v), 64)
			b, ok := valueNumber(n.Value)
			if err1 != nil || !ok {
				return false, v, nil
			}
			if n.Operator == "gt" {
				return a > b, v, nil
			}
			return a < b, v, nil
		case "equals":
			return strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(valueString(n.Value))), v, nil
		case "notEquals":
			return !strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(valueString(n.Value))), v, nil
		case "contains":
			return strings.Contains(strings.ToLower(v), strings.ToLower(valueString(n.Value))), v, nil
		}
	}
	return false, "", fmt.Errorf("unsupported condition %s %s", n.Field, n.Operator)
}

func matchText(op, text, want string) (bool, error) {
	lt, lw := strings.ToLower(text), strings.ToLower(want)
	switch op {
	case "contains":
		return strings.Contains(lt, lw), nil
	case "notContains":
		return !strings.Contains(lt, lw), nil
	case "startsWith":
		return strings.HasPrefix(lt, lw), nil
	case "endsWith":
		return strings.HasSuffix(lt, lw), nil
	case "equals":
		return strings.TrimSpace(lt) == strings.TrimSpace(lw), nil
	case "matches":
		re, err := regexp.Compile("(?i)" + want)
		if err != nil {
			return false, err
		}
		return re.MatchString(text), nil
	}
	return false, fmt.Errorf("unknown text operator %q", op)
}

func dayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// parseDay accepts YYYY-MM-DD or a full RFC 3339 timestamp.
func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// resolveDate turns a condition value into a day: an absolute date, or an
// offset from today ("+30d", "-1w"; withinNext/withinLast take "30d").
func resolveDate(v string, now time.Time, op string) (time.Time, error) {
	today := dayOf(now)
	if t, ok := parseDay(v); ok {
		return t, nil
	}
	days, err := OffsetDays(v)
	if err != nil {
		return time.Time{}, fmt.Errorf("date must be YYYY-MM-DD or an offset like +30d")
	}
	switch op {
	case "withinNext":
		days = abs(days)
	case "withinLast":
		days = -abs(days)
	}
	return today.AddDate(0, 0, days), nil
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func matchDate(op, actual, want string, now time.Time) (bool, error) {
	day, set := parseDay(actual)
	switch op {
	case "isSet":
		return set, nil
	case "isEmpty":
		return !set, nil
	}
	if !set {
		return false, nil
	}
	ref, err := resolveDate(want, now, op)
	if err != nil {
		return false, err
	}
	today := dayOf(now)
	switch op {
	case "before":
		return day.Before(ref), nil
	case "after":
		return day.After(ref), nil
	case "withinNext":
		return !day.Before(today) && !day.After(ref), nil
	case "withinLast":
		return !day.After(today) && !day.Before(ref), nil
	}
	return false, fmt.Errorf("unknown date operator %q", op)
}
