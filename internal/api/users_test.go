package api

import (
	"net/http"
	"net/http/cookiejar"
	"testing"
)

func TestUserAdminAPI(t *testing.T) {
	e := newTestEnv(t, "sqlite")
	var admin struct {
		ID string `json:"id"`
	}
	e.do("POST", "/setup", map[string]string{"username": "admin", "password": "supersecret"}, 201, &admin)

	var bob struct {
		ID       string `json:"id"`
		Role     string `json:"role"`
		Disabled bool   `json:"disabled"`
	}
	e.do("POST", "/users", map[string]string{"username": "bob", "password": "bobspassword"}, 201, &bob)

	// The last enabled admin cannot be demoted or disable themselves.
	e.do("PATCH", "/users/"+admin.ID, map[string]any{"role": "member"}, 409, nil)
	e.do("PATCH", "/users/"+admin.ID, map[string]any{"disabled": true}, 400, nil)
	e.do("PATCH", "/users/"+bob.ID, map[string]any{"role": "owner"}, 400, nil)
	e.do("PATCH", "/users/nope", map[string]any{"role": "member"}, 404, nil)

	e.do("PATCH", "/users/"+bob.ID, map[string]any{"role": "admin", "displayName": "Bob"}, 200, &bob)
	if bob.Role != "admin" {
		t.Fatalf("role = %q", bob.Role)
	}
	e.do("PATCH", "/users/"+bob.ID, map[string]any{"role": "member"}, 200, &bob)

	e.do("POST", "/users/"+bob.ID+"/password", map[string]string{"password": "x"}, 400, nil)
	e.do("POST", "/users/"+bob.ID+"/password", map[string]string{"password": "bobsnewpassword"}, 204, nil)

	// Bob can sign in with the new password; disabling him revokes the session.
	bobClient := &testEnv{t: t, srv: e.srv, store: e.store, base: e.base}
	jar, _ := cookiejar.New(nil)
	bobClient.client = &http.Client{Jar: jar}
	bobClient.do("POST", "/auth/login", map[string]string{"username": "bob", "password": "bobspassword"}, 401, nil)
	bobClient.do("POST", "/auth/login", map[string]string{"username": "bob", "password": "bobsnewpassword"}, 200, nil)
	bobClient.do("GET", "/users", nil, 403, nil)
	bobClient.do("PATCH", "/users/"+bob.ID, map[string]any{"role": "admin"}, 403, nil)

	e.do("PATCH", "/users/"+bob.ID, map[string]any{"disabled": true}, 200, &bob)
	if !bob.Disabled {
		t.Fatal("bob should be disabled")
	}
	bobClient.do("GET", "/auth/me", nil, 401, nil)

	var list struct {
		Items []struct {
			Username string `json:"username"`
			Disabled bool   `json:"disabled"`
		} `json:"items"`
	}
	e.do("GET", "/users", nil, 200, &list)
	if len(list.Items) != 2 || !list.Items[1].Disabled {
		t.Fatalf("users = %+v", list.Items)
	}
}

func TestProfileEdit(t *testing.T) {
	e := newTestEnv(t, "sqlite")
	var admin struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
	}
	e.do("POST", "/setup", map[string]string{"username": "ada", "password": "supersecret", "displayName": "Ada"}, 201, &admin)

	var cara struct {
		ID string `json:"id"`
	}
	e.do("POST", "/users", map[string]string{"username": "cara", "password": "carapassword", "email": "cara@example.com"}, 201, &cara)

	// A member edits their own name and email, and cannot take a username without the password.
	caraClient := &testEnv{t: t, srv: e.srv, store: e.store, base: e.base}
	jar, _ := cookiejar.New(nil)
	caraClient.client = &http.Client{Jar: jar}
	caraClient.do("POST", "/auth/login", map[string]string{"username": "cara", "password": "carapassword"}, 200, nil)
	caraClient.do("PATCH", "/auth/me", map[string]string{"displayName": "Cara Lovelace", "email": "ada@example.com"}, 200, nil)
	var me struct {
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Username    string `json:"username"`
	}
	caraClient.do("GET", "/auth/me", nil, 200, &me)
	if me.DisplayName != "Cara Lovelace" || me.Email != "ada@example.com" || me.Username != "cara" {
		t.Fatalf("profile = %+v", me)
	}
	caraClient.do("PATCH", "/auth/me", map[string]string{"username": "ada"}, 401, nil)
	caraClient.do("PATCH", "/auth/me", map[string]string{"username": "ada", "currentPassword": "wrong"}, 401, nil)
	caraClient.do("PATCH", "/auth/me", map[string]string{"username": "ada", "currentPassword": "carapassword"}, 409, nil)
	caraClient.do("PATCH", "/auth/me", map[string]string{"username": "countess", "currentPassword": "carapassword"}, 200, &me)
	if me.Username != "countess" {
		t.Fatalf("username = %q", me.Username)
	}
	caraClient.do("POST", "/auth/login", map[string]string{"username": "countess", "password": "carapassword"}, 200, nil)

	// An admin edits someone else's name, email and username. A duplicate email is refused.
	e.do("PATCH", "/users/"+cara.ID, map[string]string{"displayName": "Countess", "email": "ada@example.com", "username": "countess"}, 200, nil)
	e.do("PATCH", "/users/"+admin.ID, map[string]string{"email": "ada@example.com"}, 409, nil)
	e.do("PATCH", "/users/"+admin.ID, map[string]string{"email": "admin@example.com", "displayName": "Ada Lovelace"}, 200, &admin)
	if admin.DisplayName != "Ada Lovelace" || admin.Email != "admin@example.com" {
		t.Fatalf("admin = %+v", admin)
	}
}
