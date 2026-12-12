package automation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

func rawJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func strPtr(s string) *string { return &s }

func sampleDoc() *store.Document {
	date := "2026-06-01"
	return &store.Document{
		ID: "doc1", Title: "June statement", OriginalFilename: "statement-june.pdf",
		MimeType: "application/pdf", Size: 4096, Source: "email",
		FolderID: strPtr("fld_child"), CorrespondentID: strPtr("cor_comcast"),
		DocumentTypeID: strPtr("dt_invoice"), TagIDs: []string{"tag_bills", "tag_tax"},
		DocumentDate: &date,
	}
}

func sampleSubject(doc *store.Document) *Subject {
	if doc == nil {
		doc = sampleDoc()
	}
	return &Subject{
		Doc: doc, Source: doc.Source, Now: time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC),
		content: func() (string, error) { return "Amount due: $42.00\nAccount ABC-99", nil },
		fields: func() (map[string]string, error) {
			return map[string]string{"expiry_date": "2026-07-01", "amount": "42.5", "policy": "ABC-99"}, nil
		},
		folderIDPth: func() (string, error) { return "/fld_root/fld_child/", nil },
	}
}

func cond(field, op string, value any) Node {
	n := Node{Field: field, Operator: op}
	if value != nil {
		n.Value = rawJSON(value)
	}
	return n
}

func mustEval(t *testing.T, n Node, s *Subject) bool {
	t.Helper()
	ok, trace, err := Evaluate(context.Background(), n, s)
	if err != nil {
		t.Fatalf("evaluate: %v (trace %+v)", err, trace)
	}
	return ok
}

func TestEvaluateConditions(t *testing.T) {
	s := sampleSubject(nil)
	cases := []struct {
		name string
		node Node
		want bool
	}{
		{"empty matches", Node{}, true},
		{"source is", cond(FieldSource, "is", []string{"email"}), true},
		{"source is not", cond(FieldSource, "is", []string{"upload"}), false},
		{"folder is", cond(FieldFolder, "is", "fld_child"), true},
		{"folder within parent", cond(FieldFolder, "within", "fld_root"), true},
		{"folder not within other", cond(FieldFolder, "notWithin", "fld_other"), true},
		{"folder isEmpty", cond(FieldFolder, "isEmpty", nil), false},
		{"tags any", cond(FieldTags, "any", []string{"tag_tax", "tag_other"}), true},
		{"tags all", cond(FieldTags, "all", []string{"tag_bills", "tag_tax"}), true},
		{"tags all missing", cond(FieldTags, "all", []string{"tag_bills", "tag_missing"}), false},
		{"tags none", cond(FieldTags, "none", []string{"tag_other"}), true},
		{"correspondent is", cond(FieldCorrespondent, "is", []string{"cor_comcast"}), true},
		{"correspondent isNot", cond(FieldCorrespondent, "isNot", []string{"cor_comcast"}), false},
		{"type is", cond(FieldDocumentType, "is", []string{"dt_invoice"}), true},
		{"filename contains", cond(FieldFilename, "contains", "statement"), true},
		{"title equals", cond(FieldTitle, "equals", "june statement"), true},
		{"content regex", cond(FieldContent, "matches", `ABC-\d+`), true},
		{"content regex miss", cond(FieldContent, "matches", `XYZ-\d+`), false},
		{"mime is", cond(FieldMimeType, "is", []string{"application/pdf"}), true},
		{"mime startsWith", cond(FieldMimeType, "startsWith", "application/"), true},
		{"size gt", cond(FieldSize, "gt", 1000), true},
		{"size lt", cond(FieldSize, "lt", 1000), false},
		{"custom equals", Node{Field: FieldCustom, Operator: "equals", Key: "policy", Value: rawJSON("abc-99")}, true},
		{"custom gt", Node{Field: FieldCustom, Operator: "gt", Key: "amount", Value: rawJSON(40)}, true},
		{"custom withinNext", Node{Field: FieldCustom, Operator: "withinNext", Key: "expiry_date", Value: rawJSON("30d")}, true},
		{"custom isSet missing", Node{Field: FieldCustom, Operator: "isSet", Key: "missing"}, false},
		{"date before", cond(FieldDocumentDate, "before", "2026-07-01"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustEval(t, tc.node, s); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEvaluateAndOr(t *testing.T) {
	s := sampleSubject(nil)
	and := Node{Op: "and", Items: []Node{
		cond(FieldSource, "is", []string{"email"}),
		cond(FieldTags, "any", []string{"tag_bills"}),
		cond(FieldSize, "gt", 1000),
	}}
	if !mustEval(t, and, s) {
		t.Fatal("AND of matching conditions should match")
	}
	and.Items = append(and.Items, cond(FieldSource, "is", []string{"upload"}))
	if mustEval(t, and, s) {
		t.Fatal("AND should fail when one condition fails")
	}

	or := Node{Op: "or", Items: []Node{
		cond(FieldSource, "is", []string{"upload"}),
		cond(FieldFilename, "contains", "statement"),
	}}
	if !mustEval(t, or, s) {
		t.Fatal("OR should match when one condition matches")
	}
	nested := Node{Op: "and", Items: []Node{
		cond(FieldMimeType, "startsWith", "application/"),
		or,
	}}
	if !mustEval(t, nested, s) {
		t.Fatal("nested group should match")
	}
	if _, _, err := Evaluate(context.Background(), nested, s); err != nil {
		t.Fatal(err)
	}
}

func TestValidateConditions(t *testing.T) {
	if err := ValidateConditions(cond(FieldContent, "matches", "[unterminated")); err == nil {
		t.Fatal("expected invalid regex")
	}
	if err := ValidateConditions(cond(FieldSize, "contains", "nope")); err == nil {
		t.Fatal("expected invalid operator")
	}
	deep := Node{Op: "and"}
	cur := &deep
	for range maxNesting + 1 {
		cur.Items = []Node{{Op: "and"}}
		cur = &cur.Items[0]
	}
	if err := ValidateConditions(deep); err == nil || !strings.Contains(err.Error(), "nested") {
		t.Fatalf("expected nesting error, got %v", err)
	}
}

func TestOffsetAndCron(t *testing.T) {
	days, err := OffsetDays("-30d")
	if err != nil || days != -30 {
		t.Fatalf("offset -30d = %d, %v", days, err)
	}
	days, err = OffsetDays("2w")
	if err != nil || days != 14 {
		t.Fatalf("offset 2w = %d, %v", days, err)
	}
	if _, err := OffsetDays("soon"); err == nil {
		t.Fatal("expected bad offset")
	}
	if _, err := ParseCron("0 8 * * 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseCron("@daily"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseCron("not a cron"); err == nil {
		t.Fatal("expected bad cron")
	}
}
