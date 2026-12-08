package web

import (
	"encoding/json"
	"html"
	"html/template"
	"net/http"
	"regexp"
	"strings"
)

// SEOPage contains only public, escaped storefront data. It is served identically
// to browsers and crawlers; Vue replaces the initial content when it mounts.
type SEOPage struct {
	Title, Description, Canonical, Image string
	Content                              template.HTML
	Schemas                              []any
	NoIndex                              bool
	Status                               int
}

var (
	seoTitle     = regexp.MustCompile(`(?is)<title\b[^>]*>.*?</title>`)
	seoMeta      = regexp.MustCompile(`(?is)<meta\b[^>]*(?:name|property)=["'](?:description|keywords|robots|og:[^"']+|twitter:[^"']+)["'][^>]*>`)
	seoCanonical = regexp.MustCompile(`(?is)<link\b[^>]*rel=["']canonical["'][^>]*>`)
	seoJSON      = regexp.MustCompile(`(?is)<script\b[^>]*type=["']application/ld\+json["'][^>]*>.*?</script>`)
)

func RenderSEO(index []byte, p SEOPage) ([]byte, int) {
	status := p.Status
	if status == 0 {
		status = http.StatusOK
	}
	markup := string(index)
	for _, pattern := range []*regexp.Regexp{seoTitle, seoMeta, seoCanonical, seoJSON} {
		markup = pattern.ReplaceAllString(markup, "")
	}
	var head strings.Builder
	head.WriteString(`<title data-gpn-seo>` + html.EscapeString(p.Title) + `</title>`)
	meta := func(key, value string) {
		if value == "" {
			return
		}
		attr := "name"
		if strings.HasPrefix(key, "og:") {
			attr = "property"
		}
		head.WriteString(`<meta data-gpn-seo ` + attr + `="` + key + `" content="` + html.EscapeString(value) + `">`)
	}
	robots := "index, follow, max-image-preview:large"
	if p.NoIndex || status >= 400 {
		robots = "noindex, follow"
	}
	meta("robots", robots)
	meta("description", p.Description)
	meta("og:title", p.Title)
	meta("og:description", p.Description)
	meta("og:type", "website")
	meta("og:url", p.Canonical)
	meta("og:image", p.Image)
	meta("twitter:card", "summary_large_image")
	meta("twitter:title", p.Title)
	meta("twitter:description", p.Description)
	meta("twitter:image", p.Image)
	if p.Canonical != "" {
		head.WriteString(`<link data-gpn-seo rel="canonical" href="` + html.EscapeString(p.Canonical) + `">`)
	}
	if !p.NoIndex && status < 400 {
		for _, schema := range p.Schemas {
			if encoded, err := json.Marshal(schema); err == nil {
				head.WriteString(`<script data-gpn-seo type="application/ld+json">` + string(encoded) + `</script>`)
			}
		}
	}
	markup = strings.Replace(markup, "</head>", head.String()+"</head>", 1)
	markup = strings.Replace(markup, `<div id="app"></div>`, `<div id="app"><main style="max-width:1100px;margin:4rem auto;padding:1.5rem;font:16px/1.8 system-ui,sans-serif;color:#172033"><nav><a href="/">GptPayNow 首页</a> · <a href="/categories/chatgpt">ChatGPT</a> · <a href="/categories/gemini">Gemini</a> · <a href="/downloads">资源下载</a></nav>`+string(p.Content)+`</main></div>`, 1)
	return []byte(markup), status
}
