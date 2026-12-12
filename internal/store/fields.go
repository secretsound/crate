package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// FieldType enumerates custom field types.
type FieldType string

const (
	FieldText        FieldType = "text"
	FieldLongText    FieldType = "longtext"
	FieldNumber      FieldType = "number"
	FieldMoney       FieldType = "money"
	FieldDate        FieldType = "date"
	FieldBoolean     FieldType = "boolean"
	FieldURL         FieldType = "url"
	FieldSelect      FieldType = "select"
	FieldMultiSelect FieldType = "multiselect"
	FieldDocument    FieldType = "document"
	FieldPerson      FieldType = "person"
)

// FieldTypes lists all valid field types.
var FieldTypes = []FieldType{FieldText, FieldLongText, FieldNumber, FieldMoney, FieldDate, FieldBoolean, FieldURL,
	FieldSelect, FieldMultiSelect, FieldDocument, FieldPerson}

// FieldOptions are type-specific settings.
type FieldOptions struct {
	Choices  []string `json:"choices,omitempty"`  // select, multiselect
	Currency string   `json:"currency,omitempty"` // money: default ISO 4217 code
}

// FieldDefinition describes a custom field.
type FieldDefinition struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Key         string       `json:"key"` // stable slug used in search syntax, e.g. policy_number
	Type        FieldType    `json:"type"`
	Options     FieldOptions `json:"options"`
	Description string       `json:"description"`
	// KindIDs lists the document types that include this field.
	KindIDs       []string  `json:"kindIds"`
	DocumentCount int       `json:"documentCount"`
	CreatedAt     time.Time `json:"createdAt"`
	SpaceID       *string   `json:"spaceId"`
}

// KindField is one entry of a document type's field template.
type KindField struct {
	FieldID  string `json:"fieldId"`
	Required bool   `json:"required"`
	Position int    `json:"position"`
}

// Money is the value of a money field.
type Money struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

var (
	fieldKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	safeIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
)

// FieldKeyFromName derives a key like "policy_number" from "Policy number".
func FieldKeyFromName(name string) string {
	var b strings.Builder
	us := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			us = false
		default:
			if !us && b.Len() > 0 {
				b.WriteByte('_')
				us = true
			}
		}
	}
	k := strings.Trim(b.String(), "_")
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		k = "f_" + k
	}
	if len(k) > 64 {
		k = k[:64]
	}
	return strings.TrimRight(k, "_")
}

func validFieldType(t FieldType) bool { return slices.Contains(FieldTypes, t) }

func (s *Store) validateFieldDef(f *FieldDefinition) error {
	var err error
	if f.Name, err = validName(f.Name); err != nil {
		return err
	}
	if f.Key == "" {
		f.Key = FieldKeyFromName(f.Name)
	}
	f.Key = strings.ToLower(strings.TrimSpace(f.Key))
	if !fieldKeyRe.MatchString(f.Key) {
		return fmt.Errorf("%w: key must start with a letter and contain only a-z, 0-9 and _", ErrInvalidInput)
	}
	if !validFieldType(f.Type) {
		return fmt.Errorf("%w: unknown field type %q", ErrInvalidInput, f.Type)
	}
	if f.Type == FieldSelect || f.Type == FieldMultiSelect {
		seen := map[string]bool{}
		var choices []string
		for _, c := range f.Options.Choices {
			c = strings.TrimSpace(c)
			if c != "" && !seen[strings.ToLower(c)] {
				seen[strings.ToLower(c)] = true
				choices = append(choices, c)
			}
		}
		f.Options.Choices = choices
	} else {
		f.Options.Choices = nil
	}
	if f.Type == FieldMoney {
		f.Options.Currency = strings.ToUpper(strings.TrimSpace(f.Options.Currency))
		if f.Options.Currency == "" {
			f.Options.Currency = "USD"
		}
		if !currencyRe.MatchString(f.Options.Currency) {
			return fmt.Errorf("%w: currency must be a 3-letter code like USD", ErrInvalidInput)
		}
	} else {
		f.Options.Currency = ""
	}
	return nil
}

const fieldSelect = `SELECT f.id, f.name, f.key, f.type, f.options, f.description, f.created_at, f.space_id,
	(SELECT COUNT(*) FROM document_field_values v JOIN documents d ON d.id = v.document_id
	 WHERE v.field_id = f.id AND d.deleted_at IS NULL{DV})
	FROM field_definitions f`

func scanField(row scanner) (*FieldDefinition, error) {
	var (
		f    FieldDefinition
		opts string
		ct   nullTime
	)
	if err := row.Scan(&f.ID, &f.Name, &f.Key, &f.Type, &opts, &f.Description, &ct, &f.SpaceID, &f.DocumentCount); err != nil {
		return nil, mapErr(err)
	}
	_ = json.Unmarshal([]byte(opts), &f.Options)
	f.CreatedAt = ct.Time
	f.KindIDs = []string{}
	return &f, nil
}

// ListFieldDefinitions returns all custom fields ordered by name.
func (s *Store) ListFieldDefinitions(ctx context.Context) ([]*FieldDefinition, error) {
	q, qargs := taxQuery(ctx, fieldSelect, taxField, "f", "")
	rows, err := s.r.query(ctx, q+` ORDER BY lower(f.name)`, qargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*FieldDefinition{}
	byID := map[string]*FieldDefinition{}
	for rows.Next() {
		f, err := scanField(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
		byID[f.ID] = f
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	kr, err := s.r.query(ctx, `SELECT field_id, document_type_id FROM kind_fields ORDER BY position`)
	if err != nil {
		return nil, err
	}
	defer kr.Close()
	for kr.Next() {
		var fid, kid string
		if err := kr.Scan(&fid, &kid); err != nil {
			return nil, err
		}
		if f := byID[fid]; f != nil {
			f.KindIDs = append(f.KindIDs, kid)
		}
	}
	return out, kr.Err()
}

// GetFieldDefinition looks a field up by ID or key.
func (s *Store) GetFieldDefinition(ctx context.Context, idOrKey string) (*FieldDefinition, error) {
	q, qargs := taxQuery(ctx, fieldSelect, taxField, "f", "f.id = ? OR lower(f.key) = lower(?)", idOrKey, idOrKey)
	f, err := scanField(s.r.queryRow(ctx, q, qargs...))
	if err != nil {
		return nil, err
	}
	rows, err := s.r.query(ctx, `SELECT document_type_id FROM kind_fields WHERE field_id = ? ORDER BY position`, f.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		f.KindIDs = append(f.KindIDs, k)
	}
	return f, rows.Err()
}

// CreateFieldDefinition inserts a field. ID may be preset (imports).
func (s *Store) CreateFieldDefinition(ctx context.Context, f *FieldDefinition) (*FieldDefinition, error) {
	if err := s.validateFieldDef(f); err != nil {
		return nil, err
	}
	if f.ID == "" {
		f.ID = NewID()
	}
	opts, _ := json.Marshal(f.Options)
	t := s.ts(now())
	if _, err := s.r.exec(ctx, `INSERT INTO field_definitions (id, name, key, type, options, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, f.ID, f.Name, f.Key, string(f.Type), string(opts), f.Description, t, t); err != nil {
		return nil, mapErr(err)
	}
	scopeNew(ctx, s.r, "field_definitions", f.ID)
	return s.GetFieldDefinition(ctx, f.ID)
}

// FieldDefinitionPatch updates a field. The type cannot change once values
// exist, because stored values would no longer match.
type FieldDefinitionPatch struct {
	Name        *string
	Key         *string
	Type        *FieldType
	Options     *FieldOptions
	Description *string
}

func (s *Store) UpdateFieldDefinition(ctx context.Context, id string, p FieldDefinitionPatch) (*FieldDefinition, error) {
	if err := taxEditable(ctx, s.r, "field_definitions", taxField, id); err != nil {
		return nil, err
	}
	f, err := s.GetFieldDefinition(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Type != nil && *p.Type != f.Type {
		if f.DocumentCount > 0 {
			return nil, fmt.Errorf("%w: the type of a field that is in use cannot be changed", ErrInvalidInput)
		}
		f.Type = *p.Type
	}
	if p.Name != nil {
		f.Name = *p.Name
	}
	if p.Key != nil {
		f.Key = *p.Key
	}
	if p.Options != nil {
		f.Options = *p.Options
	}
	if p.Description != nil {
		f.Description = *p.Description
	}
	if err := s.validateFieldDef(f); err != nil {
		return nil, err
	}
	opts, _ := json.Marshal(f.Options)
	if err := affected(s.r.exec(ctx, `UPDATE field_definitions SET name = ?, key = ?, type = ?, options = ?, description = ?, updated_at = ? WHERE id = ?`,
		f.Name, f.Key, string(f.Type), string(opts), f.Description, s.ts(now()), f.ID)); err != nil {
		return nil, mapErr(err)
	}
	return s.GetFieldDefinition(ctx, f.ID)
}

func (s *Store) DeleteFieldDefinition(ctx context.Context, id string) error {
	if err := taxEditable(ctx, s.r, "field_definitions", taxField, id); err != nil {
		return err
	}
	return affected(s.r.exec(ctx, `DELETE FROM field_definitions WHERE id = ?`, id))
}

// GetKindFields returns the field template of a document type.
func (s *Store) GetKindFields(ctx context.Context, kindID string) ([]KindField, error) {
	rows, err := s.r.query(ctx, `SELECT field_id, required, position FROM kind_fields WHERE document_type_id = ? ORDER BY position, field_id`, kindID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []KindField{}
	for rows.Next() {
		var k KindField
		if err := rows.Scan(&k.FieldID, &k.Required, &k.Position); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// SetKindFields replaces the field template of a document type.
func (s *Store) SetKindFields(ctx context.Context, kindID string, fields []KindField) error {
	if _, err := s.GetEntity(ctx, DocumentTypes, kindID); err != nil {
		return err
	}
	return s.tx(ctx, func(r runner) error {
		if _, err := r.exec(ctx, `DELETE FROM kind_fields WHERE document_type_id = ?`, kindID); err != nil {
			return err
		}
		seen := map[string]bool{}
		for i, k := range fields {
			if seen[k.FieldID] {
				continue
			}
			seen[k.FieldID] = true
			if _, err := r.exec(ctx, `INSERT INTO kind_fields (document_type_id, field_id, required, position) VALUES (?, ?, ?, ?)`,
				kindID, k.FieldID, k.Required, i); err != nil {
				return mapErr(err)
			}
		}
		return nil
	})
}

// ListAllKindFields returns every kind's template keyed by document type ID.
func (s *Store) ListAllKindFields(ctx context.Context) (map[string][]KindField, error) {
	rows, err := s.r.query(ctx, `SELECT document_type_id, field_id, required, position FROM kind_fields ORDER BY document_type_id, position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]KindField{}
	for rows.Next() {
		var kid string
		var k KindField
		if err := rows.Scan(&kid, &k.FieldID, &k.Required, &k.Position); err != nil {
			return nil, err
		}
		out[kid] = append(out[kid], k)
	}
	return out, rows.Err()
}

// storedValue is a field value split into typed columns.
type storedValue struct {
	Text   *string
	Number *float64
	Date   *string
	Bool   *bool
	JSON   *string
}

// NormalizeFieldValue validates a raw JSON value against a field definition
// and returns the canonical value (nil means "clear").
func NormalizeFieldValue(f *FieldDefinition, raw json.RawMessage) (any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	bad := func(format string, a ...any) error {
		return fmt.Errorf("%w: field %q: %s", ErrInvalidInput, f.Name, fmt.Sprintf(format, a...))
	}
	switch f.Type {
	case FieldText, FieldLongText, FieldURL, FieldSelect, FieldDocument, FieldPerson:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			// Be forgiving with numbers typed into text fields.
			var n json.Number
			if json.Unmarshal(raw, &n) != nil || f.Type != FieldText {
				return nil, bad("expected a string")
			}
			v = n.String()
		}
		if f.Type != FieldLongText {
			v = strings.TrimSpace(v)
		}
		if v == "" {
			return nil, nil
		}
		limit := 1000
		if f.Type == FieldLongText {
			limit = 20000
		}
		if len(v) > limit {
			return nil, bad("value too long")
		}
		switch f.Type {
		case FieldURL:
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto") || (u.Scheme != "mailto" && u.Host == "") {
				return nil, bad("expected an http(s) URL")
			}
		case FieldSelect:
			c, ok := matchChoice(f.Options.Choices, v)
			if !ok {
				return nil, bad("%q is not one of the options", v)
			}
			v = c
		}
		return v, nil
	case FieldNumber:
		n, err := parseNumber(raw)
		if err != nil {
			return nil, bad("expected a number")
		}
		return n, nil
	case FieldMoney:
		var m struct {
			Amount   json.RawMessage `json:"amount"`
			Currency string          `json:"currency"`
		}
		if err := json.Unmarshal(raw, &m); err != nil || len(m.Amount) == 0 {
			// A bare number uses the field's default currency.
			n, err := parseNumber(raw)
			if err != nil {
				return nil, bad("expected an amount")
			}
			return Money{Amount: n, Currency: f.Options.Currency}, nil
		}
		if string(m.Amount) == "null" {
			return nil, nil
		}
		n, err := parseNumber(m.Amount)
		if err != nil {
			return nil, bad("expected an amount")
		}
		cur := strings.ToUpper(strings.TrimSpace(m.Currency))
		if cur == "" {
			cur = f.Options.Currency
		}
		if !currencyRe.MatchString(cur) {
			return nil, bad("currency must be a 3-letter code")
		}
		return Money{Amount: math.Round(n*100) / 100, Currency: cur}, nil
	case FieldDate:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, bad("expected a date (YYYY-MM-DD)")
		}
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, nil
		}
		if len(v) >= 10 {
			v = v[:10]
		}
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return nil, bad("expected a date (YYYY-MM-DD)")
		}
		return v, nil
	case FieldBoolean:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			var s string
			if json.Unmarshal(raw, &s) != nil {
				return nil, bad("expected true or false")
			}
			switch strings.ToLower(s) {
			case "true", "yes", "1":
				b = true
			case "false", "no", "0":
			default:
				return nil, bad("expected true or false")
			}
		}
		return b, nil
	case FieldMultiSelect:
		var vs []string
		if err := json.Unmarshal(raw, &vs); err != nil {
			var one string
			if json.Unmarshal(raw, &one) != nil {
				return nil, bad("expected a list of options")
			}
			vs = []string{one}
		}
		out := []string{}
		for _, v := range vs {
			c, ok := matchChoice(f.Options.Choices, strings.TrimSpace(v))
			if !ok {
				return nil, bad("%q is not one of the options", v)
			}
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	}
	return nil, bad("unsupported type")
}

func matchChoice(choices []string, v string) (string, bool) {
	for _, c := range choices {
		if strings.EqualFold(c, v) {
			return c, true
		}
	}
	return "", false
}

func parseNumber(raw json.RawMessage) (float64, error) {
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, fmt.Errorf("not finite")
		}
		return n, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return 0, err
	}
	s = strings.NewReplacer(",", "", " ", "", "$", "", "€", "", "£", "").Replace(s)
	return strconv.ParseFloat(s, 64)
}

func toStored(f *FieldDefinition, v any) storedValue {
	var sv storedValue
	switch x := v.(type) {
	case string:
		if f.Type == FieldDate {
			sv.Date = &x
		} else {
			sv.Text = &x
		}
	case float64:
		sv.Number = &x
	case Money:
		sv.Number, sv.Text = &x.Amount, &x.Currency
	case bool:
		sv.Bool = &x
	case []string:
		b, _ := json.Marshal(x)
		js := string(b)
		joined := strings.Join(x, ", ")
		sv.JSON, sv.Text = &js, &joined
	}
	return sv
}

func fromStored(t FieldType, text *string, num *float64, date *string, b *bool, js *string) any {
	switch t {
	case FieldNumber:
		if num != nil {
			return *num
		}
	case FieldMoney:
		if num != nil {
			m := Money{Amount: *num}
			if text != nil {
				m.Currency = *text
			}
			return m
		}
	case FieldDate:
		if date != nil {
			return *date
		}
	case FieldBoolean:
		if b != nil {
			return *b
		}
	case FieldMultiSelect:
		if js != nil {
			var out []string
			if json.Unmarshal([]byte(*js), &out) == nil {
				return out
			}
		}
	default:
		if text != nil {
			return *text
		}
	}
	return nil
}

func writeFieldValue(ctx context.Context, r runner, docID string, f *FieldDefinition, v any) error {
	if v == nil {
		_, err := r.exec(ctx, `DELETE FROM document_field_values WHERE document_id = ? AND field_id = ?`, docID, f.ID)
		return err
	}
	sv := toStored(f, v)
	_, err := r.exec(ctx, `INSERT INTO document_field_values (document_id, field_id, value_text, value_number, value_date, value_bool, value_json)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (document_id, field_id) DO UPDATE SET value_text = EXCLUDED.value_text, value_number = EXCLUDED.value_number,
			value_date = EXCLUDED.value_date, value_bool = EXCLUDED.value_bool, value_json = EXCLUDED.value_json`,
		docID, f.ID, sv.Text, sv.Number, sv.Date, sv.Bool, sv.JSON)
	return mapErr(err)
}

// SetDocumentFields validates and stores values keyed by field ID or key.
// A null value clears the field. Document and person references must exist.
func (s *Store) SetDocumentFields(ctx context.Context, docID string, values map[string]json.RawMessage) error {
	if len(values) == 0 {
		return nil
	}
	return s.tx(ctx, func(r runner) error {
		if err := setDocumentFieldsTx(ctx, r, docID, values); err != nil {
			return err
		}
		_, err := r.exec(ctx, `UPDATE documents SET updated_at = ? WHERE id = ?`, tsFor(r.d, now()), docID)
		return err
	})
}

func setDocumentFieldsTx(ctx context.Context, r runner, docID string, values map[string]json.RawMessage) error {
	for idOrKey, raw := range values {
		q, qargs := taxQuery(ctx, fieldSelect, taxField, "f", "f.id = ? OR lower(f.key) = lower(?)", idOrKey, idOrKey)
		f, err := scanField(r.queryRow(ctx, q, qargs...))
		if err == ErrNotFound {
			return fmt.Errorf("%w: unknown field %q", ErrInvalidRef, idOrKey)
		}
		if err != nil {
			return err
		}
		v, err := NormalizeFieldValue(f, raw)
		if err != nil {
			return err
		}
		if ref, ok := v.(string); ok && (f.Type == FieldDocument || f.Type == FieldPerson) {
			table := "documents"
			if f.Type == FieldPerson {
				table = "people"
			}
			var n int
			if err := r.queryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE id = ?`, ref).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%w: field %q references an unknown %s", ErrInvalidRef, f.Name, strings.TrimSuffix(table, "s"))
			}
		}
		if err := writeFieldValue(ctx, r, docID, f, v); err != nil {
			return err
		}
	}
	return nil
}

// SetDocumentFieldValue stores one value (any Go value that marshals to the
// field's JSON form). Intended for automations and imports.
func (s *Store) SetDocumentFieldValue(ctx context.Context, docID, fieldIDOrKey string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.SetDocumentFields(ctx, docID, map[string]json.RawMessage{fieldIDOrKey: raw})
}

// GetDocumentFieldValues returns a document's custom field values keyed by
// field key (e.g. "due_date"). Values are string, float64, bool, []string or
// Money (see FieldDefinition.Type). It is the lookup used by automations and
// message templates.
func (s *Store) GetDocumentFieldValues(ctx context.Context, docID string) (map[string]any, error) {
	return s.documentFieldValues(ctx, docID, true)
}

// GetDocumentFieldValuesByID is like GetDocumentFieldValues but keyed by
// field ID.
func (s *Store) GetDocumentFieldValuesByID(ctx context.Context, docID string) (map[string]any, error) {
	return s.documentFieldValues(ctx, docID, false)
}

func (s *Store) documentFieldValues(ctx context.Context, docID string, byKey bool) (map[string]any, error) {
	rows, err := s.r.query(ctx, `SELECT f.id, f.key, f.type, v.value_text, v.value_number, v.value_date, v.value_bool, v.value_json
		FROM document_field_values v JOIN field_definitions f ON f.id = v.field_id WHERE v.document_id = ?`, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var (
			id, key, typ   string
			text, date, js *string
			num            *float64
			b              *bool
		)
		if err := rows.Scan(&id, &key, &typ, &text, &num, &date, &b, &js); err != nil {
			return nil, err
		}
		if v := fromStored(FieldType(typ), text, num, date, b, js); v != nil {
			if byKey {
				out[key] = v
			} else {
				out[id] = v
			}
		}
	}
	return out, rows.Err()
}

// --- filtering and sorting by fields ---

// FieldFilter is one condition on a custom field.
//
// Ops: eq, ne, gt, gte, lt, lte, contains, within (date within the next N
// days; negative N means the past N days), empty, set. Date values accept
// YYYY-MM-DD or relative forms: today, +30d, -2w, +1m, +1y.
type FieldFilter struct {
	Field string // ID or key
	Op    string
	Value string
}

// ValidFieldOps lists accepted FieldFilter ops.
var ValidFieldOps = map[string]bool{"eq": true, "ne": true, "gt": true, "gte": true, "lt": true, "lte": true,
	"contains": true, "within": true, "empty": true, "set": true}

var relDateRe = regexp.MustCompile(`^([+-]?\d{1,5})([dwmy])$`)

// ResolveDate turns "today", "+30d", "-1m" etc. into YYYY-MM-DD relative to
// today (UTC). Absolute dates pass through.
func ResolveDate(v string, today time.Time) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "today", "now":
		return today.Format("2006-01-02"), true
	case "tomorrow":
		return today.AddDate(0, 0, 1).Format("2006-01-02"), true
	case "yesterday":
		return today.AddDate(0, 0, -1).Format("2006-01-02"), true
	}
	if m := relDateRe.FindStringSubmatch(v); m != nil {
		n, _ := strconv.Atoi(m[1])
		t := today
		switch m[2] {
		case "d":
			t = t.AddDate(0, 0, n)
		case "w":
			t = t.AddDate(0, 0, 7*n)
		case "m":
			t = t.AddDate(0, n, 0)
		case "y":
			t = t.AddDate(n, 0, 0)
		}
		return t.Format("2006-01-02"), true
	}
	if len(v) >= 10 {
		if _, err := time.Parse("2006-01-02", v[:10]); err == nil {
			return v[:10], true
		}
	}
	return "", false
}

// today is overridable in tests.
var today = func() time.Time { return time.Now().UTC() }

func (s *Store) fieldIndex(ctx context.Context) (map[string]*FieldDefinition, error) {
	defs, err := s.ListFieldDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	idx := make(map[string]*FieldDefinition, 2*len(defs))
	for _, f := range defs {
		idx[f.ID] = f
		idx[strings.ToLower(f.Key)] = f
	}
	return idx, nil
}

func lookupField(idx map[string]*FieldDefinition, idOrKey string) *FieldDefinition {
	if f := idx[idOrKey]; f != nil {
		return f
	}
	return idx[strings.ToLower(idOrKey)]
}

// fieldCond returns an SQL condition (on alias d) for one filter.
func (s *Store) fieldCond(f *FieldDefinition, ff FieldFilter) (string, []any, error) {
	bad := func(msg string) (string, []any, error) {
		return "", nil, fmt.Errorf("%w: field %q: %s", ErrInvalidInput, f.Key, msg)
	}
	exists := func(cond string, args ...any) (string, []any, error) {
		return `EXISTS (SELECT 1 FROM document_field_values fv WHERE fv.document_id = d.id AND fv.field_id = ? AND ` + cond + `)`,
			append([]any{f.ID}, args...), nil
	}
	op := ff.Op
	if op == "" {
		op = "eq"
	}
	if !ValidFieldOps[op] {
		return bad("unknown operator " + op)
	}
	switch op {
	case "set":
		return exists("1 = 1")
	case "empty":
		c, a, _ := exists("1 = 1")
		return "NOT " + c, a, nil
	}
	sqlOp := map[string]string{"eq": "=", "ne": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[op]
	switch f.Type {
	case FieldNumber, FieldMoney:
		if op == "contains" || op == "within" {
			return bad("unsupported operator for numbers")
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(ff.Value), 64)
		if err != nil {
			return bad("expected a number")
		}
		return exists("fv.value_number "+sqlOp+" ?", n)
	case FieldDate:
		if op == "within" {
			n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(ff.Value, "d")))
			if err != nil {
				return bad("within expects a number of days")
			}
			a, b := today(), today().AddDate(0, 0, n)
			if n < 0 {
				a, b = b, a
			}
			return exists("fv.value_date >= ? AND fv.value_date <= ?", a.Format("2006-01-02"), b.Format("2006-01-02"))
		}
		if op == "contains" {
			return bad("unsupported operator for dates")
		}
		d, ok := ResolveDate(ff.Value, today())
		if !ok {
			return bad("expected a date like 2026-12-31 or +30d")
		}
		return exists("fv.value_date "+sqlOp+" ?", d)
	case FieldBoolean:
		v := strings.ToLower(strings.TrimSpace(ff.Value))
		truthy := v == "true" || v == "1" || v == "yes"
		if op != "eq" && op != "ne" {
			return bad("unsupported operator for yes/no fields")
		}
		if op == "ne" {
			truthy = !truthy
		}
		c, a, _ := exists("fv.value_bool = TRUE")
		if truthy {
			return c, a, nil
		}
		return "NOT " + c, a, nil
	case FieldMultiSelect:
		switch op {
		case "eq", "contains":
			return exists("fv.value_json LIKE ?", "%"+jsonLikeEscape(ff.Value)+"%")
		case "ne":
			c, a, _ := exists("fv.value_json LIKE ?", "%"+jsonLikeEscape(ff.Value)+"%")
			return "NOT " + c, a, nil
		}
		return bad("unsupported operator for multi-select")
	default:
		v := strings.TrimSpace(ff.Value)
		switch op {
		case "contains":
			return exists("lower(fv.value_text) LIKE ?", "%"+strings.ToLower(likeEscape(v))+"%")
		case "within":
			return bad("unsupported operator for text")
		case "ne":
			c, a, _ := exists("lower(fv.value_text) = lower(?)", v)
			return "NOT " + c, a, nil
		case "eq":
			return exists("lower(fv.value_text) = lower(?)", v)
		}
		return exists("fv.value_text "+sqlOp+" ?", v)
	}
}

func likeEscape(s string) string {
	return strings.NewReplacer("%", "", "_", "").Replace(s)
}

func jsonLikeEscape(s string) string {
	b, _ := json.Marshal(strings.TrimSpace(s))
	return likeEscape(string(b))
}

// IsFieldSort reports whether a sort value targets a custom field.
func IsFieldSort(sort string) bool {
	return strings.HasPrefix(strings.TrimPrefix(sort, "-"), "field.")
}

func (s *Store) fieldSortExpr(ctx context.Context, sort string) (string, error) {
	key := strings.TrimPrefix(sort, "field.")
	idx, err := s.fieldIndex(ctx)
	if err != nil {
		return "", err
	}
	f := lookupField(idx, key)
	if f == nil || !safeIDRe.MatchString(f.ID) {
		return "", fmt.Errorf("%w: unknown sort field %q", ErrInvalidInput, key)
	}
	sub := func(expr string) string {
		return `(SELECT ` + expr + ` FROM document_field_values fv WHERE fv.document_id = d.id AND fv.field_id = '` + f.ID + `')`
	}
	switch f.Type {
	case FieldNumber, FieldMoney:
		return "COALESCE(" + sub("fv.value_number") + ", -1e15)", nil
	case FieldDate:
		return "COALESCE(" + sub("fv.value_date") + ", '')", nil
	case FieldBoolean:
		return "COALESCE(" + sub("CASE WHEN fv.value_bool THEN 1 ELSE 0 END") + ", 0)", nil
	}
	return "COALESCE(" + sub("lower(fv.value_text)") + ", '')", nil
}
