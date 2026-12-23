package ai

import (
	"fmt"
	"strings"
)

// Excerpt is a retrieved chunk the model is allowed to use.
type Excerpt struct {
	DocumentID string
	Title      string
	Page       *int
	Text       string
}

// Citation is returned with a chat answer.
type Citation struct {
	DocumentID string `json:"documentId"`
	Page       *int   `json:"page"`
	Snippet    string `json:"snippet"`
	Title      string `json:"title"`
}

const chatSystem = `You answer questions about the user's document archive.
Use only the retrieved excerpts below. If they do not contain the answer, say you cannot tell from the archive.
Do not use outside knowledge and do not invent document details.
Cite excerpts by their numbers, like [1].`

// BuildChatPrompt assembles a model call whose only document text is the
// retrieved excerpts. History is prior questions and answers, not extra files.
func BuildChatPrompt(question string, history []Message, excerpts []Excerpt) Completion {
	var b strings.Builder
	b.WriteString(chatSystem)
	b.WriteString("\n\nExcerpts:\n")
	if len(excerpts) == 0 {
		b.WriteString("(none)\n")
	}
	for i, ex := range excerpts {
		page := "unknown"
		if ex.Page != nil && *ex.Page > 0 {
			page = fmt.Sprintf("%d", *ex.Page)
		}
		fmt.Fprintf(&b, "[%d] title: %s | page: %s | document: %s\n%s\n\n", i+1, oneLine(ex.Title), page, ex.DocumentID, clip(ex.Text, 1500))
	}
	msgs := make([]Message, 0, len(history)+1)
	for _, m := range history {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		msgs = append(msgs, Message{Role: m.Role, Content: m.Content})
	}
	msgs = append(msgs, Message{Role: "user", Content: question})
	return Completion{System: b.String(), Messages: msgs, MaxTokens: 1024}
}

func citationsOf(excerpts []Excerpt) []Citation {
	out := make([]Citation, 0, len(excerpts))
	for _, ex := range excerpts {
		out = append(out, Citation{
			DocumentID: ex.DocumentID,
			Page:       ex.Page,
			Snippet:    clip(oneLine(ex.Text), 400),
			Title:      ex.Title,
		})
	}
	return out
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

const suggestSystem = `You extract metadata from one document. Reply with a single JSON object and no markdown.
Use only the document text. Do not invent facts that are not supported by the text.
Use null when a value is unknown. Dates must be YYYY-MM-DD.
Prefer an existing sender, kind, or tag name when it matches.
Custom field values must match the field type: text is a string, number is a number, date is YYYY-MM-DD, boolean is true or false, money is {"amount": number, "currency": "USD"}.
Escape any double quote inside a string as \". Never write a thousands separator inside a JSON number.`

// BuildSuggestPrompt asks for title, date, correspondent, tags, type, and fields.
func BuildSuggestPrompt(filename, text string, senders, kinds, tags []string, fields []string, extra ...string) Completion {
	var b strings.Builder
	fmt.Fprintf(&b, "Filename: %s\n", filename)
	if len(senders) > 0 {
		fmt.Fprintf(&b, "Existing senders: %s\n", strings.Join(senders, ", "))
	}
	if len(kinds) > 0 {
		fmt.Fprintf(&b, "Existing kinds: %s\n", strings.Join(kinds, ", "))
	}
	if len(tags) > 0 {
		fmt.Fprintf(&b, "Existing tags: %s\n", strings.Join(tags, ", "))
	}
	if len(fields) > 0 {
		fmt.Fprintf(&b, "Custom fields: %s\n", strings.Join(fields, "; "))
	}
	for _, e := range extra {
		if e = strings.TrimSpace(e); e != "" {
			fmt.Fprintf(&b, "Kind guidance: %s\n", e)
		}
	}
	b.WriteString("\nJSON shape:\n")
	b.WriteString(`{"title": string|null, "documentDate": "YYYY-MM-DD"|null, "correspondent": string|null, "documentType": string|null, "tags": [string], "fields": {fieldKey: value}}`)
	b.WriteString("\n\nDocument text:\n")
	b.WriteString(clip(text, 12000))
	return Completion{System: suggestSystem, Messages: []Message{{Role: "user", Content: b.String()}}, JSON: true, MaxTokens: 1024}
}
