package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/crate-docs/crate/internal/docops"
	"github.com/crate-docs/crate/internal/store"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: msg}})
}

type items[T any] struct {
	Items []T `json:"items"`
}

// apiError carries an HTTP status and code through handler returns.
type apiError struct {
	status int
	code   string
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(format string, args ...any) error {
	return &apiError{http.StatusBadRequest, "bad_request", fmt.Sprintf(format, args...)}
}

func notFound(what string) error {
	return &apiError{http.StatusNotFound, "not_found", what + " not found"}
}

var (
	errUnauthorized = &apiError{http.StatusUnauthorized, "unauthorized", "authentication required"}
	errForbidden    = &apiError{http.StatusForbidden, "forbidden", "you do not have permission to do this"}
)

// handlerFunc is an HTTP handler that can return an error.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

// handle adapts handlerFunc, mapping errors to the JSON error format.
func (s *Server) handle(h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			s.writeErr(w, r, err)
		}
	}
}

func (s *Server) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	var mbe *http.MaxBytesError
	switch {
	case errors.As(err, &ae):
		writeError(w, ae.status, ae.code, ae.msg)
	case errors.As(err, &mbe):
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", fmt.Sprintf("request body exceeds %d bytes", mbe.Limit))
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", conflictMessage(err))
	case errors.Is(err, store.ErrCycle):
		writeError(w, http.StatusBadRequest, "folder_cycle", store.ErrCycle.Error())
	case errors.Is(err, store.ErrInvalidRef):
		writeError(w, http.StatusBadRequest, "invalid_reference", refMessage(err))
	case errors.Is(err, store.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", strings.TrimPrefix(err.Error(), store.ErrInvalidInput.Error()+": "))
	case errors.Is(err, docops.ErrBusy):
		writeError(w, http.StatusConflict, "busy", docops.ErrBusy.Error())
	case errors.Is(err, docops.ErrInvalid):
		writeError(w, http.StatusBadRequest, "bad_request", strings.TrimPrefix(err.Error(), docops.ErrInvalid.Error()+": "))
	case errors.Is(err, docops.ErrUnsupported):
		writeError(w, http.StatusBadRequest, "unsupported", docops.ErrUnsupported.Error())
	case errors.Is(err, docops.ErrNoSecretKey):
		writeError(w, http.StatusServiceUnavailable, "unavailable", docops.ErrNoSecretKey.Error())
	case errors.Is(err, r.Context().Err()) && r.Context().Err() != nil:
		// client went away
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}

func conflictMessage(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "asn"):
		return "archive serial number is already in use"
	case strings.Contains(msg, "folders"):
		return "a folder with that name already exists here"
	case strings.Contains(msg, "username"):
		return "username is already taken"
	case strings.Contains(msg, "relation"):
		return "that relation already exists"
	case strings.Contains(msg, "people"):
		return "an entity with that name already exists"
	case strings.Contains(msg, "field"):
		return "a field with that name or key already exists"
	}
	return "an item with that name already exists"
}

func refMessage(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": "); i >= 0 && !strings.Contains(msg, "constraint") && !strings.Contains(msg, "fkey") {
		return msg[i+2:]
	}
	return "a referenced item does not exist"
}

// decodeJSON reads a JSON body (max 1 MiB) into v.
func decodeJSON(r *http.Request, v any) error {
	body := http.MaxBytesReader(nil, r.Body, 1<<20)
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return badRequest("request body is required")
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		return badRequest("invalid JSON: %v", err)
	}
	return nil
}

// patchFields decodes a JSON object for PATCH semantics, where presence
// and explicit null matter.
type patchFields map[string]json.RawMessage

func (p patchFields) has(k string) bool { _, ok := p[k]; return ok }

func (p patchFields) isNull(k string) bool { return string(p[k]) == "null" }

// optString returns a store.Optional for a nullable string field.
func (p patchFields) optString(k string) (store.Optional[string], error) {
	if !p.has(k) {
		return store.Optional[string]{}, nil
	}
	if p.isNull(k) {
		return store.Optional[string]{Set: true}, nil
	}
	var s string
	if err := json.Unmarshal(p[k], &s); err != nil {
		return store.Optional[string]{}, badRequest("%s must be a string or null", k)
	}
	return store.Optional[string]{Set: true, Value: &s}, nil
}

// optID is like optString but treats "" as null.
func (p patchFields) optID(k string) (store.Optional[string], error) {
	o, err := p.optString(k)
	if err == nil && o.Value != nil && *o.Value == "" {
		o.Value = nil
	}
	return o, err
}

// optBool returns a store.Optional for a boolean PATCH field.
func (p patchFields) optBool(k string) (store.Optional[bool], error) {
	if !p.has(k) {
		return store.Optional[bool]{}, nil
	}
	var b bool
	if err := json.Unmarshal(p[k], &b); err != nil {
		return store.Optional[bool]{}, badRequest("%s must be a boolean", k)
	}
	return store.Optional[bool]{Set: true, Value: &b}, nil
}
