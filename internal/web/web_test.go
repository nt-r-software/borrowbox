package web

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandlerServesPages(t *testing.T) {
	for path, contentType := range map[string]string{
		"/":                  "text/html",
		"/how-it-works.html": "text/html",
		"/app.js":            "text/javascript",
		"/how-it-works.js":   "text/javascript",
		"/style.css":         "text/css",
		"/traces.json":       "application/json",
		"/icon.svg":          "image/svg+xml",
	} {
		rec := httptest.NewRecorder()
		Handler().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if got := rec.Header().Get("Content-Type"); rec.Code != 200 || !strings.HasPrefix(got, contentType) {
			t.Errorf("%s = %d %s, want 200 %s", path, rec.Code, got, contentType)
		}
	}
}

// The "How it works" page quotes the source code. This fails when the code
// changes and the page is left behind.
func TestTracesQuoteRealCode(t *testing.T) {
	data, err := files.ReadFile("static/traces.json")
	if err != nil {
		t.Fatal(err)
	}
	var traces []struct {
		Name  string
		Steps []struct{ Title, File, Code string }
	}
	if err := json.Unmarshal(data, &traces); err != nil {
		t.Fatal(err)
	}
	if len(traces) == 0 {
		t.Fatal("no traces")
	}
	for _, trace := range traces {
		for _, step := range trace.Steps {
			source, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(step.File)))
			if err != nil {
				t.Errorf("%s / %s: %v", trace.Name, step.Title, err)
			} else if step.Code == "" || !strings.Contains(string(source), step.Code) {
				t.Errorf("%s / %s: snippet not found in %s", trace.Name, step.Title, step.File)
			}
		}
	}
}
