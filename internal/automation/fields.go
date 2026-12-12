package automation

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/crate-docs/crate/internal/store"
)

// FieldProvider gives conditions, templates and date.reached access to
// custom field values.
type FieldProvider interface {
	// FieldValues returns a document's custom field values by key, formatted
	// as text (dates as YYYY-MM-DD).
	FieldValues(ctx context.Context, documentID string) (map[string]string, error)
	// DocumentsWithDate returns live documents whose date field key lies in
	// [from, to] (YYYY-MM-DD, inclusive).
	DocumentsWithDate(ctx context.Context, key, from, to string) ([]DatedDocument, error)
	// Fields lists the available custom fields.
	Fields(ctx context.Context) ([]FieldInfo, error)
}

// DatedDocument is a document and one of its dates.
type DatedDocument struct {
	DocumentID string
	Date       string
}

// FieldInfo describes a custom field for the rule builder.
type FieldInfo struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// StoreFields reads custom fields from the store's field tables.
type StoreFields struct{ St *store.Store }

func (f StoreFields) FieldValues(ctx context.Context, documentID string) (map[string]string, error) {
	raw, err := f.St.GetDocumentFieldValues(ctx, documentID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k] = formatFieldValue(v)
	}
	return out, nil
}

func formatFieldValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []string:
		return strings.Join(x, ", ")
	case store.Money:
		return strings.TrimSpace(strconv.FormatFloat(x.Amount, 'f', 2, 64) + " " + x.Currency)
	case *store.Money:
		return formatFieldValue(*x)
	}
	return fmt.Sprint(v)
}

func (f StoreFields) DocumentsWithDate(ctx context.Context, key, from, to string) ([]DatedDocument, error) {
	rows, err := f.St.Query(ctx, `SELECT v.document_id, v.value_date FROM document_field_values v
		JOIN field_definitions fd ON fd.id = v.field_id JOIN documents d ON d.id = v.document_id
		WHERE fd.key = ? AND v.value_date >= ? AND v.value_date <= ? AND d.deleted_at IS NULL`, key, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DatedDocument
	for rows.Next() {
		var d DatedDocument
		if err := rows.Scan(&d.DocumentID, &d.Date); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (f StoreFields) Fields(ctx context.Context) ([]FieldInfo, error) {
	defs, err := f.St.ListFieldDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]FieldInfo, 0, len(defs))
	for _, d := range defs {
		out = append(out, FieldInfo{Key: d.Key, Name: d.Name, Type: string(d.Type)})
	}
	return out, nil
}
