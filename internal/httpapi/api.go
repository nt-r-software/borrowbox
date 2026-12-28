// Package httpapi exposes the lending service as a JSON REST API.
package httpapi

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"borrowbox/internal/lending"
)

const maxBodyBytes = 16 << 10

//go:embed openapi.yaml
var openAPISpec []byte

type api struct {
	service *lending.Service
	log     *slog.Logger
}

// New returns the application handler: the API under /api/, a health check and
// the static web interface everywhere else.
func New(service *lending.Service, static http.Handler, log *slog.Logger) http.Handler {
	a := &api{service: service, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/items", a.listItems)
	mux.HandleFunc("POST /api/items", a.createItem)
	mux.HandleFunc("GET /api/loans", a.listLoans)
	mux.HandleFunc("POST /api/loans", a.createLoan)
	mux.HandleFunc("POST /api/loans/{id}/return", a.returnLoan)
	mux.HandleFunc("GET /api/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		w.Write(openAPISpec)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		a.writeError(w, http.StatusNotFound, "not_found", "No such endpoint.", nil)
	})
	mux.HandleFunc("GET /healthz", a.health)
	mux.Handle("/", static)

	// The API has no login, so other websites open in the same browser must not
	// be able to submit changes to it.
	return securityHeaders(http.NewCrossOriginProtection().Handler(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy",
			"default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

type loanJSON struct {
	ID           int64         `json:"id"`
	ItemID       int64         `json:"item_id"`
	ItemName     string        `json:"item_name"`
	Borrower     string        `json:"borrower"`
	LoanedOn     lending.Date  `json:"loaned_on"`
	DueOn        lending.Date  `json:"due_on"`
	ReturnedOn   *lending.Date `json:"returned_on"`
	Overdue      bool          `json:"overdue"`
	DaysUntilDue *int          `json:"days_until_due"`
}

type itemJSON struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	ActiveLoan  *loanJSON `json:"active_loan"`
}

func toLoanJSON(l lending.Loan, today lending.Date) loanJSON {
	out := loanJSON{
		ID: l.ID, ItemID: l.ItemID, ItemName: l.ItemName, Borrower: l.Borrower,
		LoanedOn: l.LoanedOn, DueOn: l.DueOn, Overdue: l.Overdue(today),
	}
	if l.Pending() {
		days := today.DaysUntil(l.DueOn)
		out.DaysUntilDue = &days
	} else {
		out.ReturnedOn = &l.ReturnedOn
	}
	return out
}

func toItemJSON(i lending.Item, today lending.Date) itemJSON {
	out := itemJSON{ID: i.ID, Name: i.Name, Description: i.Description}
	if i.ActiveLoan != nil {
		loan := toLoanJSON(*i.ActiveLoan, today)
		out.ActiveLoan = &loan
	}
	return out
}

func (a *api) listItems(w http.ResponseWriter, r *http.Request) {
	items, err := a.service.ListItems(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	today := a.service.Today()
	out := make([]itemJSON, len(items))
	for i, item := range items {
		out[i] = toItemJSON(item, today)
	}
	a.writeJSON(w, http.StatusOK, out)
}

func (a *api) createItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !a.readJSON(w, r, &in) {
		return
	}
	item, err := a.service.CreateItem(r.Context(), in.Name, in.Description)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusCreated, toItemJSON(item, a.service.Today()))
}

func (a *api) listLoans(w http.ResponseWriter, r *http.Request) {
	status := lending.LoanStatus(r.URL.Query().Get("status"))
	loans, err := a.service.ListLoans(r.Context(), status)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	today := a.service.Today()
	out := make([]loanJSON, len(loans))
	for i, loan := range loans {
		out[i] = toLoanJSON(loan, today)
	}
	a.writeJSON(w, http.StatusOK, out)
}

func (a *api) createLoan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ItemID   int64  `json:"item_id"`
		Borrower string `json:"borrower"`
		DueOn    string `json:"due_on"`
	}
	if !a.readJSON(w, r, &in) {
		return
	}
	loan, err := a.service.LendItem(r.Context(), in.ItemID, in.Borrower, in.DueOn)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusCreated, toLoanJSON(loan, a.service.Today()))
}

func (a *api) returnLoan(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		a.fail(w, r, lending.ErrNotFound)
		return
	}
	loan, err := a.service.ReturnLoan(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusOK, toLoanJSON(loan, a.service.Today()))
}

func (a *api) health(w http.ResponseWriter, _ *http.Request) {
	a.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readJSON decodes a single JSON object into dst. On failure it writes the
// error response and returns false.
func (a *api) readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		a.writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type",
			"Content-Type must be application/json.", nil)
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	if err == nil {
		if _, extra := dec.Token(); extra == io.EOF {
			return true
		}
	}
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		a.writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large.", nil)
		return false
	}
	a.writeError(w, http.StatusBadRequest, "invalid_json",
		"Body must be a single JSON object with the documented fields.", nil)
	return false
}

// fail translates service errors into HTTP responses. Unexpected errors are
// logged, and their details are kept from the client.
func (a *api) fail(w http.ResponseWriter, r *http.Request, err error) {
	if invalid, ok := errors.AsType[*lending.ValidationError](err); ok {
		a.writeError(w, http.StatusUnprocessableEntity, "validation_failed", "Some fields are not valid.", invalid.Fields)
		return
	}
	switch {
	case errors.Is(err, lending.ErrNotFound):
		a.writeError(w, http.StatusNotFound, "not_found", "Resource not found.", nil)
	case errors.Is(err, lending.ErrItemOnLoan):
		a.writeError(w, http.StatusConflict, "item_on_loan", "The item is already on loan.", nil)
	case errors.Is(err, lending.ErrAlreadyReturned):
		a.writeError(w, http.StatusConflict, "already_returned", "The loan was already returned.", nil)
	default:
		a.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		a.writeError(w, http.StatusInternalServerError, "internal", "Something went wrong.", nil)
	}
}

type errorJSON struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (a *api) writeError(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	a.writeJSON(w, status, map[string]errorJSON{"error": {code, message, fields}})
}

func (a *api) writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		a.log.Warn("write response", "error", err)
	}
}
