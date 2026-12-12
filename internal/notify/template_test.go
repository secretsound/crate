package notify

import (
	"strings"
	"testing"
	"time"
)

func sampleData() TemplateData {
	return TemplateData{
		HasDocument: true,
		Document: DocView{
			ID: "d1", Title: `June "special"`, Filename: "june.pdf", Correspondent: "Comcast",
			Tags: []string{"Bills", "Tax"}, Link: "https://crate.example/documents/d1",
			DocumentDate: "2026-06-01", Source: "email",
		},
		Documents:    []DocView{{Title: "One", Link: "https://crate.example/documents/a"}, {Title: "Two"}},
		Count:        2,
		Rule:         RuleView{ID: "r1", Name: "Bills"},
		Event:        "document.added",
		Error:        "ocr failed",
		Today:        "2026-06-15",
		Now:          time.Date(2026, 6, 15, 8, 0, 0, 0, time.UTC),
		ReminderDate: "2026-07-01",
		DaysLeft:     16,
		Fields:       map[string]string{"due_date": "2026-07-01"},
	}
}

func TestRenderFriendly(t *testing.T) {
	data := sampleData()
	got, err := Render("{{document.title}} from {{document.correspondent}} due {{field.due_date}} ({{reminder.daysLeft}} days)", data)
	if err != nil {
		t.Fatal(err)
	}
	want := `June "special" from Comcast due 2026-07-01 (16 days)`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	list, err := Render("{{count}} new\n{{documents}}", data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, "- One (https://crate.example/documents/a)") || !strings.Contains(list, "- Two") {
		t.Fatalf("document list: %q", list)
	}
	if _, err := Render("Hello {{not.a.variable}}", data); err == nil {
		t.Fatal("expected unknown variable")
	}
	plain, err := Render("no templates here", data)
	if err != nil || plain != "no templates here" {
		t.Fatalf("plain = %q, %v", plain, err)
	}
}

func TestRenderJSONEscape(t *testing.T) {
	got, err := RenderJSON(`{"title":"{{document.title}}","link":"{{link}}"}`, sampleData())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"title":"June \"special\"","link":"https://crate.example/documents/d1"}`
	if got != want {
		t.Fatalf("got %s", got)
	}
}

func TestValidateTemplate(t *testing.T) {
	if err := Validate("{{document.title}}"); err != nil {
		t.Fatal(err)
	}
	if err := Validate("{{if .HasDocument}}yes{{end}}"); err != nil {
		t.Fatal(err)
	}
	if err := Validate("{{document.nope}}"); err == nil {
		t.Fatal("expected invalid")
	}
}
