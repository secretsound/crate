package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/crate-docs/crate/internal/ingest/email"
	"github.com/crate-docs/crate/internal/store"
)

func (s *Server) emailRoutes(r chi.Router) {
	r.Get("/sources/email/presets", s.handle(s.emailPresets))
	r.Post("/sources/email/test", s.handle(s.emailTestDraft))
	r.Get("/sources/email/accounts", s.handle(s.listEmailAccounts))
	r.Post("/sources/email/accounts", s.handle(s.createEmailAccount))
	r.Get("/sources/email/accounts/{id}", s.handle(s.getEmailAccount))
	r.Patch("/sources/email/accounts/{id}", s.handle(s.patchEmailAccount))
	r.Delete("/sources/email/accounts/{id}", s.handle(s.deleteEmailAccount))
	r.Post("/sources/email/accounts/{id}/test", s.handle(s.testEmailAccount))
	r.Post("/sources/email/accounts/{id}/folders", s.handle(s.emailFolders))
	r.Post("/sources/email/accounts/{id}/run", s.handle(s.runEmailAccount))
	r.Put("/sources/email/accounts/{id}/rules", s.handle(s.replaceEmailRules))
}

type emailWrite struct {
	Name        string        `json:"name"`
	Enabled     bool          `json:"enabled"`
	Password    *string       `json:"password"`
	AccessToken *string       `json:"accessToken"`
	Rules       []*email.Rule `json:"rules"`
	email.AccountConfig
}

func (s *Server) emailPresets(w http.ResponseWriter, r *http.Request) error {
	if err := s.needEmail(); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[email.Preset]{Items: email.Presets()})
	return nil
}

func (s *Server) listEmailAccounts(w http.ResponseWriter, r *http.Request) error {
	if err := s.needEmail(); err != nil {
		return err
	}
	list, err := s.sources.Email.Repo.ListAccounts(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, items[*email.Account]{Items: list})
	return nil
}

func (s *Server) getEmailAccount(w http.ResponseWriter, r *http.Request) error {
	a, err := s.loadEmailAccount(r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

func (s *Server) createEmailAccount(w http.ResponseWriter, r *http.Request) error {
	if err := s.needEmail(); err != nil {
		return err
	}
	a, creds, rules, err := s.readEmail(r, nil)
	if err != nil {
		return err
	}
	id := userFrom(r.Context()).ID
	a.OwnerID = &id
	if err := s.sources.Email.Repo.SaveAccount(r.Context(), a, creds); err != nil {
		return err
	}
	if rules != nil {
		if err := s.sources.Email.Repo.ReplaceRules(r.Context(), a.ID, rules); err != nil {
			return err
		}
	}
	a, err = s.sources.Email.Repo.GetAccount(r.Context(), a.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, a)
	return nil
}

func (s *Server) patchEmailAccount(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.loadEmailAccount(r)
	if err != nil {
		return err
	}
	a, creds, rules, err := s.readEmail(r, cur)
	if err != nil {
		return err
	}
	if err := s.sources.Email.Repo.SaveAccount(r.Context(), a, creds); err != nil {
		return err
	}
	if rules != nil {
		if err := s.sources.Email.Repo.ReplaceRules(r.Context(), a.ID, rules); err != nil {
			return err
		}
	}
	a, err = s.sources.Email.Repo.GetAccount(r.Context(), a.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

func (s *Server) deleteEmailAccount(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadEmailAccount(r); err != nil {
		return err
	}
	if err := s.sources.Email.Repo.DeleteAccount(r.Context(), chi.URLParam(r, "id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) emailTestDraft(w http.ResponseWriter, r *http.Request) error {
	if err := s.needEmail(); err != nil {
		return err
	}
	var body emailWrite
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if err := body.Normalize(); err != nil {
		return badRequest("%s", err.Error())
	}
	creds := email.Credentials{}
	if body.Password != nil {
		creds.Password = *body.Password
	}
	if body.AccessToken != nil {
		creds.AccessToken = *body.AccessToken
	}
	writeJSON(w, http.StatusOK, s.sources.Email.Test(r.Context(), body.AccountConfig, creds))
	return nil
}

func (s *Server) testEmailAccount(w http.ResponseWriter, r *http.Request) error {
	a, err := s.loadEmailAccount(r)
	if err != nil {
		return err
	}
	creds, err := s.emailCreds(r, a)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.sources.Email.Test(r.Context(), a.AccountConfig, creds))
	return nil
}

func (s *Server) emailFolders(w http.ResponseWriter, r *http.Request) error {
	return s.testEmailAccount(w, r)
}

func (s *Server) runEmailAccount(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.loadEmailAccount(r); err != nil {
		return err
	}
	run, err := s.sources.Email.RunAccount(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, email.ErrRunning) {
		return busy(err)
	}
	if run == nil {
		return err
	}
	writeJSON(w, http.StatusOK, run)
	return nil
}

func (s *Server) replaceEmailRules(w http.ResponseWriter, r *http.Request) error {
	a, err := s.loadEmailAccount(r)
	if err != nil {
		return err
	}
	var body struct {
		Rules []*email.Rule `json:"rules"`
	}
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if body.Rules == nil {
		body.Rules = []*email.Rule{}
	}
	if err := normalizeRules(body.Rules); err != nil {
		return err
	}
	if err := s.sources.Email.Repo.ReplaceRules(r.Context(), a.ID, body.Rules); err != nil {
		return err
	}
	a, err = s.sources.Email.Repo.GetAccount(r.Context(), a.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, a)
	return nil
}

func (s *Server) needEmail() error {
	if s.sources == nil || s.sources.Email == nil {
		return s.sourcesUnavailable()
	}
	return nil
}

func (s *Server) loadEmailAccount(r *http.Request) (*email.Account, error) {
	if err := s.needEmail(); err != nil {
		return nil, err
	}
	a, err := s.sources.Email.Repo.GetAccount(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, store.ErrNotFound) {
		return nil, notFound("email account")
	}
	return a, err
}

func (s *Server) readEmail(r *http.Request, cur *email.Account) (*email.Account, *email.Credentials, []*email.Rule, error) {
	var body emailWrite
	if err := decodeJSON(r, &body); err != nil {
		return nil, nil, nil, err
	}
	a := &email.Account{}
	if cur != nil {
		*a = *cur
	}
	a.Name = trimName(body.Name)
	if a.Name == "" {
		return nil, nil, nil, badRequest("name is required")
	}
	a.Enabled = body.Enabled
	a.AccountConfig = body.AccountConfig
	if err := a.Normalize(); err != nil {
		return nil, nil, nil, badRequest("%s", err.Error())
	}
	if body.Rules != nil {
		if err := normalizeRules(body.Rules); err != nil {
			return nil, nil, nil, err
		}
	}
	var creds *email.Credentials
	if body.Password != nil || body.AccessToken != nil {
		curCreds := email.Credentials{}
		if cur != nil {
			var err error
			curCreds, err = s.sources.Email.Repo.Credentials(cur)
			if err != nil {
				return nil, nil, nil, err
			}
		}
		if body.Password != nil {
			curCreds.Password = *body.Password
		}
		if body.AccessToken != nil {
			curCreds.AccessToken = *body.AccessToken
		}
		creds = &curCreds
	}
	return a, creds, body.Rules, nil
}

func (s *Server) emailCreds(r *http.Request, a *email.Account) (email.Credentials, error) {
	creds, err := s.sources.Email.Repo.Credentials(a)
	if err != nil {
		return creds, err
	}
	var body struct {
		Password    *string `json:"password"`
		AccessToken *string `json:"accessToken"`
	}
	if r.ContentLength == 0 {
		return creds, nil
	}
	if err := decodeJSON(r, &body); err != nil {
		return creds, err
	}
	if body.Password != nil {
		creds.Password = *body.Password
	}
	if body.AccessToken != nil {
		creds.AccessToken = *body.AccessToken
	}
	return creds, nil
}

func normalizeRules(rules []*email.Rule) error {
	for _, ru := range rules {
		if ru == nil {
			return badRequest("a rule is missing")
		}
		if err := ru.Normalize(); err != nil {
			return badRequest("%s", err.Error())
		}
	}
	return nil
}

func trimName(s string) string {
	return strings.TrimSpace(s)
}
