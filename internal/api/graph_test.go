package api

import (
	"context"
	"testing"

	"github.com/crate-docs/crate/internal/store"
)

func TestGraphAndSimilar(t *testing.T) {
	e := newTestEnv(t, "sqlite")
	var admin store.User
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, &admin)

	ctx := context.Background()
	mk := func(title, key string) *store.Document {
		t.Helper()
		d := &store.Document{
			Title: title, OriginalFilename: title + ".pdf", MimeType: "application/pdf",
			Checksum: key, Status: store.StatusReady, OriginalKey: key,
		}
		if err := e.store.CreateDocument(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := mk("Alpha", "ga")
	b := mk("Beta", "gb")
	if err := e.store.ReplaceNeighbors(ctx, a.ID, []store.NeighborEdge{{OtherID: b.ID, Score: 0.9, Reason: "embedding"}}); err != nil {
		t.Fatal(err)
	}

	var sim struct {
		Items []store.SimilarDocument `json:"items"`
	}
	e.do("GET", "/documents/"+a.ID+"/similar", nil, 200, &sim)
	if len(sim.Items) != 1 || sim.Items[0].ID != b.ID || sim.Items[0].Score != 0.9 || sim.Items[0].Reason != "embedding" {
		t.Fatalf("similar %#v", sim.Items)
	}
	e.do("GET", "/documents/missing/similar", nil, 404, nil)

	var g store.Graph
	e.do("GET", "/graph?documentId="+a.ID, nil, 200, &g)
	if len(g.Nodes) != 2 || len(g.Edges) != 1 {
		t.Fatalf("graph %+v", g)
	}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n.ID] = true
		if n.Title == "" {
			t.Fatalf("node %+v", n)
		}
	}
	if !ids[a.ID] || !ids[b.ID] {
		t.Fatalf("nodes %+v", g.Nodes)
	}
	edge := g.Edges[0]
	if edge.Score != 0.9 {
		t.Fatalf("edge %+v", edge)
	}
	if !((edge.Source == a.ID && edge.Target == b.ID) || (edge.Source == b.ID && edge.Target == a.ID)) {
		t.Fatalf("edge %+v", edge)
	}
	if edge.Source > edge.Target {
		t.Fatalf("source should sort first: %+v", edge)
	}
	e.do("GET", "/graph?documentId=missing", nil, 404, nil)
}
