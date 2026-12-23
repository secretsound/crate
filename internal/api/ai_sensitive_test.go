package api

import (
	"context"
	"testing"

	"github.com/crate-docs/crate/internal/access"
	"github.com/crate-docs/crate/internal/store"
)

func TestSensitiveAIDocumentSwitch(t *testing.T) {
	e := newTestEnv(t, "sqlite")
	e.do("POST", "/setup", map[string]string{"username": "ada", "password": "supersecret", "displayName": "Ada"}, 201, nil)

	upload := func(word, sensitivity string) string {
		t.Helper()
		var res struct {
			Items []store.Document `json:"items"`
		}
		e.do("POST", "/documents", newUpload(map[string][]byte{word + ".pdf": testPDF(word + " secret-phrase")}, map[string]string{
			"title": word, "sensitivity": sensitivity,
		}), 201, &res)
		if len(res.Items) == 0 {
			t.Fatalf("upload %s returned no document", word)
		}
		return res.Items[0].ID
	}

	sensID := upload("clinic", "sensitive")
	otherID := upload("lab", "sensitive")
	secretID := upload("vault", "secret")
	normalID := upload("invoice", "normal")

	var doc store.Document
	e.do("GET", "/documents/"+sensID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("sensitive document should stay excluded by default")
	}
	e.do("GET", "/documents/"+secretID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("secret document should stay excluded by default")
	}
	e.do("GET", "/documents/"+normalID, nil, 200, &doc)
	if doc.ExcludeFromAI {
		t.Fatal("normal document should start included")
	}

	user, err := e.store.GetUserByUsername(context.Background(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Exec(context.Background(), `UPDATE users SET ai_include_sensitive = ? WHERE id = ?`, true, user.ID); err != nil {
		t.Fatal(err)
	}
	e.do("GET", "/documents/"+sensID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("a leftover personal include flag must not include a sensitive document")
	}

	e.do("PATCH", "/documents/"+sensID, map[string]any{"excludeFromAi": false}, 200, &doc)
	if doc.ExcludeFromAI {
		t.Fatal("turning Exclude from AI off should include the sensitive document")
	}
	e.do("GET", "/documents/"+sensID, nil, 200, &doc)
	if doc.ExcludeFromAI {
		t.Fatal("include did not survive reload")
	}
	e.do("GET", "/documents/"+otherID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("including one sensitive document must not include another")
	}

	e.do("PATCH", "/documents/"+sensID, map[string]any{"excludeFromAi": true}, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("turning Exclude from AI on should exclude the document")
	}
	e.do("GET", "/documents/"+sensID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("exclude did not survive reload")
	}

	e.do("PATCH", "/documents/"+sensID, map[string]any{"excludeFromAi": false}, 200, &doc)
	var bulk struct {
		Updated int `json:"updated"`
	}
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{sensID, otherID, secretID}, "action": "setExcludeFromAi", "excludeFromAi": false}, 200, &bulk)
	if bulk.Updated != 3 {
		t.Fatalf("bulk include updated %d, want 3", bulk.Updated)
	}
	for _, id := range []string{sensID, otherID, secretID} {
		e.do("GET", "/documents/"+id, nil, 200, &doc)
		if doc.ExcludeFromAI {
			t.Fatalf("bulk include left %s excluded", id)
		}
	}
	e.do("POST", "/documents/bulk", map[string]any{"ids": []string{otherID, secretID}, "action": "setExcludeFromAi", "excludeFromAi": true}, 200, &bulk)
	e.do("GET", "/documents/"+otherID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("bulk exclude did not exclude the sensitive document")
	}
	e.do("GET", "/documents/"+secretID, nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("bulk exclude did not exclude the secret document")
	}
	e.do("GET", "/documents/"+sensID, nil, 200, &doc)
	if doc.ExcludeFromAI {
		t.Fatal("bulk exclude of other documents changed the included document")
	}

	if err := e.store.ReplaceChunks(context.Background(), sensID, []store.ChunkRow{{
		DocumentID: sensID, Content: "clinic secret-phrase", Embedding: []byte{0, 0, 0, 0}, Dims: 1, Model: "test",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := e.store.ReplaceChunks(context.Background(), otherID, []store.ChunkRow{{
		DocumentID: otherID, Content: "lab secret-phrase", Embedding: []byte{0, 0, 0, 0}, Dims: 1, Model: "test",
	}}); err != nil {
		t.Fatal(err)
	}
	v, err := e.store.LoadViewer(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	askCtx := access.WithViewer(context.Background(), v)
	chunks, err := e.store.AskChunks(askCtx)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range chunks {
		seen[c.DocumentID] = true
	}
	if !seen[sensID] {
		t.Fatal("Ask retrieval missed the included sensitive document")
	}
	if seen[otherID] {
		t.Fatal("Ask retrieval included a sensitive document that is still excluded")
	}

	f := newAccessFixture(t, "sqlite")
	f.adult.do("GET", "/documents/"+f.docs["sensitive"], nil, 200, &doc)
	if !doc.ExcludeFromAI {
		t.Fatal("adult sensitive document should start excluded")
	}
	f.teen.do("GET", "/documents/"+f.docs["sensitive"], nil, 404, nil)
	f.guest.do("GET", "/documents/"+f.docs["sensitive"], nil, 404, nil)
	f.teen.do("PATCH", "/documents/"+f.docs["sensitive"], map[string]any{"excludeFromAi": false}, 404, nil)
	f.adult.do("PATCH", "/documents/"+f.docs["sensitive"], map[string]any{"excludeFromAi": false}, 200, &doc)
	if doc.ExcludeFromAI {
		t.Fatal("document exclude switch did not include the sensitive document")
	}
	other := newActor(t, f.e, "blair", "adult")
	other.do("GET", "/documents/"+f.docs["sensitive"], nil, 200, &doc)
	if doc.ExcludeFromAI {
		t.Fatal("the document include choice should apply for another adult who can open it")
	}
	f.teen.do("GET", "/documents/"+f.docs["sensitive"], nil, 404, nil)
}
