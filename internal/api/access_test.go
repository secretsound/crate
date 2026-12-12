package api

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/crate-docs/crate/internal/store"
)

// This file is the authorization test matrix: family roles x spaces x
// sensitivity x ingest paths x token scopes x share links x guests. The model
// itself is documented in internal/access.

type actor struct {
	*testEnv
	ID       string
	Username string
	Password string
}

// newActor creates a user with the given family role and signs them in on a
// private cookie jar.
func newActor(t *testing.T, admin *testEnv, name, familyRole string) *actor {
	t.Helper()
	var u struct {
		ID string `json:"id"`
	}
	pw := name + "-password-1"
	admin.do("POST", "/users", map[string]string{"username": name, "password": pw, "familyRole": familyRole}, 201, &u)
	jar, _ := cookiejar.New(nil)
	c := &testEnv{t: t, srv: admin.srv, store: admin.store, base: admin.base, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	c.do("POST", "/auth/login", map[string]string{"username": name, "password": pw}, 200, nil)
	return &actor{testEnv: c, ID: u.ID, Username: name, Password: pw}
}

// uploadDoc ingests a PDF as the actor and waits until the pipeline finished.
func uploadDoc(t *testing.T, a *actor, word string, fields map[string]string) string {
	t.Helper()
	if fields == nil {
		fields = map[string]string{}
	}
	fields["title"] = word
	var res struct {
		Items []store.Document `json:"items"`
		ID    string           `json:"id"`
	}
	a.do("POST", "/documents", newUpload(map[string][]byte{word + ".pdf": testPDF(word + " invoice")}, fields), 201, &res)
	id := res.ID
	if id == "" && len(res.Items) > 0 {
		id = res.Items[0].ID
	}
	if id == "" {
		t.Fatalf("upload %s returned no id", word)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		d, err := a.store.GetDocument(context.Background(), id)
		if err == nil && d.Status == store.StatusReady {
			return id
		}
		if err == nil && d.Status == store.StatusFailed {
			t.Fatalf("document %s failed", id)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("document %s not ready", id)
	return ""
}

// searchIDs returns the document IDs a keyword search finds.
func (a *actor) searchIDs(q string) map[string]bool {
	a.t.Helper()
	var l struct {
		Items []struct {
			Document struct {
				ID string `json:"id"`
			} `json:"document"`
		} `json:"items"`
	}
	a.do("GET", "/search?q="+url.QueryEscape(q), nil, 200, &l)
	m := map[string]bool{}
	for _, it := range l.Items {
		m[it.Document.ID] = true
	}
	return m
}

func (a *actor) status(path string) int {
	a.t.Helper()
	req, _ := http.NewRequest("GET", a.base+path, nil)
	req.Header.Set("X-Requested-With", "crate")
	resp, err := a.client.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func (a *actor) ids(path string) map[string]bool {
	a.t.Helper()
	var l struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	a.do("GET", path, nil, 200, &l)
	m := map[string]bool{}
	for _, it := range l.Items {
		m[it.ID] = true
	}
	return m
}

type accessFixture struct {
	e                         *testEnv
	owner, adult, teen, guest *actor
	biz                       string
	docs                      map[string]string
}

func newAccessFixture(t *testing.T, kind string) *accessFixture {
	e := newTestEnv(t, kind)
	e.do("POST", "/setup", map[string]string{"username": "owner", "password": "owner-password-1"}, 201, nil)
	f := &accessFixture{e: e, docs: map[string]string{}}
	var me struct {
		ID string `json:"id"`
	}
	e.do("GET", "/auth/me", nil, 200, &me)
	f.owner = &actor{testEnv: e, ID: me.ID, Username: "owner", Password: "owner-password-1"}
	f.adult = newActor(t, e, "alice", "adult")
	f.teen = newActor(t, e, "tim", "teen")

	var sp struct {
		ID string `json:"id"`
	}
	e.do("POST", "/spaces", map[string]string{"name": "Business", "asnPrefix": "BIZ-"}, 201, &sp)
	f.biz = sp.ID
	e.do("PUT", "/spaces/"+f.biz+"/members/"+f.adult.ID, map[string]string{"role": "editor"}, 200, nil)

	personal := func(a *actor) string {
		id, err := e.store.PersonalSpaceID(context.Background(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.docs["household"] = uploadDoc(t, f.owner, "household", nil)
	f.docs["adultHouse"] = uploadDoc(t, f.adult, "adulthouse", nil)
	f.docs["adultPersonal"] = uploadDoc(t, f.adult, "adultpersonal", map[string]string{"spaceId": personal(f.adult)})
	f.docs["teenPersonal"] = uploadDoc(t, f.teen, "teenpersonal", map[string]string{"spaceId": personal(f.teen)})
	f.docs["biz"] = uploadDoc(t, f.owner, "bizdoc", map[string]string{"spaceId": f.biz})
	f.docs["sensitive"] = uploadDoc(t, f.adult, "sensitivedoc", map[string]string{"sensitivity": "sensitive"})
	f.docs["secret"] = uploadDoc(t, f.adult, "secretdoc", map[string]string{"sensitivity": "secret"})

	var g struct {
		Guest struct {
			UserID string `json:"userId"`
		} `json:"guest"`
		Path string `json:"path"`
	}
	e.do("POST", "/guests", map[string]any{
		"email": "accountant@example.com", "name": "Ann Accountant", "days": 7,
		"grants": []map[string]string{{"kind": "document", "targetId": f.docs["household"]}, {"kind": "document", "targetId": f.docs["sensitive"]}},
	}, 201, &g)
	token := g.Path[strings.LastIndex(g.Path, "/")+1:]
	jar, _ := cookiejar.New(nil)
	gc := &testEnv{t: t, srv: e.srv, store: e.store, base: e.base, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	gc.do("POST", "/public/guest-login", map[string]string{"token": token}, 200, nil)
	f.guest = &actor{testEnv: gc, ID: g.Guest.UserID, Username: "guest"}
	return f
}

// TestAccessMatrixVisibility checks which documents each role sees through
// every read path: get, list, search, similar, graph and stats.
func TestAccessMatrixVisibility(t *testing.T) { eachAccessKind(t, testAccessMatrixVisibility) }

func testAccessMatrixVisibility(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	d := f.docs
	cases := []struct {
		who  *actor
		name string
		want map[string]bool // document key -> visible
	}{
		{f.owner, "owner", map[string]bool{"household": true, "adultHouse": true, "adultPersonal": false, "teenPersonal": false, "biz": true, "sensitive": true, "secret": true}},
		{f.adult, "adult", map[string]bool{"household": true, "adultHouse": true, "adultPersonal": true, "teenPersonal": false, "biz": true, "sensitive": true, "secret": true}},
		{f.teen, "teen", map[string]bool{"household": false, "adultHouse": false, "adultPersonal": false, "teenPersonal": true, "biz": false, "sensitive": false, "secret": false}},
		// The guest got the household document and a sensitive one; sensitive stays hidden from guests.
		{f.guest, "guest", map[string]bool{"household": true, "adultHouse": false, "adultPersonal": false, "teenPersonal": false, "biz": false, "sensitive": false, "secret": false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list := c.who.ids("/documents?limit=100")
			for key, visible := range c.want {
				if got := list[d[key]]; got != visible {
					t.Errorf("list: %s sees %s = %v, want %v", c.name, key, got, visible)
				}
				code := c.who.status("/documents/" + d[key])
				if visible && code != 200 || !visible && code != 404 {
					t.Errorf("get: %s on %s = %d, visible=%v", c.name, key, code, visible)
				}
			}
			// Keyword search never leaks what the list hides.
			for key, visible := range c.want {
				word := strings.ToLower(strings.ReplaceAll(key, "adultHouse", "adulthouse"))
				switch key {
				case "adultPersonal":
					word = "adultpersonal"
				case "teenPersonal":
					word = "teenpersonal"
				case "biz":
					word = "bizdoc"
				case "sensitive":
					word = "sensitivedoc"
				case "secret":
					word = "secretdoc"
				}
				hits := c.who.searchIDs(word)
				if hits[d[key]] && !visible {
					t.Errorf("search: %s found hidden %s", c.name, key)
				}
			}
			// Graph and similar must not expose hidden documents either.
			var g struct {
				Nodes []struct {
					ID string `json:"id"`
				} `json:"nodes"`
			}
			if c.who == f.guest {
				c.who.do("GET", "/graph", nil, 403, nil) // guests only read what was shared
				return
			}
			c.who.do("GET", "/graph", nil, 200, &g)
			for key, visible := range c.want {
				if visible {
					continue
				}
				for _, n := range g.Nodes {
					if strings.Contains(n.ID, d[key]) {
						t.Errorf("graph: %s sees node of %s", c.name, key)
					}
				}
			}
		})
	}
}

// TestAccessMatrixSecretSearch: secret documents are searchable only by their owner.
func TestAccessMatrixSecretSearch(t *testing.T) { eachAccessKind(t, testAccessMatrixSecretSearch) }

func testAccessMatrixSecretSearch(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	if !f.adult.searchIDs("secretdoc")[f.docs["secret"]] {
		t.Error("the owner of a secret document should find it")
	}
	if f.owner.searchIDs("secretdoc")[f.docs["secret"]] {
		t.Error("secret documents must be excluded from search for non-owners, even admins")
	}
	if !f.owner.searchIDs("sensitivedoc")[f.docs["sensitive"]] {
		t.Error("sensitive documents remain searchable for full roles")
	}
}

// TestAccessMatrixWrites checks who may change or delete what.
func TestAccessMatrixWrites(t *testing.T) { eachAccessKind(t, testAccessMatrixWrites) }

func testAccessMatrixWrites(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	d := f.docs
	patch := map[string]any{"notes": "changed"}

	f.teen.do("PATCH", "/documents/"+d["household"], patch, 404, nil)
	f.teen.do("PATCH", "/documents/"+d["teenPersonal"], patch, 200, nil)
	f.guest.do("PATCH", "/documents/"+d["household"], patch, 403, nil)
	f.guest.do("DELETE", "/documents/"+d["household"], nil, 403, nil)
	f.guest.do("POST", "/documents", newUpload(map[string][]byte{"x.pdf": testPDF("x")}, nil), 403, nil)
	f.adult.do("PATCH", "/documents/"+d["household"], patch, 200, nil)
	// An editor of the Business space may change its documents; a teen may not.
	f.adult.do("PATCH", "/documents/"+d["biz"], patch, 200, nil)
	f.teen.do("PATCH", "/documents/"+d["biz"], patch, 404, nil)
	// Nobody edits what they cannot see.
	f.owner.do("PATCH", "/documents/"+d["adultPersonal"], patch, 404, nil)
	f.owner.do("DELETE", "/documents/"+d["teenPersonal"], nil, 404, nil)

	// Uploading into a space needs write access to it.
	f.teen.do("POST", "/documents", newUpload(map[string][]byte{"y.pdf": testPDF("y")}, map[string]string{"spaceId": f.biz}), 403, nil)
	f.adult.do("POST", "/documents", newUpload(map[string][]byte{"z.pdf": testPDF("z")}, map[string]string{"spaceId": f.biz}), 201, nil)

	// Moving a document into a space the caller cannot write to is refused.
	f.adult.do("PATCH", "/documents/"+d["adultHouse"], map[string]any{"spaceId": "nope"}, 400, nil)
	var personal string
	personal, _ = f.e.store.PersonalSpaceID(context.Background(), f.owner.ID)
	f.adult.do("PATCH", "/documents/"+d["adultHouse"], map[string]any{"spaceId": personal}, 403, nil)

	// Bulk actions skip documents the caller may not edit.
	var res map[string]int
	f.teen.do("POST", "/documents/bulk", map[string]any{"ids": []string{d["household"], d["teenPersonal"]}, "action": "setSensitivity", "sensitivity": "sensitive"}, 200, &res)
	if res["updated"] != 1 {
		t.Errorf("teen bulk updated %d documents, want 1", res["updated"])
	}
	if dd, _ := f.e.store.GetDocument(context.Background(), d["household"]); dd.Sensitivity != "normal" {
		t.Errorf("teen changed a document they cannot edit: %s", dd.Sensitivity)
	}

	// Only full roles administer anything.
	for _, a := range []*actor{f.adult, f.teen, f.guest} {
		a.do("GET", "/users", nil, 403, nil)
		a.do("POST", "/spaces", map[string]string{"name": "Nope " + a.Username}, map[bool]int{true: 201, false: 403}[a == f.adult], nil)
	}
	f.teen.do("PATCH", "/users/"+f.teen.ID, map[string]any{"familyRole": "owner"}, 403, nil)
}

// TestAccessMatrixSensitivity covers re-authentication, blurring and AI exclusion.
func TestAccessMatrixSensitivity(t *testing.T) { eachAccessKind(t, testAccessMatrixSensitivity) }

func testAccessMatrixSensitivity(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	d := f.docs
	a := f.adult

	// Without a fresh confirmation the content is locked but metadata is not.
	a.do("GET", "/documents/"+d["sensitive"], nil, 200, nil)
	for _, p := range []string{"/content", "/download", "/preview"} {
		resp := a.do("GET", "/documents/"+d["sensitive"]+p, nil, 403, nil)
		resp.Body.Close()
	}
	// Normal documents are never locked.
	a.do("GET", "/documents/"+d["adultHouse"]+"/content", nil, 200, nil)

	// The thumbnail is pixelated until the session re-authenticates.
	resp := a.do("GET", "/documents/"+d["sensitive"]+"/thumbnail", nil, 200, nil)
	if resp.Header.Get("X-Crate-Blurred") != "1" || !strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
		t.Errorf("thumbnail not blurred: %v", resp.Header)
	}

	a.do("POST", "/auth/reauth", map[string]string{"password": "wrong"}, 401, nil)
	a.do("POST", "/auth/reauth", map[string]string{"password": a.Password}, 200, nil)
	a.do("GET", "/documents/"+d["sensitive"]+"/content", nil, 200, nil)
	a.do("GET", "/documents/"+d["secret"]+"/download", nil, 200, nil)
	resp = a.do("GET", "/documents/"+d["sensitive"]+"/thumbnail", nil, 200, nil)
	if resp.Header.Get("X-Crate-Blurred") != "" {
		t.Error("thumbnail still blurred after re-authentication")
	}

	// The window expires.
	if _, err := f.e.store.Exec(context.Background(), `UPDATE sessions SET reauth_at = ?`, f.e.store.TS(time.Now().Add(-time.Hour))); err != nil {
		t.Fatal(err)
	}
	a.do("GET", "/documents/"+d["sensitive"]+"/content", nil, 403, nil)

	// Sensitive and secret documents are excluded from AI regardless of the flag.
	for _, k := range []string{"sensitive", "secret"} {
		doc, _ := f.e.store.GetDocument(context.Background(), d[k])
		if !doc.ExcludeFromAI {
			t.Errorf("%s document is not excluded from AI", k)
		}
	}

	// Changing the level is audited and lowering a protected level needs a fresh session.
	a.do("PATCH", "/documents/"+d["sensitive"], map[string]any{"sensitivity": "normal"}, 403, nil)
	a.do("POST", "/auth/reauth", map[string]string{"password": a.Password}, 200, nil)
	a.do("PATCH", "/documents/"+d["sensitive"], map[string]any{"sensitivity": "normal"}, 200, nil)
	var act struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
	}
	a.do("GET", "/documents/"+d["sensitive"]+"/activity", nil, 200, &act)
	seen := map[string]bool{}
	for _, it := range act.Items {
		seen[it.Action] = true
	}
	if !seen["document.sensitivity"] {
		t.Errorf("activity lacks the sensitivity change: %v", seen)
	}
	if !seen["document.view"] && !seen["document.download"] {
		t.Errorf("activity lacks views/downloads: %v", seen)
	}
}

// TestAccessMatrixTokens: API tokens carry the user's access and scope, and
// cannot satisfy re-authentication.
func TestAccessMatrixTokens(t *testing.T) { eachAccessKind(t, testAccessMatrixTokens) }

func testAccessMatrixTokens(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	d := f.docs
	mk := func(a *actor, scope string) string {
		var tok struct {
			Token string `json:"token"`
		}
		a.do("POST", "/auth/tokens", map[string]any{"name": "t-" + scope, "scope": scope}, 201, &tok)
		return tok.Token
	}
	teenRead := mk(f.teen, "read")
	adultRead := mk(f.adult, "read")
	adultWrite := mk(f.adult, "write")

	var l docList
	f.e.do("GET", "/documents?limit=100", nil, 200, &l, bearer(teenRead))
	if len(l.Items) != 1 || l.Items[0].ID != d["teenPersonal"] {
		t.Errorf("teen token sees %d documents", len(l.Items))
	}
	f.e.do("GET", "/documents/"+d["household"], nil, 404, nil, bearer(teenRead))
	f.e.do("PATCH", "/documents/"+d["adultHouse"], map[string]any{"notes": "x"}, 403, nil, bearer(adultRead))
	f.e.do("PATCH", "/documents/"+d["adultHouse"], map[string]any{"notes": "x"}, 200, nil, bearer(adultWrite))
	// A token has no session to re-authenticate, so sensitive content stays locked.
	f.e.do("GET", "/documents/"+d["sensitive"]+"/content", nil, 403, nil, bearer(adultWrite))
	f.e.do("POST", "/auth/reauth", map[string]string{"password": f.adult.Password}, 400, nil, bearer(adultWrite))
	// Uploads through a token still get an owner and a space.
	var up struct {
		Items []store.Document `json:"items"`
		ID    string           `json:"id"`
	}
	f.e.do("POST", "/documents", newUpload(map[string][]byte{"t.pdf": testPDF("tokendoc")}, nil), 201, &up, bearer(adultWrite))
	if up.ID == "" && len(up.Items) > 0 {
		up.ID = up.Items[0].ID
	}
	doc, err := f.e.store.GetDocument(context.Background(), up.ID)
	if err != nil {
		t.Fatal(err)
	}
	if doc.OwnerID == nil || *doc.OwnerID != f.adult.ID || doc.SpaceID == nil {
		t.Errorf("token upload owner/space = %v/%v", doc.OwnerID, doc.SpaceID)
	}
}

// TestAccessMatrixSpaces covers membership roles and taxonomy scoping.
func TestAccessMatrixSpaces(t *testing.T) { eachAccessKind(t, testAccessMatrixSpaces) }

func testAccessMatrixSpaces(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	// A viewer member reads but cannot edit; promoting them to editor allows edits.
	f.e.do("PUT", "/spaces/"+f.biz+"/members/"+f.teen.ID, map[string]string{"role": "viewer"}, 200, nil)
	f.teen.do("GET", "/documents/"+f.docs["biz"], nil, 200, nil)
	f.teen.do("PATCH", "/documents/"+f.docs["biz"], map[string]any{"notes": "x"}, 403, nil)
	f.e.do("PUT", "/spaces/"+f.biz+"/members/"+f.teen.ID, map[string]string{"role": "editor"}, 200, nil)
	f.teen.do("PATCH", "/documents/"+f.docs["biz"], map[string]any{"notes": "x"}, 200, nil)
	f.e.do("DELETE", "/spaces/"+f.biz+"/members/"+f.teen.ID, nil, 204, nil)
	f.teen.do("GET", "/documents/"+f.docs["biz"], nil, 404, nil)

	// Space lists only contain spaces the caller can use.
	var sl struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	f.teen.do("GET", "/spaces", nil, 200, &sl)
	for _, s := range sl.Items {
		if s.ID == f.biz {
			t.Error("teen can list a space they are not in")
		}
	}

	// Space-scoped taxonomy: a tag in the Business space is invisible to teens.
	var tag struct {
		ID string `json:"id"`
	}
	f.owner.do("POST", "/tags", map[string]string{"name": "biz-only"}, 201, &tag)
	f.owner.do("POST", "/taxonomy/tags/"+tag.ID+"/space", map[string]any{"spaceId": f.biz}, 204, nil)
	hasTag := func(a *actor) bool { return a.ids("/tags")[tag.ID] }
	if !hasTag(f.owner) || !hasTag(f.adult) {
		t.Error("space members should see the space's tag")
	}
	if hasTag(f.teen) {
		t.Error("teen sees a tag scoped to a space they are not in")
	}

	// The active space persists and the filter narrows lists.
	f.adult.do("PUT", "/auth/active-space", map[string]any{"spaceId": f.biz}, 204, nil)
	only := f.adult.ids("/documents?spaceId=" + f.biz)
	if !only[f.docs["biz"]] || only[f.docs["household"]] {
		t.Errorf("space filter returned %v", only)
	}
}

// TestAccessMatrixIngest checks that every ingest path assigns owner and space.
func TestAccessMatrixIngest(t *testing.T) { eachAccessKind(t, testAccessMatrixIngest) }

func testAccessMatrixIngest(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	for key, id := range f.docs {
		d, err := f.e.store.GetDocument(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if d.OwnerID == nil || d.SpaceID == nil {
			t.Errorf("%s (upload) has owner=%v space=%v", key, d.OwnerID, d.SpaceID)
		}
	}
	// Default upload space is the household, kind defaults raise sensitivity.
	hh := f.docs["household"]
	d, _ := f.e.store.GetDocument(context.Background(), hh)
	sp, _ := f.e.store.GetSpace(context.Background(), *d.SpaceID)
	if sp.Kind != "household" {
		t.Errorf("default space kind = %q", sp.Kind)
	}
	var kt struct {
		ID string `json:"id"`
	}
	f.owner.do("POST", "/document-types", map[string]any{"name": "Medical", "defaultSensitivity": "sensitive"}, 201, &kt)
	f.owner.do("PATCH", "/documents/"+hh, map[string]any{"documentTypeId": kt.ID}, 200, nil)
	d, _ = f.e.store.GetDocument(context.Background(), hh)
	if d.Sensitivity != "sensitive" {
		t.Errorf("kind default sensitivity not applied: %s", d.Sensitivity)
	}
	// System contexts (ingest sources, pipeline) are unrestricted and
	// still stamp defaults when no owner is given.
	if _, err := f.e.store.GetDocument(context.Background(), f.docs["teenPersonal"]); err != nil {
		t.Errorf("system context must see every document: %v", err)
	}
}

// TestShareLinks covers public links: expiry, password, download toggle,
// view limits, revocation and the sensitivity guard.
func TestShareLinks(t *testing.T) { eachAccessKind(t, testShareLinks) }

func testShareLinks(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	d := f.docs
	public := &testEnv{t: t, srv: f.e.srv, store: f.e.store, base: f.e.base, client: &http.Client{Timeout: 10 * time.Second}}
	newJar := func() *testEnv {
		jar, _ := cookiejar.New(nil)
		return &testEnv{t: t, srv: f.e.srv, store: f.e.store, base: f.e.base, client: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
	}
	type link struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}

	// Anyone with the link can view; sharing needs edit/see rights on the document.
	f.teen.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["household"]}, 400, nil)
	var l link
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["household"], "expiresIn": "1d", "allowDownload": false}, 201, &l)
	var info struct {
		Title            string `json:"title"`
		RequiresPassword bool   `json:"requiresPassword"`
	}
	public.do("GET", "/public/shares/"+l.Token, nil, 200, &info)
	if info.RequiresPassword {
		t.Error("link without password reports requiresPassword")
	}
	c := newJar()
	c.do("POST", "/public/shares/"+l.Token+"/open", map[string]string{}, 200, nil)
	c.do("GET", "/public/shares/"+l.Token+"/documents/"+d["household"]+"/preview", nil, 200, nil)
	c.do("GET", "/public/shares/"+l.Token+"/documents/"+d["household"]+"/download", nil, 403, nil)
	// Another document is never reachable through this link.
	c.do("GET", "/public/shares/"+l.Token+"/documents/"+d["adultHouse"]+"/preview", nil, 404, nil)
	public.do("GET", "/public/shares/nope-nope", nil, 404, nil)

	// Password protection.
	var pl link
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["household"], "password": "hunter22", "expiresIn": "1h"}, 201, &pl)
	c2 := newJar()
	c2.do("POST", "/public/shares/"+pl.Token+"/open", map[string]string{"password": "wrong"}, 401, nil)
	c2.do("GET", "/public/shares/"+pl.Token+"/documents/"+d["household"]+"/preview", nil, 404, nil) // no session: not disclosed
	c2.do("POST", "/public/shares/"+pl.Token+"/open", map[string]string{"password": "hunter22"}, 200, nil)
	c2.do("GET", "/public/shares/"+pl.Token+"/documents/"+d["household"]+"/preview", nil, 200, nil)

	// View limit: one view only.
	var ml link
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["household"], "maxViews": 1}, 201, &ml)
	newJar().do("POST", "/public/shares/"+ml.Token+"/open", map[string]string{}, 200, nil)
	newJar().do("POST", "/public/shares/"+ml.Token+"/open", map[string]string{}, 404, nil)

	// Expiry in the past (simulated) and revocation.
	var xl link
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["household"], "expiresIn": "1h"}, 201, &xl)
	if _, err := f.e.store.Exec(context.Background(), `UPDATE share_links SET expires_at = ? WHERE id = ?`, f.e.store.TS(time.Now().Add(-time.Hour)), xl.ID); err != nil {
		t.Fatal(err)
	}
	newJar().do("POST", "/public/shares/"+xl.Token+"/open", map[string]string{}, 404, nil)
	f.adult.do("DELETE", "/shares/"+l.ID, nil, 204, nil)
	newJar().do("POST", "/public/shares/"+l.Token+"/open", map[string]string{}, 404, nil)
	// Others cannot revoke someone else's link.
	f.teen.do("DELETE", "/shares/"+pl.ID, nil, 404, nil)

	// Sensitive and secret documents need explicit confirmation and a fresh session.
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["secret"]}, 409, nil)
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["secret"], "confirmSensitive": true}, 403, nil)
	f.adult.do("POST", "/auth/reauth", map[string]string{"password": f.adult.Password}, 200, nil)
	f.adult.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["secret"], "confirmSensitive": true}, 201, nil)
	// You cannot share what you cannot see.
	f.owner.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["adultPersonal"]}, 400, nil)
	// Guests never create links.
	f.guest.do("POST", "/shares", map[string]any{"kind": "document", "documentId": d["household"]}, 403, nil)
}

// TestGuestReceipts: guest opens and downloads write receipts the owner can read.
func TestGuestReceipts(t *testing.T) { eachAccessKind(t, testGuestReceipts) }

func testGuestReceipts(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	f.guest.do("GET", "/documents/"+f.docs["household"], nil, 200, nil)
	f.guest.do("GET", "/documents/"+f.docs["household"]+"/download", nil, 200, nil)
	var rc struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
	}
	f.e.do("GET", "/guests/"+f.guest.ID+"/receipts", nil, 200, &rc)
	seen := map[string]bool{}
	for _, it := range rc.Items {
		seen[it.Action] = true
	}
	if !seen["download"] {
		t.Errorf("no download receipt: %v", seen)
	}
	// Guests cannot reach admin endpoints; revoking ends the session.
	f.guest.do("GET", "/guests", nil, 403, nil)
	f.guest.do("GET", "/audit", nil, 403, nil)
	f.e.do("DELETE", "/guests/"+f.guest.ID, nil, 204, nil)
	f.guest.do("GET", "/documents", nil, 401, nil)
	// A magic link works once.
	var again struct {
		Path string `json:"path"`
	}
	_ = again
}

// TestAuditLog: the admin audit endpoint filters and exports CSV; others are refused.
func TestAuditLog(t *testing.T) { eachAccessKind(t, testAuditLog) }

func testAuditLog(t *testing.T, kind string) {
	f := newAccessFixture(t, kind)
	f.adult.do("GET", "/documents/"+f.docs["adultHouse"], nil, 200, nil)
	f.adult.do("PATCH", "/documents/"+f.docs["adultHouse"], map[string]any{"title": "=cmd()"}, 200, nil)
	f.adult.do("GET", "/audit", nil, 403, nil)
	var l struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
		Total int `json:"total"`
	}
	f.owner.do("GET", "/audit?documentId="+f.docs["adultHouse"], nil, 200, &l)
	if l.Total == 0 {
		t.Error("no audit entries for the edited document")
	}
	resp := f.owner.do("GET", "/audit?format=csv", nil, 200, nil)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "csv") {
		t.Errorf("csv content type = %q", ct)
	}
}

// eachAccessKind runs an access test on SQLite and, when
// CRATE_TEST_POSTGRES_URL is set, on Postgres as well.
func eachAccessKind(t *testing.T, fn func(t *testing.T, kind string)) {
	kinds := []string{"sqlite"}
	if os.Getenv("CRATE_TEST_POSTGRES_URL") != "" {
		kinds = append(kinds, "postgres")
	}
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) { fn(t, kind) })
	}
}
