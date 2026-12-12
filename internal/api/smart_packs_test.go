package api

import (
	"testing"
)

func TestStarterPacksAPI(t *testing.T) {
	for _, kind := range smartKinds() {
		t.Run(kind, func(t *testing.T) {
			e := newTestEnv(t, kind)
			e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, nil)
			starterPacksAPI(t, e)
		})
	}
}

func starterPacksAPI(t *testing.T, e *testEnv) {
	var list struct {
		Items []struct {
			ID, Name, Country string
		} `json:"items"`
		Applied []string `json:"applied"`
	}
	e.do("GET", "/starter-packs", nil, 200, &list)
	if len(list.Items) != 3 || list.Items[0].ID != "us" || len(list.Applied) != 0 {
		t.Fatalf("list = %+v", list)
	}

	type item struct {
		Name   string `json:"name"`
		Exists bool   `json:"exists"`
	}
	var pv struct {
		Kinds    []item `json:"kinds"`
		New      int    `json:"new"`
		Existing int    `json:"existing"`
	}
	e.do("GET", "/starter-packs/de/preview", nil, 200, &pv)
	if pv.Existing != 0 || pv.New == 0 || len(pv.Kinds) == 0 {
		t.Fatalf("preview = %+v", pv)
	}
	e.do("GET", "/starter-packs/xx/preview", nil, 404, nil)

	// Previewing creates nothing.
	var kinds struct {
		Items []struct{ Name string } `json:"items"`
	}
	e.do("GET", "/document-types", nil, 200, &kinds)
	if len(kinds.Items) != 0 {
		t.Fatalf("preview created kinds: %v", kinds.Items)
	}

	var res struct {
		Results map[string]struct{ Created, Updated int } `json:"results"`
	}
	e.do("POST", "/starter-packs/de/apply", nil, 200, &res)
	if res.Results["kinds"].Created != len(pv.Kinds) {
		t.Fatalf("results = %+v", res)
	}
	e.do("GET", "/document-types", nil, 200, &kinds)
	if len(kinds.Items) != len(pv.Kinds) {
		t.Fatalf("kinds = %d", len(kinds.Items))
	}
	e.do("GET", "/starter-packs", nil, 200, &list)
	if len(list.Applied) != 1 || list.Applied[0] != "de" {
		t.Fatalf("applied = %v", list.Applied)
	}
	e.do("GET", "/starter-packs/de/preview", nil, 200, &pv)
	if pv.New != 0 || pv.Existing == 0 {
		t.Fatalf("after apply: %+v", pv)
	}
}
