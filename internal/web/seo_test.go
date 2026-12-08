package web

import (
	"encoding/json"
	"html/template"
	"strings"
	"testing"
)

func TestRenderSEOPublicHTMLAndEscapedMetadata(t *testing.T) {
	index := []byte(`<html><head><title>old</title><meta name="description" content="old"><meta name="robots" content="index"><link rel="canonical" href="https://example.com/"><script type="application/ld+json">{"old":true}</script><script type="module" src="/assets/app.js"></script></head><body><div id="app"></div></body></html>`)
	markup, status := RenderSEO(index, SEOPage{Title: `Codex "额度" <script>`, Description: `250 点 & 500 点`, Canonical: "https://example.com/products/codex", Content: template.HTML(`<h1>Codex 额度充值</h1>`), Schemas: []any{map[string]string{"name": `</script><script>alert(1)</script>`}}})
	s := string(markup)
	if status != 200 || strings.Count(s, `rel="canonical"`) != 1 || strings.Contains(s, "<title>old</title>") || strings.Contains(s, `{"old":true}`) {
		t.Fatalf("invalid page status/metadata: %d %s", status, s)
	}
	for _, part := range []string{`<h1>Codex 额度充值</h1>`, `&lt;script&gt;`, `250 点 &amp; 500 点`, `/assets/app.js`, `\u003c/script\u003e`} {
		if !strings.Contains(s, part) {
			t.Fatalf("missing %q", part)
		}
	}
	start := strings.Index(s, `type="application/ld+json">`) + len(`type="application/ld+json">`)
	end := strings.Index(s[start:], `</script>`) + start
	if !json.Valid([]byte(s[start:end])) {
		t.Fatal("invalid JSON-LD")
	}
}

func TestRenderSEONonindexablePageHasNoProductSchema(t *testing.T) {
	markup, status := RenderSEO([]byte(`<html><head></head><body><div id="app"></div></body></html>`), SEOPage{Title: "missing", Status: 404, Schemas: []any{map[string]string{"@type": "Product"}}})
	if status != 404 || !strings.Contains(string(markup), "noindex, follow") || strings.Contains(string(markup), "application/ld+json") {
		t.Fatal(string(markup))
	}
}
