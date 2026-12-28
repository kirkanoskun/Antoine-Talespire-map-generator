package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	talespire "github.com/kirkanoskun/antoine-talespire-map-generator"
	"github.com/kirkanoskun/antoine-talespire-map-generator/internal/prefab"
)

// resourceRef matches what a page *loads* (stylesheets, scripts, images,
// frames), not the links a visitor may choose to follow.
var resourceRef = regexp.MustCompile(`<(?:link|script|img|iframe|source)\b[^>]*?\b(?:href|src)="([^"]+)"`)

var cssURL = regexp.MustCompile(`url\(([^)]+)\)`)

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// The public site promises (legal notice included) that no page asks a third
// party for anything — a Google Fonts link, say, hands every visitor's IP to
// Google. Every resource must be same-origin, and must exist.
func TestPagesLoadOnlyTheirOwnResources(t *testing.T) {
	h := newServer(t, nil)
	for _, page := range []string{"/", "/static/mentions-legales.html"} {
		rec := get(t, h, page)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", page, rec.Code)
		}
		refs := resourceRef.FindAllStringSubmatch(rec.Body.String(), -1)
		if len(refs) == 0 {
			t.Fatalf("%s: no resources found — has the page structure changed?", page)
		}
		for _, m := range refs {
			ref := m[1]
			if !strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "//") {
				t.Errorf("%s loads %q from another origin", page, ref)
				continue
			}
			if code := get(t, h, ref).Code; code != http.StatusOK {
				t.Errorf("%s loads %q: status %d", page, ref, code)
			}
		}
	}
}

func TestSelfHostedFontsAreServed(t *testing.T) {
	h := newServer(t, nil)
	css := get(t, h, "/static/fonts/fonts.css").Body.String()
	urls := cssURL.FindAllStringSubmatch(css, -1)
	if len(urls) != 6 {
		t.Fatalf("fonts.css declares %d font files, want 6 (Cinzel 500/600/700, Work Sans 400/500/600)", len(urls))
	}
	for _, m := range urls {
		rec := get(t, h, m[1])
		if rec.Code != http.StatusOK || !bytes.HasPrefix(rec.Body.Bytes(), []byte("wOF2")) {
			t.Errorf("%s: status %d, not a WOFF2 font", m[1], rec.Code)
		}
	}
}

// Every community building that ships with the app is credited on the legal
// notice, as its licence asks: its whole line (page, name, author, licence)
// together, so two buildings' authors or licences cannot be swapped unnoticed.
func TestLegalNoticeCreditsEveryBuiltInBuilding(t *testing.T) {
	page, err := os.ReadFile("static/mentions-legales.html")
	if err != nil {
		t.Fatal(err)
	}
	var entries []prefab.Entry
	if err := json.Unmarshal(talespire.PrefabCatalog(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no built-in building")
	}
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	for _, e := range entries {
		code, version, _ := strings.Cut(strings.TrimPrefix(e.License, "CC "), " ")
		want := fmt.Sprintf(`<li><a href="%s" rel="noopener">%s</a>, par %s (<a href="https://creativecommons.org/licenses/%s/%s/" rel="noopener">%s</a>)</li>`,
			esc(e.SourceURL), esc(e.Name), esc(e.Author), strings.ToLower(code), version, esc(e.License))
		if !strings.Contains(string(page), want) {
			t.Errorf("%s: the legal notice has no line %s", e.ID, want)
		}
	}
}
