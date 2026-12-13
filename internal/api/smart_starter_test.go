package api

import (
	"strings"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestStarterSetSetupAndApply(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind+"/off", func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]any{
				"username": "admin", "password": "supersecret", "starterSet": false,
			}, 201, nil)
			if n := countNamed(t, e, "/document-types"); n != 0 {
				t.Fatalf("kinds %d, want 0", n)
			}
			if n := countNamed(t, e, "/tags"); n != 0 {
				t.Fatalf("tags %d, want 0", n)
			}
		})
		t.Run(kind+"/on", func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]any{
				"username": "admin", "password": "supersecret", "starterSet": true,
			}, 201, nil)
			if n := countNamed(t, e, "/document-types"); n != 18 {
				t.Fatalf("kinds %d, want 18", n)
			}
			if n := countNamed(t, e, "/tags"); n != 13 {
				t.Fatalf("tags %d, want 13", n)
			}
			var again struct {
				Added int `json:"added"`
			}
			e.do("POST", "/starter-set", map[string]any{}, 200, &again)
			if again.Added != 0 {
				t.Fatalf("second apply added %d", again.Added)
			}
		})
		t.Run(kind+"/keeps-edits", func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			var kindRow store.NamedEntity
			e.do("POST", "/document-types", map[string]string{"name": "id document"}, 201, &kindRow)
			var tag store.Tag
			e.do("POST", "/tags", map[string]string{"name": "Important", "color": "#111111"}, 201, &tag)
			e.do("PUT", "/retention/policies/"+kindRow.ID, map[string]any{
				"keepYears": 9, "paperDefault": "keep_original", "note": "mine",
			}, 200, nil)
			var rep struct {
				Added      int `json:"added"`
				KindsAdded int `json:"kindsAdded"`
				TagsAdded  int `json:"tagsAdded"`
			}
			e.do("POST", "/starter-set", map[string]any{}, 200, &rep)
			if rep.KindsAdded != 17 || rep.TagsAdded != 12 || rep.Added != 29 {
				t.Fatalf("report %+v", rep)
			}
			var kinds struct {
				Items []store.NamedEntity `json:"items"`
			}
			e.do("GET", "/document-types", nil, 200, &kinds)
			var idDoc, medical *store.NamedEntity
			seen := map[string]int{}
			for i := range kinds.Items {
				k := &kinds.Items[i]
				seen[strings.ToLower(k.Name)]++
				switch strings.ToLower(k.Name) {
				case "id document":
					idDoc = k
				case "medical record":
					medical = k
				}
			}
			for name, n := range seen {
				if n != 1 {
					t.Fatalf("kind %q appears %d times", name, n)
				}
			}
			if idDoc == nil || idDoc.DefaultSensitivity != "" && idDoc.DefaultSensitivity != "normal" {
				t.Fatalf("customized id document %+v", idDoc)
			}
			if medical == nil || medical.DefaultSensitivity != "sensitive" {
				t.Fatalf("medical %+v", medical)
			}
			var policies struct {
				Items []store.RetentionPolicy `json:"items"`
			}
			e.do("GET", "/retention/policies", nil, 200, &policies)
			var idPaper *store.RetentionPolicy
			for i := range policies.Items {
				if policies.Items[i].DocumentTypeID == kindRow.ID {
					idPaper = &policies.Items[i]
				}
			}
			if idPaper == nil || idPaper.KeepYears != 9 || idPaper.Note != "mine" || idPaper.PaperDefault != "keep_original" {
				t.Fatalf("policy overwritten: %+v", idPaper)
			}
			var tags struct {
				Items []store.Tag `json:"items"`
			}
			e.do("GET", "/tags", nil, 200, &tags)
			for _, tg := range tags.Items {
				if strings.EqualFold(tg.Name, "Important") && !strings.EqualFold(tg.Color, "#111111") {
					t.Fatalf("tag recolored to %s", tg.Color)
				}
			}
		})
	}
}

func countNamed(t *testing.T, e *testEnv, path string) int {
	t.Helper()
	var list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	e.do("GET", path, nil, 200, &list)
	return len(list.Items)
}
