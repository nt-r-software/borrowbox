package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"borrowbox/internal/lending"
	"borrowbox/internal/sqlite"
)

// newHandler wires the real service and database; only the clock is fixed.
func newHandler(t *testing.T) http.Handler {
	t.Helper()
	store, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	service := lending.NewService(store, func() time.Time {
		return time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	})
	return New(service, http.NotFoundHandler(), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func send(h http.Handler, method, path, body string, headers ...string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestLendingFlow(t *testing.T) {
	h := newHandler(t)
	const pending = `{"id":1,"item_id":1,"item_name":"Drill","borrower":"Nora","loaned_on":"2026-03-10","due_on":"2026-03-12","returned_on":null,"overdue":false,"days_until_due":2}`
	const returned = `{"id":1,"item_id":1,"item_name":"Drill","borrower":"Nora","loaned_on":"2026-03-10","due_on":"2026-03-12","returned_on":"2026-03-10","overdue":false,"days_until_due":null}`

	for _, step := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{"GET", "/api/items", "", 200, `[]`},
		{"POST", "/api/items", `{"name":"Drill"}`, 201, `{"id":1,"name":"Drill","description":"","active_loan":null}`},
		{"POST", "/api/loans", `{"item_id":1,"borrower":"Nora","due_on":"2026-03-12"}`, 201, pending},
		{"GET", "/api/items", "", 200, `[{"id":1,"name":"Drill","description":"","active_loan":` + pending + `}]`},
		{"GET", "/api/loans?status=pending", "", 200, `[` + pending + `]`},
		{"POST", "/api/loans", `{"item_id":1,"borrower":"Hugo","due_on":"2026-03-12"}`, 409,
			`{"error":{"code":"item_on_loan","message":"The item is already on loan."}}`},
		{"POST", "/api/loans/1/return", "", 200, returned},
		{"POST", "/api/loans/1/return", "", 409,
			`{"error":{"code":"already_returned","message":"The loan was already returned."}}`},
		{"GET", "/api/loans?status=pending", "", 200, `[]`},
		{"GET", "/api/loans", "", 200, `[` + returned + `]`},
	} {
		status, body := send(h, step.method, step.path, step.body)
		if status != step.status || body != step.want {
			t.Fatalf("%s %s = %d %s\nwant %d %s", step.method, step.path, status, body, step.status, step.want)
		}
	}
}

func TestRejectedRequests(t *testing.T) {
	h := newHandler(t)
	for name, tc := range map[string]struct {
		method, path, body string
		headers            []string
		status             int
		contains           string
	}{
		"validation":       {"POST", "/api/loans", `{"item_id":9,"borrower":"","due_on":"2026-03-09"}`, nil, 422, `"fields":{"borrower":"required","due_on":"in_past"}`},
		"unknown item":     {"POST", "/api/loans", `{"item_id":9,"borrower":"Nora","due_on":"2026-03-12"}`, nil, 422, `"item_id":"not_found"`},
		"unknown status":   {"GET", "/api/loans?status=lost", "", nil, 422, `"status":"invalid"`},
		"malformed":        {"POST", "/api/items", `{"name":`, nil, 400, "invalid_json"},
		"unknown field":    {"POST", "/api/items", `{"name":"a","colour":"red"}`, nil, 400, "invalid_json"},
		"trailing data":    {"POST", "/api/items", `{"name":"a"}{}`, nil, 400, "invalid_json"},
		"too large":        {"POST", "/api/items", `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, nil, 413, "body_too_large"},
		"not JSON":         {"POST", "/api/items", "name=a", []string{"Content-Type", "text/plain"}, 415, "unsupported_media_type"},
		"missing loan":     {"POST", "/api/loans/9/return", "", nil, 404, "not_found"},
		"non-numeric loan": {"POST", "/api/loans/x/return", "", nil, 404, "not_found"},
		"unknown endpoint": {"GET", "/api/people", "", nil, 404, "not_found"},
		"other website":    {"POST", "/api/items", `{"name":"a"}`, []string{"Sec-Fetch-Site", "cross-site"}, 403, ""},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := send(h, tc.method, tc.path, tc.body, tc.headers...)
			if status != tc.status || !strings.Contains(body, tc.contains) {
				t.Errorf("got %d %s, want %d containing %s", status, body, tc.status, tc.contains)
			}
		})
	}
	if _, body := send(h, "GET", "/api/items", ""); body != "[]" {
		t.Errorf("a rejected request stored data: %s", body)
	}
}

func TestHealthAndSpec(t *testing.T) {
	h := newHandler(t)
	if status, body := send(h, "GET", "/healthz", ""); status != 200 || body != `{"status":"ok"}` {
		t.Errorf("healthz = %d %s", status, body)
	}
	if status, body := send(h, "GET", "/api/openapi.yaml", ""); status != 200 || !strings.HasPrefix(body, "openapi: 3.1.0") {
		t.Errorf("openapi = %d %.40s", status, body)
	}
}
